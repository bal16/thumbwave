package doctor_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/bal16/thumbwave/host/internal/doctor"
)

func TestRunAllHealthy(t *testing.T) {
	probe := doctor.Probe{
		FileExists:       func(path string) bool { return path == "/dev/uinput" || path == "/dev/uhid" },
		CanOpenRW:        func(path string) error { return nil },
		ActiveGroups:     func() ([]string, error) { return []string{"bal", "input", "wheel"}, nil },
		ConfiguredGroups: func() ([]string, error) { return []string{"bal", "input", "wheel"}, nil },
		FindUdevRules:    func() ([]string, error) { return []string{"/etc/udev/rules.d/99-thumbwave.rules"}, nil },
		ModuleLoaded:     func(name string) bool { return name == "uinput" || name == "uhid" },
	}

	rep := doctor.Run(probe)
	if rep.HasFailures() {
		t.Fatalf("expected no failures, got %+v", rep.Checks)
	}
	for _, c := range rep.Checks {
		if c.Status != doctor.StatusOK {
			t.Errorf("check %q got %s (%s), want OK", c.Name, c.Status, c.Detail)
		}
	}
}

func TestRunUaccessWorkingWithoutInputGroupIsWarnNotFail(t *testing.T) {
	probe := doctor.Probe{
		FileExists:       func(path string) bool { return path == "/dev/uinput" },
		CanOpenRW:        func(path string) error { return nil },
		ActiveGroups:     func() ([]string, error) { return []string{"bal", "wheel"}, nil },
		ConfiguredGroups: func() ([]string, error) { return []string{"bal", "wheel"}, nil },
		FindUdevRules:    func() ([]string, error) { return nil, nil },
		ModuleLoaded:     func(name string) bool { return name == "uinput" },
	}

	rep := doctor.Run(probe)
	if rep.HasFailures() {
		t.Fatalf("uaccess working should not fail doctor: %+v", rep.Checks)
	}
	var sawGroupWarn, sawUdevWarn, sawUhidWarn bool
	for _, c := range rep.Checks {
		switch {
		case strings.Contains(c.Name, "group") && c.Status == doctor.StatusWarn:
			sawGroupWarn = true
		case strings.Contains(c.Name, "udev") && c.Status == doctor.StatusWarn:
			sawUdevWarn = true
		case strings.Contains(c.Name, "uhid") && c.Status == doctor.StatusWarn:
			sawUhidWarn = true
		}
	}
	if !sawGroupWarn || !sawUdevWarn || !sawUhidWarn {
		t.Fatalf("expected WARN for group/udev/uhid, got %+v", rep.Checks)
	}
}

func TestRunMissingReloginAndPermissionsFailsWithFixes(t *testing.T) {
	probe := doctor.Probe{
		FileExists:       func(path string) bool { return path == "/dev/uinput" },
		CanOpenRW:        func(path string) error { return errors.New("permission denied") },
		ActiveGroups:     func() ([]string, error) { return []string{"bal"}, nil },
		ConfiguredGroups: func() ([]string, error) { return []string{"bal", "input"}, nil },
		FindUdevRules:    func() ([]string, error) { return nil, nil },
		ModuleLoaded:     func(name string) bool { return false },
	}

	rep := doctor.Run(probe)
	if !rep.HasFailures() {
		t.Fatalf("expected failures when /dev/uinput permission denied")
	}

	var buf bytes.Buffer
	rep.Format(&buf)
	out := buf.String()

	for _, want := range []string{"[FAIL]", "permission denied", "log out", "udevadm control --reload-rules"} {
		if !strings.Contains(strings.ToLower(out), strings.ToLower(want)) {
			t.Errorf("formatted report missing %q:\n%s", want, out)
		}
	}
}

func TestRunMissingUinputModuleFailsWithModprobeFix(t *testing.T) {
	probe := doctor.Probe{
		FileExists:       func(path string) bool { return false },
		CanOpenRW:        func(path string) error { return errors.New("no such file or directory") },
		ActiveGroups:     func() ([]string, error) { return []string{"bal", "input"}, nil },
		ConfiguredGroups: func() ([]string, error) { return []string{"bal", "input"}, nil },
		FindUdevRules:    func() ([]string, error) { return []string{"/etc/udev/rules.d/99-thumbwave.rules"}, nil },
		ModuleLoaded:     func(name string) bool { return false },
	}

	rep := doctor.Run(probe)
	if !rep.HasFailures() {
		t.Fatalf("expected failure when uinput module and /dev/uinput are absent")
	}
	var buf bytes.Buffer
	rep.Format(&buf)
	if !strings.Contains(buf.String(), "modprobe uinput") {
		t.Fatalf("expected modprobe uinput fix in output:\n%s", buf.String())
	}
}
