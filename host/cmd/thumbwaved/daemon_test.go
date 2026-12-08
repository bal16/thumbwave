package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/transport"
)

func testUnixClient(sockPath string) *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
		},
		Timeout: 2 * time.Second,
	}
}

func TestDaemonEndToEndPairConnectAndGracefulShutdown(t *testing.T) {
	dir := t.TempDir()
	sockPath := filepath.Join(dir, "thumbwaved.sock")
	stateDir := filepath.Join(dir, "state")

	var fakeBE *backend.Fake
	d, err := NewDaemon(DaemonConfig{
		HostName:    "test-host",
		TCPAddr:     "127.0.0.1:0",
		UDPAddr:     "127.0.0.1:0",
		SocketPath:  sockPath,
		StateDir:    stateDir,
		DisableMDNS: true,
		BackendFactory: func() backend.Backend {
			fakeBE = backend.NewFake("generic", 8)
			return fakeBE
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	if err := d.Start(); err != nil {
		t.Fatalf("d.Start: %v", err)
	}

	httpClient := testUnixClient(sockPath)

	// 1) Request a pairing token via POST /v1/pair.
	resp, err := httpClient.Post("http://unix/v1/pair", "application/json", nil)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("POST /v1/pair: status=%v err=%v", resp, err)
	}
	var pairResp control.PairResponse
	if err := json.NewDecoder(resp.Body).Decode(&pairResp); err != nil {
		t.Fatalf("decode pairResp: %v", err)
	}
	_ = resp.Body.Close()

	u, err := url.Parse(pairResp.URI)
	if err != nil {
		t.Fatalf("parse pairing URI: %v", err)
	}
	hostPub, err := base64.RawURLEncoding.DecodeString(u.Query().Get("pk"))
	if err != nil || len(hostPub) != 32 {
		t.Fatalf("invalid pk in URI: %v", err)
	}

	// 2) Dial TCP Noise_IK, pair, and complete ClientHello -> ServerHello + SlotAssigned.
	clientStatic, _ := transport.GenerateStaticKeypair(nil)
	rawConn, err := net.DialTimeout("tcp", d.TCPAddr(), 2*time.Second)
	if err != nil {
		t.Fatalf("dial tcp: %v", err)
	}
	nc, err := transport.DialNoise(rawConn, clientStatic, hostPub, nil)
	if err != nil {
		t.Fatalf("DialNoise: %v", err)
	}
	defer nc.Close()

	if err := nc.WriteControl(transport.PairRequest{ProtocolVersion: 0, Token: pairResp.Token}); err != nil {
		t.Fatalf("write PairRequest: %v", err)
	}
	mt, msg, err := nc.ReadControl()
	if err != nil || mt != transport.CtrlPairResult {
		t.Fatalf("read PairResult: type=0x%02x msg=%#v err=%v", mt, msg, err)
	}
	if err := nc.WriteControl(transport.ClientHello{
		ProtocolVersion: 0,
		DeviceName:      "Pixel 8",
		Platform:        "android",
		Caps:            transport.ClientCapsPayload{HasVibrator: true, AndroidSDK: 34},
	}); err != nil {
		t.Fatalf("write ClientHello: %v", err)
	}
	mt, _, err = nc.ReadControl()
	if err != nil || mt != transport.CtrlServerHello {
		t.Fatalf("read ServerHello: type=0x%02x err=%v", mt, err)
	}
	mt, _, err = nc.ReadControl()
	if err != nil || mt != transport.CtrlSlotAssigned {
		t.Fatalf("read SlotAssigned: type=0x%02x err=%v", mt, err)
	}

	// 3) Check GET /v1/status and GET /v1/devices.
	resp, err = httpClient.Get("http://unix/v1/status")
	if err != nil {
		t.Fatalf("GET /v1/status: %v", err)
	}
	var st control.StatusResponse
	_ = json.NewDecoder(resp.Body).Decode(&st)
	_ = resp.Body.Close()
	if st.ActiveSessions != 1 || st.TrustedDevices != 1 {
		t.Fatalf("status = %+v, want active=1 trusted=1", st)
	}

	resp, err = httpClient.Get("http://unix/v1/devices")
	if err != nil {
		t.Fatalf("GET /v1/devices: %v", err)
	}
	var devs control.DevicesResponse
	_ = json.NewDecoder(resp.Body).Decode(&devs)
	_ = resp.Body.Close()
	if len(devs.Devices) != 1 || devs.Devices[0].Name != "Pixel 8" {
		t.Fatalf("devices = %+v, want 1 device named Pixel 8", devs.Devices)
	}

	// 4) Graceful shutdown must send StopAll + Disconnect, close fakeBE, and unlink Unix socket.
	ctrlEvents := make(chan uint8, 4)
	go func() {
		for {
			tpe, _, err := nc.ReadControl()
			if err != nil {
				close(ctrlEvents)
				return
			}
			ctrlEvents <- tpe
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := d.Shutdown(ctx); err != nil {
		t.Fatalf("d.Shutdown: %v", err)
	}

	var gotStopAll, gotDisconnect bool
	for ev := range ctrlEvents {
		if ev == transport.CtrlStopAll {
			gotStopAll = true
		}
		if ev == transport.CtrlDisconnect {
			gotDisconnect = true
		}
	}
	if !gotStopAll || !gotDisconnect {
		t.Fatalf("shutdown control events: stopAll=%v disconnect=%v, want both true", gotStopAll, gotDisconnect)
	}
	if !fakeBE.Closed() {
		t.Fatal("virtual backend was not closed on shutdown")
	}
	if _, err := os.Stat(sockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unix socket still exists after shutdown: %v", err)
	}
}

type fakeMDNSServer struct {
	onShutdown func()
}

func (f *fakeMDNSServer) Shutdown() {
	if f.onShutdown != nil {
		f.onShutdown()
	}
}

func TestDaemon_RefreshMDNSHotPlug(t *testing.T) {
	tmp := t.TempDir()
	d, err := NewDaemon(DaemonConfig{
		HostName:       "hotplug-test",
		TCPAddr:        "127.0.0.1:0",
		UDPAddr:        "127.0.0.1:0",
		SocketPath:     filepath.Join(tmp, "thumbwaved.sock"),
		StateDir:       filepath.Join(tmp, "state"),
		DisableMDNS:    true,
		BackendFactory: func() backend.Backend { return backend.NewFake("generic", 8) },
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	if err := d.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = d.Shutdown(ctx)
	}()

	wlan := net.Interface{Index: 1, Name: "wlan0", Flags: net.FlagUp | net.FlagMulticast}
	ncm := net.Interface{Index: 2, Name: "ncm0", Flags: net.FlagUp | net.FlagMulticast}
	docker := net.Interface{Index: 3, Name: "docker0", Flags: net.FlagUp | net.FlagMulticast}

	var currentIfaces []net.Interface
	ifaceIPs := map[string][]net.Addr{
		"wlan0":   {&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)}},
		"ncm0":    {&net.IPNet{IP: net.ParseIP("10.42.151.237"), Mask: net.CIDRMask(24, 32)}},
		"docker0": {&net.IPNet{IP: net.ParseIP("172.17.0.1"), Mask: net.CIDRMask(16, 32)}},
	}

	d.listIfaces = func() ([]net.Interface, error) { return currentIfaces, nil }
	d.addrsOf = func(iface net.Interface) ([]net.Addr, error) { return ifaceIPs[iface.Name], nil }

	var registerCount, shutdownCount int
	var lastRegisteredNames []string
	d.registerMDNS = func(_, _, _ string, _ int, _ []string, ifaces []net.Interface) (mdnsServer, error) {
		registerCount++
		lastRegisteredNames = make([]string, len(ifaces))
		for i, f := range ifaces {
			lastRegisteredNames[i] = f.Name
		}
		return &fakeMDNSServer{onShutdown: func() { shutdownCount++ }}, nil
	}

	// 1. Initial Wi-Fi + excluded docker0 -> registers only wlan0.
	currentIfaces = []net.Interface{wlan, docker}
	d.refreshMDNS()
	if registerCount != 1 || shutdownCount != 0 || len(lastRegisteredNames) != 1 || lastRegisteredNames[0] != "wlan0" {
		t.Fatalf("step 1: reg=%d shut=%d names=%v", registerCount, shutdownCount, lastRegisteredNames)
	}

	// 2. Same interfaces/IPs on next tick -> no-op.
	d.refreshMDNS()
	if registerCount != 1 || shutdownCount != 0 {
		t.Fatalf("step 2 expected no-op: reg=%d shut=%d", registerCount, shutdownCount)
	}

	// 3. Hot-plug USB tethering (ncm0) -> shuts down old and re-registers both wlan0 and ncm0.
	currentIfaces = []net.Interface{wlan, ncm, docker}
	d.refreshMDNS()
	if registerCount != 2 || shutdownCount != 1 || len(lastRegisteredNames) != 2 {
		t.Fatalf("step 3 hot-plug: reg=%d shut=%d names=%v", registerCount, shutdownCount, lastRegisteredNames)
	}

	// 4. All LAN interfaces disappear -> shuts down active mDNS without re-registering.
	currentIfaces = []net.Interface{docker}
	d.refreshMDNS()
	if registerCount != 2 || shutdownCount != 2 {
		t.Fatalf("step 4 unplug all: reg=%d shut=%d", registerCount, shutdownCount)
	}

	// 5. After Shutdown(), refreshMDNS is a no-op.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := d.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	currentIfaces = []net.Interface{wlan}
	d.refreshMDNS()
	if registerCount != 2 {
		t.Fatalf("step 5 post-shutdown registered: reg=%d, want 2", registerCount)
	}
}
