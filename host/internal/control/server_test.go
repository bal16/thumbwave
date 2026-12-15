package control_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
)

type stubAPI struct {
	pairResp   control.PairResponse
	statusResp control.StatusResponse
	devices    []session.TrustedDevice
	revokedID  string
	revokeOK   bool
	profiles   *profile.Store
}

func (s *stubAPI) CreatePair() (control.PairResponse, error) { return s.pairResp, nil }
func (s *stubAPI) Status() control.StatusResponse            { return s.statusResp }
func (s *stubAPI) ListDevices() []session.TrustedDevice      { return s.devices }
func (s *stubAPI) RevokeDevice(id string) (bool, error) {
	s.revokedID = id
	return s.revokeOK, nil
}
func (s *stubAPI) ListProfiles() (string, []profile.Profile) {
	if s.profiles == nil {
		return "", nil
	}
	return s.profiles.Active().ID, s.profiles.List()
}
func (s *stubAPI) UseProfile(id string, _ *int) (profile.Profile, error) {
	return s.profiles.Use(id)
}
func (s *stubAPI) CreateProfile(p profile.Profile) (profile.Profile, error) {
	return s.profiles.Create(p)
}
func (s *stubAPI) DeleteProfile(id string) error {
	return s.profiles.Delete(id)
}

func unixHTTPClient(sockPath string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
		Timeout: 2 * time.Second,
	}
}

func TestDefaultSocketPath(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", "/run/user/1000")
	if got := control.DefaultSocketPath(); got != "/run/user/1000/thumbwave/thumbwaved.sock" {
		t.Fatalf("got %q, want XDG path", got)
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	wantFallback := fmt.Sprintf("/tmp/thumbwave-%d/thumbwaved.sock", os.Getuid())
	if got := control.DefaultSocketPath(); got != wantFallback {
		t.Fatalf("got %q, want %q", got, wantFallback)
	}
}

func TestUnixServerEndpointsStaleCleanupAndPermissions(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "thumbwave", "thumbwaved.sock")

	// Create a stale socket file (listen then close without removing).
	if err := os.MkdirAll(filepath.Dir(sockPath), 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	staleLn, err := net.Listen("unix", sockPath)
	if err != nil {
		t.Fatalf("create stale socket: %v", err)
	}
	staleLn.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = staleLn.Close()

	api := &stubAPI{
		pairResp: control.PairResponse{
			URI:       "thumbwave://pair?v=0&host=127.0.0.1:47800&pk=abc&tok=xyz",
			Token:     "xyz",
			ExpiresAt: time.Now().Add(2 * time.Minute).UTC().Truncate(time.Second),
		},
		statusResp: control.StatusResponse{
			HostName:       "test-host",
			TCPPort:        47800,
			UDPPort:        47801,
			ActiveSessions: 1,
		},
		devices: []session.TrustedDevice{
			{ID: "0123456789abcdef", PublicKey: "pk1", Name: "Pixel 8"},
		},
		revokeOK: true,
	}

	srv, err := control.NewServer(sockPath, api)
	if err != nil {
		t.Fatalf("NewServer over stale socket: %v", err)
	}
	go func() { _ = srv.Serve() }()

	// Verify 0600 permissions.
	fi, err := os.Stat(sockPath)
	if err != nil {
		t.Fatalf("stat socket: %v", err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("socket mode = %o, want 0600", fi.Mode().Perm())
	}

	// Second server on same live socket must fail with ErrAlreadyRunning.
	if _, err := control.NewServer(sockPath, api); !errors.Is(err, control.ErrAlreadyRunning) {
		t.Fatalf("second NewServer got %v, want ErrAlreadyRunning", err)
	}

	client := unixHTTPClient(sockPath)

	// 1) POST /v1/pair
	resp, err := client.Post("http://unix/v1/pair", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /v1/pair: status=%v err=%v", resp, err)
	}
	var gotPair control.PairResponse
	if err := json.NewDecoder(resp.Body).Decode(&gotPair); err != nil {
		t.Fatalf("decode pair: %v", err)
	}
	_ = resp.Body.Close()
	if gotPair.Token != "xyz" || gotPair.URI != api.pairResp.URI {
		t.Fatalf("unexpected pair resp: %+v", gotPair)
	}

	// 2) GET /v1/status
	resp, err = client.Get("http://unix/v1/status")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/status: err=%v", err)
	}
	var gotStatus control.StatusResponse
	_ = json.NewDecoder(resp.Body).Decode(&gotStatus)
	_ = resp.Body.Close()
	if gotStatus.HostName != "test-host" || gotStatus.ActiveSessions != 1 {
		t.Fatalf("unexpected status: %+v", gotStatus)
	}

	// 3) GET /v1/devices
	resp, err = client.Get("http://unix/v1/devices")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /v1/devices: err=%v", err)
	}
	var gotDevs struct {
		Devices []session.TrustedDevice `json:"devices"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&gotDevs)
	_ = resp.Body.Close()
	if len(gotDevs.Devices) != 1 || gotDevs.Devices[0].ID != "0123456789abcdef" {
		t.Fatalf("unexpected devices: %+v", gotDevs.Devices)
	}

	// 4) DELETE /v1/devices/{id}
	req, _ := http.NewRequest(http.MethodDelete, "http://unix/v1/devices/0123456789abcdef", nil)
	resp, err = client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("DELETE /v1/devices/{id}: err=%v", err)
	}
	_ = resp.Body.Close()
	if api.revokedID != "0123456789abcdef" {
		t.Fatalf("revokedID = %q, want 0123456789abcdef", api.revokedID)
	}

	// 404 when device not found.
	api.revokeOK = false
	req404, _ := http.NewRequest(http.MethodDelete, "http://unix/v1/devices/missing", nil)
	resp, err = client.Do(req404)
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("DELETE missing: status=%d err=%v, want 404", resp.StatusCode, err)
	}
	_ = resp.Body.Close()

	// Close must unlink socket cleanly.
	if err := srv.Close(context.Background()); err != nil {
		t.Fatalf("srv.Close: %v", err)
	}
	if _, err := os.Stat(sockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("socket not unlinked after Close: %v", err)
	}
}

func TestFilterLANInterfacesAndMDNSTXT(t *testing.T) {
	up := net.FlagUp | net.FlagMulticast
	ifaces := []net.Interface{
		{Name: "lo", Flags: up | net.FlagLoopback},
		{Name: "eth0", Flags: up},
		{Name: "wlan0", Flags: up},
		{Name: "usb0", Flags: up},
		{Name: "rndis0", Flags: up},
		{Name: "enx001122334455", Flags: up},
		{Name: "down0", Flags: net.FlagMulticast},
		{Name: "docker0", Flags: up},
		{Name: "br-1234567890ab", Flags: up},
		{Name: "veth987654", Flags: up},
		{Name: "virbr0", Flags: up},
		{Name: "tailscale0", Flags: up},
		{Name: "wg0", Flags: up},
		{Name: "tun0", Flags: up},
		{Name: "cni0", Flags: up},
		{Name: "podman0", Flags: up},
	}

	got := control.FilterLANInterfaces(ifaces)
	var names []string
	for _, ifc := range got {
		names = append(names, ifc.Name)
	}
	want := []string{"eth0", "wlan0", "usb0", "rndis0", "enx001122334455"}
	if !slices.Equal(names, want) {
		t.Fatalf("FilterLANInterfaces = %v, want %v", names, want)
	}

	pub := make([]byte, 32)
	for i := range pub {
		pub[i] = byte(i + 1)
	}
	txt := control.MDNSTXTRecords("Gaming-PC", pub)
	wantPK := "pk=" + base64.RawURLEncoding.EncodeToString(pub[:8])
	wantTXT := []string{"v=0", "name=Gaming-PC", wantPK}
	if !slices.Equal(txt, wantTXT) {
		t.Fatalf("MDNSTXTRecords = %v, want %v", txt, wantTXT)
	}
}
