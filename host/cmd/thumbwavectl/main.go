package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/doctor"
	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, doctor.DefaultProbe()))
}

func run(args []string, stdout, stderr io.Writer, probe doctor.Probe) int {
	fs := flag.NewFlagSet("thumbwavectl", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sockPath := fs.String("socket", "", "path to thumbwaved Unix socket")
	showVersion := fs.Bool("version", false, "print version and exit")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: thumbwavectl [-socket path] [-version] <pair|status|devices|revoke <id>|profile <list|use|create|delete>|doctor|completion <bash|zsh>>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		_, _ = fmt.Fprint(stdout, formatVersion("thumbwavectl", version))
		return 0
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return 2
	}

	switch rest[0] {
	case "doctor":
		rep := doctor.Run(probe)
		rep.Format(stdout)
		if rep.HasFailures() {
			return 1
		}
		return 0
	case "completion":
		return runCompletion(rest[1:], stdout, stderr)
	case "__complete":
		return runDynamicComplete(rest[1:], *sockPath, stdout, stderr)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client := control.NewClient(*sockPath)
	switch rest[0] {
	case "pair":
		resp, err := client.Pair(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		qr, err := qrcode.New(resp.URI, qrcode.Medium)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: render QR code: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprint(stdout, qr.ToSmallString(false))
		_, _ = fmt.Fprintf(stdout, "Pairing URI: %s\n", resp.URI)
		_, _ = fmt.Fprintf(stdout, "Expires at:  %s\n", resp.ExpiresAt.Local().Format(time.RFC3339))
		return 0

	case "status":
		st, err := client.Status(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Host:            %s\n", st.HostName)
		_, _ = fmt.Fprintf(stdout, "TCP port:        %d\n", st.TCPPort)
		_, _ = fmt.Fprintf(stdout, "UDP port:        %d\n", st.UDPPort)
		_, _ = fmt.Fprintf(stdout, "Active sessions: %d\n", st.ActiveSessions)
		_, _ = fmt.Fprintf(stdout, "Trusted devices: %d\n", st.TrustedDevices)
		for _, s := range st.Sessions {
			fallback := s.FallbackReason
			if fallback == "" {
				fallback = "-"
			}
			_, _ = fmt.Fprintf(stdout, "Session slot=%d: mode=%s profile=%s rx=%d tx=%d dropped=%d fallback=%s uptime=%ds\n",
				s.Slot, s.Mode, s.ProfileID, s.RxPackets, s.TxPackets, s.RxDropped, fallback, s.UptimeSec)
		}
		return 0

	case "devices":
		devs, err := client.ListDevices(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if len(devs) == 0 {
			_, _ = fmt.Fprintln(stdout, "No trusted devices.")
			return 0
		}
		for _, d := range devs {
			name := d.Name
			if name == "" {
				name = "(unnamed)"
			}
			_, _ = fmt.Fprintf(stdout, "%s\t%s\t%s\n", d.ID, name, d.PairedAt.Local().Format(time.RFC3339))
		}
		return 0

	case "revoke":
		if len(rest) != 2 || rest[1] == "" {
			_, _ = fmt.Fprintln(stderr, "Usage: thumbwavectl [-socket path] revoke <device-id>")
			return 2
		}
		if err := client.RevokeDevice(ctx, rest[1]); err != nil {
			if errors.Is(err, control.ErrDeviceNotFound) {
				_, _ = fmt.Fprintf(stderr, "error: device %q not found\n", rest[1])
				return 1
			}
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Revoked device %s\n", rest[1])
		return 0

	case "profile":
		return runProfile(ctx, rest[1:], client, stdout, stderr)

	default:
		_, _ = fmt.Fprintf(stderr, "unknown command: %s\n", rest[0])
		fs.Usage()
		return 2
	}
}

// extractSlotFlag pulls -slot/--slot (either position, separate or
// = value) out of args so `profile use <id> -slot 2` and
// `profile use -slot 2 <id>` both work. A non-empty third return is a
// usage error message ("help" for -h/--help).
func extractSlotFlag(args []string) (rest []string, slot *int, errMsg string) {
	rest = []string{}
	parseSlot := func(raw string) (*int, string) {
		n, err := strconv.Atoi(raw)
		if err != nil {
			return nil, fmt.Sprintf("invalid -slot value %q", raw)
		}
		return &n, ""
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-h" || a == "--help" || a == "-help":
			return nil, nil, "help"
		case a == "-slot" || a == "--slot":
			if i+1 >= len(args) {
				return nil, nil, "missing value for -slot"
			}
			v, msg := parseSlot(args[i+1])
			if msg != "" {
				return nil, nil, msg
			}
			slot = v
			i++
		case strings.HasPrefix(a, "-slot="):
			v, msg := parseSlot(strings.TrimPrefix(a, "-slot="))
			if msg != "" {
				return nil, nil, msg
			}
			slot = v
		case strings.HasPrefix(a, "--slot="):
			v, msg := parseSlot(strings.TrimPrefix(a, "--slot="))
			if msg != "" {
				return nil, nil, msg
			}
			slot = v
		default:
			rest = append(rest, a)
		}
	}
	return rest, slot, ""
}

func runProfile(ctx context.Context, args []string, client *control.Client, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintln(stderr, "Usage: thumbwavectl profile <list|use <id>|create ...|delete <id>>")
		return 2
	}
	switch args[0] {
	case "list":
		resp, err := client.ListProfiles(ctx)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		for _, p := range resp.Profiles {
			mark := " "
			if p.ID == resp.ActiveID {
				mark = "*"
			}
			motion := "off"
			if p.Motion.Enabled {
				motion = fmt.Sprintf("on(%dHz,%s)", p.Motion.TargetHz, p.Motion.Activation)
			}
			_, _ = fmt.Fprintf(stdout, "%s %s\t%s\t%s\t%s\n", mark, p.ID, p.Name, p.Mode, motion)
		}
		return 0

	case "use":
		rest, slot, slotErr := extractSlotFlag(args[1:])
		if slotErr != "" || len(rest) != 1 || rest[0] == "" {
			if slotErr != "" && slotErr != "help" {
				_, _ = fmt.Fprintf(stderr, "error: %s\n", slotErr)
			}
			_, _ = fmt.Fprintln(stderr, "Usage: thumbwavectl profile use <id> [-slot 1..4]")
			return 2
		}
		if slot != nil {
			if *slot < 1 || *slot > session.DefaultMaxSlots {
				_, _ = fmt.Fprintf(stderr, "error: -slot must be 1..%d, got %d\n", session.DefaultMaxSlots, *slot)
				return 2
			}
			zeroBased := *slot - 1
			slot = &zeroBased
		}
		p, err := client.UseProfile(ctx, rest[0], slot)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Active profile: %s (%s)\n", p.ID, p.Mode)
		return 0

	case "create":
		pfs := flag.NewFlagSet("profile create", flag.ContinueOnError)
		pfs.SetOutput(stderr)
		modes := backend.DefaultModeRegistry()
		modeNames := make([]string, 0, len(modes.Modes()))
		for _, spec := range modes.Modes() {
			modeNames = append(modeNames, spec.Name)
		}
		id := pfs.String("id", "", "profile slug id")
		name := pfs.String("name", "", "display name")
		mode := pfs.String("mode", backend.ModeGeneric, "mode: "+strings.Join(modeNames, ", "))
		motion := pfs.Bool("motion", false, "enable motion streaming")
		hz := pfs.Int("hz", profile.DefaultMotionHz, "target motion Hz (1..200)")
		activation := pfs.String("activation", "", "always_on, hold_lt, or off")
		sensitivity := pfs.Float64("sensitivity", profile.DefaultSensitivity, "gyro sensitivity")
		deadzone := pfs.Float64("deadzone", profile.DefaultDeadzone, "gyro deadzone (rad/s)")
		if err := pfs.Parse(args[1:]); err != nil {
			return 2
		}
		if *hz < 1 || *hz > profile.MaxMotionHz {
			_, _ = fmt.Fprintf(stderr, "error: hz must be 1..%d\n", profile.MaxMotionHz)
			return 2
		}
		if _, ok := modes.Spec(*mode); !ok {
			_, _ = fmt.Fprintf(stderr, "error: unsupported mode %q (want one of: %s)\n", *mode, strings.Join(modeNames, ", "))
			return 2
		}
		created, err := client.CreateProfile(ctx, profile.Profile{
			ID:   *id,
			Name: *name,
			Mode: *mode,
			Motion: profile.MotionProfile{
				Enabled:     *motion,
				TargetHz:    uint16(*hz),
				Activation:  *activation,
				Sensitivity: float32(*sensitivity),
				Deadzone:    float32(*deadzone),
			},
		})
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Created profile %s (%s)\n", created.ID, created.Mode)
		return 0

	case "delete":
		if len(args) != 2 || args[1] == "" {
			_, _ = fmt.Fprintln(stderr, "Usage: thumbwavectl profile delete <id>")
			return 2
		}
		if err := client.DeleteProfile(ctx, args[1]); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintf(stdout, "Deleted profile %s\n", args[1])
		return 0

	default:
		_, _ = fmt.Fprintf(stderr, "unknown profile subcommand: %s\n", args[0])
		return 2
	}
}
