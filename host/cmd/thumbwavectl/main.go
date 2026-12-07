package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/doctor"
	qrcode "github.com/skip2/go-qrcode"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, doctor.DefaultProbe()))
}

func run(args []string, stdout, stderr io.Writer, probe doctor.Probe) int {
	fs := flag.NewFlagSet("thumbwavectl", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sockPath := fs.String("socket", "", "path to thumbwaved Unix socket")
	fs.Usage = func() {
		_, _ = fmt.Fprintln(stderr, "Usage: thumbwavectl [-socket path] <pair|status|devices|revoke <id>|doctor>")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return 2
	}
	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	switch rest[0] {
	case "doctor":
		rep := doctor.Run(probe)
		rep.Format(stdout)
		if rep.HasFailures() {
			return 1
		}
		return 0

	case "pair":
		client := control.NewClient(*sockPath)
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
		client := control.NewClient(*sockPath)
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
		return 0

	case "devices":
		client := control.NewClient(*sockPath)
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
		client := control.NewClient(*sockPath)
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

	default:
		_, _ = fmt.Fprintf(stderr, "unknown command: %s\n", rest[0])
		fs.Usage()
		return 2
	}
}
