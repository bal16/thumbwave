package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/bal16/thumbwave/host/internal/session"
)

func validateMaxSlots(n int) error {
	if n < 1 || n > session.DefaultMaxSlots {
		return fmt.Errorf("-max-slots must be 1..%d, got %d", session.DefaultMaxSlots, n)
	}
	return nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return slog.LevelDebug, nil
	case "", "info":
		return slog.LevelInfo, nil
	case "warn", "warning":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return slog.LevelInfo, fmt.Errorf("invalid -log-level %q (expected debug, info, warn, or error)", raw)
	}
}

func main() {
	var cfg DaemonConfig
	var logLevelStr string
	var showVersion bool
	flag.StringVar(&cfg.HostName, "name", "", "host display name (defaults to OS hostname)")
	flag.StringVar(&cfg.TCPAddr, "tcp", defaultTCPAddr, "TCP control listen address")
	flag.StringVar(&cfg.UDPAddr, "udp", defaultUDPAddr, "UDP data listen address")
	flag.StringVar(&cfg.DSUAddr, "dsu-addr", defaultDSUAddr, "Cemuhook DSU UDP listen address (empty to disable)")
	flag.StringVar(&cfg.SocketPath, "socket", "", "local Unix socket path")
	flag.StringVar(&cfg.StateDir, "state-dir", "", "directory for host key and trusted devices")
	flag.BoolVar(&cfg.DisableMDNS, "no-mdns", false, "disable mDNS advertisement")
	flag.StringVar(&logLevelStr, "log-level", "info", "log level: debug, info, warn, error")
	flag.IntVar(&cfg.MaxSlots, "max-slots", session.DefaultMaxSlots, "maximum concurrent player slots (1..4)")
	flag.BoolVar(&showVersion, "version", false, "print version and exit")
	flag.Parse()

	if showVersion {
		_, _ = fmt.Fprint(os.Stdout, formatVersion("thumbwaved", version))
		os.Exit(0)
	}

	if os.Geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "thumbwaved must not run as root; grant /dev/uinput access via udev rules")
		os.Exit(1)
	}

	if err := validateMaxSlots(cfg.MaxSlots); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}

	level, err := parseLogLevel(logLevelStr)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	cfg.Logger = logger

	d, err := NewDaemon(cfg)
	if err != nil {
		logger.Error("daemon init failed", "err", err)
		os.Exit(1)
	}
	if err := d.Start(); err != nil {
		logger.Error("daemon start failed", "err", err)
		os.Exit(1)
	}
	logger.Info("listening",
		"host", d.cfg.HostName,
		"tcp", d.TCPAddr(),
		"udp", fmt.Sprintf(":%d", d.UDPPort()),
		"socket", d.apiSrv.SocketPath(),
	)

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	<-sigCtx.Done()
	stop()

	logger.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	shutdownErr := d.Shutdown(shutdownCtx)
	cancel()
	if shutdownErr != nil {
		logger.Error("shutdown failed", "err", shutdownErr)
		os.Exit(1)
	}
}
