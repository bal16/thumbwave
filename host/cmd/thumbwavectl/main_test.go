package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/doctor"
	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
)

type fakeControlAPI struct {
	pairResp    control.PairResponse
	statusResp  control.StatusResponse
	devices     []session.TrustedDevice
	revokedID   string
	revokeOK    bool
	profiles    *profile.Store
	lastUseSlot *int
}

func (f *fakeControlAPI) CreatePair() (control.PairResponse, error) { return f.pairResp, nil }
func (f *fakeControlAPI) Status() control.StatusResponse            { return f.statusResp }
func (f *fakeControlAPI) ListDevices() []session.TrustedDevice      { return f.devices }
func (f *fakeControlAPI) RevokeDevice(id string) (bool, error) {
	f.revokedID = id
	return f.revokeOK, nil
}
func (f *fakeControlAPI) ListProfiles() (string, []profile.Profile) {
	if f.profiles == nil {
		return "", nil
	}
	return f.profiles.Active().ID, f.profiles.List()
}
func (f *fakeControlAPI) UseProfile(id string, slot *int) (profile.Profile, error) {
	f.lastUseSlot = slot
	if slot != nil {
		p, ok := f.profiles.Get(id)
		if !ok {
			return profile.Profile{}, profile.ErrNotFound
		}
		return p, nil
	}
	return f.profiles.Use(id)
}
func (f *fakeControlAPI) CreateProfile(p profile.Profile) (profile.Profile, error) {
	return f.profiles.Create(p)
}
func (f *fakeControlAPI) DeleteProfile(id string) error {
	return f.profiles.Delete(id)
}

func startTestServer(t *testing.T, api control.API) string {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "thumbwaved.sock")
	srv, err := control.NewServer(sock, api)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	go func() { _ = srv.Serve() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Close(ctx)
	})
	return sock
}

func healthyProbe() doctor.Probe {
	return doctor.Probe{
		FileExists:       func(string) bool { return true },
		CanOpenRW:        func(string) error { return nil },
		ActiveGroups:     func() ([]string, error) { return []string{"bal", "input"}, nil },
		ConfiguredGroups: func() ([]string, error) { return []string{"bal", "input"}, nil },
		FindUdevRules:    func() ([]string, error) { return []string{"/etc/udev/rules.d/99-thumbwave.rules"}, nil },
		ModuleLoaded:     func(string) bool { return true },
	}
}

func TestCLIPairStatusDevicesRevoke(t *testing.T) {
	exp := time.Date(2026, 12, 7, 13, 30, 0, 0, time.UTC)
	uri := "thumbwave://pair?v=0&host=192.168.1.10:47800,192.168.42.10:47800&pk=abc123&tok=tok456&name=desk"
	api := &fakeControlAPI{
		pairResp: control.PairResponse{
			URI:       uri,
			Token:     "tok456",
			ExpiresAt: exp,
		},
		statusResp: control.StatusResponse{
			HostName:       "desk",
			TCPPort:        47800,
			UDPPort:        47801,
			ActiveSessions: 1,
			TrustedDevices: 2,
			Sessions: []control.SessionInfo{
				{Slot: 1, Mode: "generic_dsu", ProfileID: "eden-motion", RxPackets: 123, TxPackets: 45, RxDropped: 2, FallbackReason: "/dev/uhid: permission denied", UptimeSec: 77},
			},
		},
		devices: []session.TrustedDevice{
			{ID: "0123456789abcdef", Name: "Pixel 8", PairedAt: exp},
		},
		revokeOK: true,
	}
	sock := startTestServer(t, api)

	// pair
	var out, errBuf bytes.Buffer
	if code := run([]string{"-socket", sock, "pair"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("pair exit %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), uri) {
		t.Fatalf("pair output missing URI:\n%s", out.String())
	}
	if !strings.ContainsAny(out.String(), "█▀▄") {
		t.Fatalf("pair output missing rendered QR blocks:\n%s", out.String())
	}

	// status
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-socket", sock, "status"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("status exit %d, stderr=%s", code, errBuf.String())
	}
	for _, want := range []string{"desk", "47800", "47801", "1", "2"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status output missing %q:\n%s", want, out.String())
		}
	}
	for _, want := range []string{"slot=1", "mode=generic_dsu", "profile=eden-motion", "rx=123", "tx=45", "dropped=2", "fallback=/dev/uhid: permission denied", "uptime=77s"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("status output missing session telemetry %q:\n%s", want, out.String())
		}
	}

	// devices
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-socket", sock, "devices"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("devices exit %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "0123456789abcdef") || !strings.Contains(out.String(), "Pixel 8") {
		t.Fatalf("devices output unexpected:\n%s", out.String())
	}

	// revoke
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-socket", sock, "revoke", "0123456789abcdef"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("revoke exit %d, stderr=%s", code, errBuf.String())
	}
	if api.revokedID != "0123456789abcdef" {
		t.Fatalf("revokedID got %q", api.revokedID)
	}
}

func TestCLIDoctorAndErrorPaths(t *testing.T) {
	var out, errBuf bytes.Buffer
	if code := run([]string{"doctor"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("healthy doctor exit %d, out=%s err=%s", code, out.String(), errBuf.String())
	}

	broken := healthyProbe()
	broken.CanOpenRW = func(string) error { return errors.New("permission denied") }
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"doctor"}, &out, &errBuf, broken); code != 1 {
		t.Fatalf("broken doctor got exit %d, want 1", code)
	}
	if !strings.Contains(out.String(), "[FAIL]") {
		t.Fatalf("broken doctor output missing [FAIL]:\n%s", out.String())
	}

	// missing revoke arg -> exit 2
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"revoke"}, &out, &errBuf, healthyProbe()); code != 2 {
		t.Fatalf("revoke missing arg got exit %d, want 2", code)
	}

	// unreachable daemon -> exit 1
	out.Reset()
	errBuf.Reset()
	deadSock := filepath.Join(t.TempDir(), "missing.sock")
	if code := run([]string{"-socket", deadSock, "status"}, &out, &errBuf, healthyProbe()); code != 1 {
		t.Fatalf("unreachable daemon got exit %d, want 1", code)
	}
}

func TestCLIProfileSubcommands(t *testing.T) {
	store, err := profile.OpenStore(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	api := &fakeControlAPI{profiles: store}
	sock := startTestServer(t, api)

	var out, errBuf bytes.Buffer
	if code := run([]string{"-socket", sock, "profile", "list"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("profile list exit %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "* default-generic") || !strings.Contains(out.String(), "eden-motion") {
		t.Fatalf("unexpected profile list output:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-socket", sock, "profile", "create", "-id", "splatoon", "-name", "Splatoon", "-mode", "generic_dsu", "-motion", "-hz", "120", "-activation", "hold_lt"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("profile create exit %d, stderr=%s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-socket", sock, "profile", "use", "splatoon"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("profile use exit %d, stderr=%s", code, errBuf.String())
	}
	if store.Active().ID != "splatoon" {
		t.Fatalf("active profile = %q, want splatoon", store.Active().ID)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-socket", sock, "profile", "create", "-id", "my-ds", "-name", "My DS", "-mode", "dualsense"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("profile create dualsense exit %d, stderr=%s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"-socket", sock, "profile", "delete", "splatoon"}, &out, &errBuf, healthyProbe()); code != 0 {
		t.Fatalf("profile delete exit %d, stderr=%s", code, errBuf.String())
	}
	if store.Active().ID != "default-generic" {
		t.Fatalf("active after delete = %q, want default-generic", store.Active().ID)
	}
}

func TestProfileCreateModeValidationAndHelp(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"profile", "create", "-id", "bad-mode", "-name", "Bad", "-mode", "bogus"}, &out, &errBuf, healthyProbe())
	if code != 2 {
		t.Fatalf("profile create -mode bogus exit = %d, want 2 (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "unsupported mode") {
		t.Fatalf("stderr = %q, want unsupported mode error", errBuf.String())
	}

	errBuf.Reset()
	code = run([]string{"profile", "create", "-h"}, &out, &errBuf, healthyProbe())
	if code != 2 {
		t.Fatalf("profile create -h exit = %d, want 2", code)
	}
	if !strings.Contains(errBuf.String(), "mode: generic, generic_dsu, dualsense") {
		t.Fatalf("help stderr = %q, want mode list from registry", errBuf.String())
	}
}

func TestProfileUseSlotFlag(t *testing.T) {
	store, err := profile.OpenStore(filepath.Join(t.TempDir(), "profiles.json"))
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	api := &fakeControlAPI{profiles: store}
	sock := startTestServer(t, api)

	var out, errBuf bytes.Buffer
	code := run([]string{"-socket", sock, "profile", "use", "-slot", "2", "eden-motion"}, &out, &errBuf, healthyProbe())
	if code != 0 {
		t.Fatalf("profile use -slot 2 exit = %d, stderr=%s", code, errBuf.String())
	}
	if api.lastUseSlot == nil || *api.lastUseSlot != 1 {
		t.Fatalf("lastUseSlot = %v, want 1 (0-based for --slot 2)", api.lastUseSlot)
	}
	if store.Active().ID != profile.DefaultProfileID {
		t.Fatalf("global active after slot use = %q, want %q unchanged", store.Active().ID, profile.DefaultProfileID)
	}

	for _, bad := range []string{"0", "5"} {
		out.Reset()
		errBuf.Reset()
		code = run([]string{"-socket", sock, "profile", "use", "-slot", bad, "eden-motion"}, &out, &errBuf, healthyProbe())
		if code != 2 {
			t.Fatalf("profile use -slot %s exit = %d, want 2 (stderr=%s)", bad, code, errBuf.String())
		}
		if !strings.Contains(errBuf.String(), "slot") {
			t.Fatalf("profile use -slot %s stderr = %q, want slot range error", bad, errBuf.String())
		}
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"-socket", sock, "profile", "use", "eden-motion"}, &out, &errBuf, healthyProbe())
	if code != 0 {
		t.Fatalf("profile use (no slot) exit = %d, stderr=%s", code, errBuf.String())
	}
	if api.lastUseSlot != nil {
		t.Fatalf("lastUseSlot = %v, want nil without --slot", *api.lastUseSlot)
	}

	// --slot after the positional id, and the -slot=N form, both work.
	for _, args := range [][]string{
		{"-socket", sock, "profile", "use", "eden-motion", "--slot", "2"},
		{"-socket", sock, "profile", "use", "-slot=3", "eden-motion"},
	} {
		want := 1
		if args[4] == "-slot=3" {
			want = 2
		}
		out.Reset()
		errBuf.Reset()
		code = run(args, &out, &errBuf, healthyProbe())
		if code != 0 {
			t.Fatalf("profile use %v exit = %d, stderr=%s", args, code, errBuf.String())
		}
		if api.lastUseSlot == nil || *api.lastUseSlot != want {
			t.Fatalf("profile use %v lastUseSlot = %v, want %d", args, api.lastUseSlot, want)
		}
	}
}
