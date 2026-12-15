package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/packaging/completions"
)

const dynamicCompleteTimeout = 200 * time.Millisecond

// version is overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func formatVersion(bin, ver string) string {
	return fmt.Sprintf("%s %s\n", bin, ver)
}

func runCompletion(args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		_, _ = fmt.Fprintln(stderr, "Usage: thumbwavectl completion <bash|zsh>")
		return 2
	}
	switch args[0] {
	case "bash":
		_, _ = io.WriteString(stdout, completions.ThumbwavectlBash)
		return 0
	case "zsh":
		_, _ = io.WriteString(stdout, completions.ThumbwavectlZsh)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "unsupported shell %q (expected bash or zsh)\n", args[0])
		return 2
	}
}

func runDynamicComplete(args []string, sockPath string, stdout, _ io.Writer) int {
	if len(args) != 1 {
		return 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), dynamicCompleteTimeout)
	defer cancel()

	client := control.NewClient(sockPath)
	switch args[0] {
	case "profiles":
		resp, err := client.ListProfiles(ctx)
		if err != nil {
			return 0
		}
		for _, p := range resp.Profiles {
			_, _ = fmt.Fprintln(stdout, p.ID)
		}
	case "devices":
		devices, err := client.ListDevices(ctx)
		if err != nil {
			return 0
		}
		for _, d := range devices {
			_, _ = fmt.Fprintln(stdout, d.ID)
		}
	}
	return 0
}
