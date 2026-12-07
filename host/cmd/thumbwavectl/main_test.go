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
	"github.com/bal16/thumbwave/host/internal/session"
)

type fakeControlAPI struct {
	pairResp   control.PairResponse
	statusResp control.StatusResponse
	devices    []session.TrustedDevice
	revokedID  string
	revokeOK   bool
}

func (f *fakeControlAPI) CreatePair() (control.PairResponse, error) { return f.pairResp, nil }
func (f *fakeControlAPI) Status() control.StatusResponse            { return f.statusResp }
func (f *fakeControlAPI) ListDevices() []session.TrustedDevice      { return f.devices }
func (f *fakeControlAPI) RevokeDevice(id string) (bool, error) {
	f.revokedID = id
	return f.revokeOK, nil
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
