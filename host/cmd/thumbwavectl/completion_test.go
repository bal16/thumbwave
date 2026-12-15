package main

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/doctor"
	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
)

type fakeCompleteAPI struct {
	profiles []profile.Profile
	devices  []session.TrustedDevice
}

func (f *fakeCompleteAPI) CreatePair() (control.PairResponse, error) {
	return control.PairResponse{}, nil
}
func (f *fakeCompleteAPI) Status() control.StatusResponse { return control.StatusResponse{} }
func (f *fakeCompleteAPI) ListDevices() []session.TrustedDevice {
	return f.devices
}
func (f *fakeCompleteAPI) RevokeDevice(string) (bool, error) { return false, nil }
func (f *fakeCompleteAPI) ListProfiles() (string, []profile.Profile) {
	return "default-generic", f.profiles
}
func (f *fakeCompleteAPI) UseProfile(string, *int) (profile.Profile, error) {
	return profile.Profile{}, nil
}
func (f *fakeCompleteAPI) CreateProfile(p profile.Profile) (profile.Profile, error) {
	return p, nil
}
func (f *fakeCompleteAPI) DeleteProfile(string) error { return nil }

func TestFormatVersion(t *testing.T) {
	if version != "dev" {
		t.Fatalf("default version = %q, want %q", version, "dev")
	}
	if got := formatVersion("thumbwavectl", "0.1.0"); got != "thumbwavectl 0.1.0\n" {
		t.Fatalf("formatVersion = %q, want %q", got, "thumbwavectl 0.1.0\n")
	}
}

func TestRunCompletion(t *testing.T) {
	for _, tc := range []struct {
		name     string
		args     []string
		wantCode int
		wantSub  string
	}{
		{name: "bash", args: []string{"bash"}, wantCode: 0, wantSub: "complete -F _thumbwavectl thumbwavectl"},
		{name: "zsh", args: []string{"zsh"}, wantCode: 0, wantSub: "#compdef thumbwavectl"},
		{name: "unsupported", args: []string{"fish"}, wantCode: 2},
		{name: "missing", args: nil, wantCode: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runCompletion(tc.args, &stdout, &stderr)
			if code != tc.wantCode {
				t.Fatalf("code = %d, want %d (stderr=%q)", code, tc.wantCode, stderr.String())
			}
			if tc.wantCode == 0 && !strings.Contains(stdout.String(), tc.wantSub) {
				t.Fatalf("stdout missing %q", tc.wantSub)
			}
			if tc.wantCode != 0 && stderr.Len() == 0 {
				t.Fatalf("expected usage error on stderr")
			}
		})
	}
}

func TestRunDynamicCompleteOfflineSilentAndFast(t *testing.T) {
	missingSock := filepath.Join(t.TempDir(), "missing.sock")
	for _, target := range []string{"profiles", "devices", "unknown"} {
		var stdout, stderr bytes.Buffer
		start := time.Now()
		code := runDynamicComplete([]string{target}, missingSock, &stdout, &stderr)
		elapsed := time.Since(start)
		if code != 0 {
			t.Fatalf("%s offline code = %d, want 0", target, code)
		}
		if stdout.Len() != 0 || stderr.Len() != 0 {
			t.Fatalf("%s offline expected silent output, got stdout=%q stderr=%q", target, stdout.String(), stderr.String())
		}
		if elapsed > 250*time.Millisecond {
			t.Fatalf("%s offline took %v, expected <= 250ms", target, elapsed)
		}
	}
}

func TestRunDynamicCompleteOnline(t *testing.T) {
	sock := filepath.Join(t.TempDir(), "thumbwaved.sock")
	srv, err := control.NewServer(sock, &fakeCompleteAPI{
		profiles: []profile.Profile{{ID: "default-generic"}, {ID: "dualsense"}},
		devices:  []session.TrustedDevice{{ID: "dev1"}, {ID: "dev2"}},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	go func() { _ = srv.Serve() }()
	defer func() { _ = srv.Close(context.Background()) }()

	var profOut, profErr bytes.Buffer
	if code := runDynamicComplete([]string{"profiles"}, sock, &profOut, &profErr); code != 0 {
		t.Fatalf("profiles code = %d", code)
	}
	if profOut.String() != "default-generic\ndualsense\n" {
		t.Fatalf("profiles stdout = %q", profOut.String())
	}

	var devOut, devErr bytes.Buffer
	if code := runDynamicComplete([]string{"devices"}, sock, &devOut, &devErr); code != 0 {
		t.Fatalf("devices code = %d", code)
	}
	if devOut.String() != "dev1\ndev2\n" {
		t.Fatalf("devices stdout = %q", devOut.String())
	}
}

func TestRunVersionAndCompletionDispatch(t *testing.T) {
	for _, flagArg := range []string{"-version", "--version"} {
		var stdout, stderr bytes.Buffer
		if code := run([]string{flagArg}, &stdout, &stderr, doctor.Probe{}); code != 0 {
			t.Fatalf("%s code = %d, want 0 (stderr=%q)", flagArg, code, stderr.String())
		}
		if stdout.String() != "thumbwavectl dev\n" {
			t.Fatalf("%s stdout = %q, want %q", flagArg, stdout.String(), "thumbwavectl dev\n")
		}
	}

	for _, shell := range []string{"bash", "zsh"} {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"completion", shell}, &stdout, &stderr, doctor.Probe{}); code != 0 {
			t.Fatalf("completion %s code = %d, want 0", shell, code)
		}
		if stdout.Len() == 0 {
			t.Fatalf("completion %s produced empty output", shell)
		}
	}

	missingSock := filepath.Join(t.TempDir(), "missing.sock")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"-socket", missingSock, "__complete", "profiles"}, &stdout, &stderr, doctor.Probe{}); code != 0 {
		t.Fatalf("__complete profiles offline code = %d, want 0", code)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("__complete offline expected silent output, got stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
}
