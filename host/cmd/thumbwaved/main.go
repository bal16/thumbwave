package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	if os.Geteuid() == 0 {
		fmt.Fprintln(os.Stderr, "thumbwaved must not run as root; grant /dev/uinput access via udev rules")
		os.Exit(1)
	}

	var cfg DaemonConfig
	flag.StringVar(&cfg.HostName, "name", "", "host display name (defaults to OS hostname)")
	flag.StringVar(&cfg.TCPAddr, "tcp", defaultTCPAddr, "TCP control listen address")
	flag.StringVar(&cfg.UDPAddr, "udp", defaultUDPAddr, "UDP data listen address")
	flag.StringVar(&cfg.SocketPath, "socket", "", "local Unix socket path")
	flag.StringVar(&cfg.StateDir, "state-dir", "", "directory for host key and trusted devices")
	flag.BoolVar(&cfg.DisableMDNS, "no-mdns", false, "disable mDNS advertisement")
	flag.Parse()

	d, err := NewDaemon(cfg)
	if err != nil {
		log.Fatalf("thumbwaved init: %v", err)
	}
	if err := d.Start(); err != nil {
		log.Fatalf("thumbwaved start: %v", err)
	}
	log.Printf("thumbwaved listening tcp=%s udp=:%d socket=%s", d.TCPAddr(), d.UDPPort(), d.apiSrv.SocketPath())

	sigCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-sigCtx.Done()

	log.Println("thumbwaved shutting down...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := d.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("thumbwaved shutdown: %v", err)
	}
}
