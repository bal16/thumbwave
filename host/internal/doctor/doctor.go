package doctor

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
)

type Status int

const (
	StatusOK Status = iota
	StatusWarn
	StatusFail
)

func (s Status) String() string {
	switch s {
	case StatusOK:
		return "OK"
	case StatusWarn:
		return "WARN"
	case StatusFail:
		return "FAIL"
	default:
		return "UNKNOWN"
	}
}

type CheckResult struct {
	Name   string
	Status Status
	Detail string
	Fix    string
}

type Report struct {
	Checks []CheckResult
}

func (r Report) HasFailures() bool {
	for _, c := range r.Checks {
		if c.Status == StatusFail {
			return true
		}
	}
	return false
}

func (r Report) Format(w io.Writer) {
	for _, c := range r.Checks {
		_, _ = fmt.Fprintf(w, "[%s] %s: %s\n", c.Status, c.Name, c.Detail)
		if c.Fix != "" {
			_, _ = fmt.Fprintf(w, "      Fix: %s\n", c.Fix)
		}
	}
}

// Probe abstracts OS queries so host readiness checks are testable without root.
type Probe struct {
	FileExists       func(path string) bool
	CanOpenRW        func(path string) error
	ActiveGroups     func() ([]string, error)
	ConfiguredGroups func() ([]string, error)
	FindUdevRules    func() ([]string, error)
	ModuleLoaded     func(name string) bool
}

const (
	udevInstallFix = "sudo install -m 0644 host/packaging/udev/99-thumbwave.rules /etc/udev/rules.d/99-thumbwave.rules && sudo udevadm control --reload-rules && sudo udevadm trigger"
)

// DefaultProbe returns a Probe backed by the local Linux host.
func DefaultProbe() Probe {
	return Probe{
		FileExists: func(path string) bool {
			_, err := os.Stat(path)
			return err == nil
		},
		CanOpenRW: func(path string) error {
			f, err := os.OpenFile(path, os.O_RDWR, 0)
			if err != nil {
				return err
			}
			return f.Close()
		},
		ActiveGroups: func() ([]string, error) {
			out, err := exec.Command("id", "-Gn").Output()
			if err != nil {
				return nil, fmt.Errorf("run id -Gn: %w", err)
			}
			return strings.Fields(string(out)), nil
		},
		ConfiguredGroups: func() ([]string, error) {
			u, err := user.Current()
			if err != nil {
				return nil, err
			}
			out, err := exec.Command("id", "-Gn", u.Username).Output()
			if err != nil {
				return nil, err
			}
			return strings.Fields(string(out)), nil
		},
		FindUdevRules: findUdevRules,
		ModuleLoaded:  isModuleLoaded,
	}
}

// Run executes host readiness checks against p.
func Run(p Probe) Report {
	var checks []CheckResult

	// 1. uinput kernel module / device node.
	uinputExists := p.FileExists("/dev/uinput")
	uinputMod := p.ModuleLoaded("uinput")
	if uinputMod || uinputExists {
		detail := "uinput available"
		if uinputMod {
			detail = "uinput kernel module loaded/built-in"
		}
		checks = append(checks, CheckResult{
			Name:   "uinput kernel module",
			Status: StatusOK,
			Detail: detail,
		})
	} else {
		checks = append(checks, CheckResult{
			Name:   "uinput kernel module",
			Status: StatusFail,
			Detail: "uinput module not loaded and /dev/uinput not found",
			Fix:    "sudo modprobe uinput",
		})
	}

	// 2. /dev/uinput permissions.
	uinputErr := p.CanOpenRW("/dev/uinput")
	uinputOK := uinputErr == nil
	if uinputOK {
		checks = append(checks, CheckResult{
			Name:   "/dev/uinput permissions",
			Status: StatusOK,
			Detail: "/dev/uinput is readable and writable",
		})
	} else {
		checks = append(checks, CheckResult{
			Name:   "/dev/uinput permissions",
			Status: StatusFail,
			Detail: fmt.Sprintf("cannot open /dev/uinput read/write: %v", uinputErr),
			Fix:    udevInstallFix,
		})
	}

	// 3. Active session group membership (id -Gn).
	checks = append(checks, checkGroups(p, uinputOK))

	// 4. udev rules.
	checks = append(checks, checkUdev(p, uinputOK))

	// 5. /dev/uhid (optional, Phase 3 DualSense).
	if p.FileExists("/dev/uhid") && p.CanOpenRW("/dev/uhid") == nil {
		checks = append(checks, CheckResult{
			Name:   "/dev/uhid (optional, Phase 3 DualSense)",
			Status: StatusOK,
			Detail: "/dev/uhid is readable and writable",
		})
	} else {
		detail := "/dev/uhid not accessible (not required for Generic MVP)"
		fix := "sudo modprobe uhid && sudo udevadm trigger /dev/uhid"
		if !p.FileExists("/dev/uhid") {
			detail = "/dev/uhid not present (not required for Generic MVP)"
			fix = "sudo modprobe uhid"
		}
		checks = append(checks, CheckResult{
			Name:   "/dev/uhid (optional, Phase 3 DualSense)",
			Status: StatusWarn,
			Detail: detail,
			Fix:    fix,
		})
	}

	return Report{Checks: checks}
}

func checkGroups(p Probe, uinputOK bool) CheckResult {
	active, err := p.ActiveGroups()
	if err != nil {
		status := StatusFail
		if uinputOK {
			status = StatusWarn
		}
		return CheckResult{
			Name:   "active session groups (id -Gn)",
			Status: status,
			Detail: fmt.Sprintf("failed to inspect active groups: %v", err),
		}
	}
	if slices.Contains(active, "input") {
		return CheckResult{
			Name:   "active session groups (id -Gn)",
			Status: StatusOK,
			Detail: "active session includes 'input' group",
		}
	}

	configured, _ := p.ConfiguredGroups()
	inConfigured := slices.Contains(configured, "input")

	status := StatusFail
	if uinputOK {
		status = StatusWarn
	}
	if inConfigured {
		detail := "user is in 'input' group in system config, but active session (id -Gn) is missing 'input'"
		if uinputOK {
			detail += "; /dev/uinput currently works via uaccess"
		}
		return CheckResult{
			Name:   "active session groups (id -Gn)",
			Status: status,
			Detail: detail,
			Fix:    "log out and log back in (or run: newgrp input)",
		}
	}
	detail := "active session (id -Gn) does not include 'input' group"
	if uinputOK {
		detail += "; /dev/uinput currently works via uaccess"
	}
	return CheckResult{
		Name:   "active session groups (id -Gn)",
		Status: status,
		Detail: detail,
		Fix:    `sudo usermod -aG input "$USER" (then log out and log back in)`,
	}
}

func checkUdev(p Probe, uinputOK bool) CheckResult {
	rules, err := p.FindUdevRules()
	if err == nil && len(rules) > 0 {
		return CheckResult{
			Name:   "udev rules",
			Status: StatusOK,
			Detail: "found " + strings.Join(rules, ", "),
		}
	}
	status := StatusFail
	detail := "no Thumbwave or uinput udev rule found in /etc/udev/rules.d or /usr/lib/udev/rules.d"
	if uinputOK {
		status = StatusWarn
		detail += "; /dev/uinput currently works via existing host permissions"
	}
	return CheckResult{
		Name:   "udev rules",
		Status: status,
		Detail: detail,
		Fix:    udevInstallFix,
	}
}

func findUdevRules() ([]string, error) {
	dirs := []string{"/etc/udev/rules.d", "/usr/lib/udev/rules.d"}
	var matched []string
	for _, dir := range dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".rules") {
				continue
			}
			full := filepath.Join(dir, e.Name())
			if strings.Contains(strings.ToLower(e.Name()), "thumbwave") {
				matched = append(matched, full)
				continue
			}
			raw, err := os.ReadFile(full)
			if err != nil {
				continue
			}
			text := string(raw)
			if strings.Contains(text, `KERNEL=="uinput"`) &&
				(strings.Contains(text, "uaccess") || strings.Contains(text, `GROUP="input"`)) {
				matched = append(matched, full)
			}
		}
	}
	return matched, nil
}

func isModuleLoaded(name string) bool {
	if _, err := os.Stat(filepath.Join("/sys/module", name)); err == nil {
		return true
	}
	raw, err := os.ReadFile("/proc/modules")
	if err != nil {
		return false
	}
	prefix := name + " "
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, prefix) {
			return true
		}
	}
	return false
}
