package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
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
		BackendFactory: func(string) backend.Backend {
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
		DisableMDNS:    false,
		BackendFactory: func(string) backend.Backend { return backend.NewFake("generic", 8) },
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}

	wlan := net.Interface{Index: 1, Name: "wlan0", Flags: net.FlagUp | net.FlagMulticast}
	ncm := net.Interface{Index: 2, Name: "ncm0", Flags: net.FlagUp | net.FlagMulticast}
	ncmReplugged := net.Interface{Index: 5, Name: "ncm0", Flags: net.FlagUp | net.FlagMulticast}
	docker := net.Interface{Index: 3, Name: "docker0", Flags: net.FlagUp | net.FlagMulticast}

	var mu sync.Mutex
	currentIfaces := []net.Interface{wlan, docker}
	ifaceIPs := map[string][]net.Addr{
		"wlan0":   {&net.IPNet{IP: net.ParseIP("192.168.1.10"), Mask: net.CIDRMask(24, 32)}},
		"ncm0":    {&net.IPNet{IP: net.ParseIP("10.42.151.237"), Mask: net.CIDRMask(24, 32)}},
		"docker0": {&net.IPNet{IP: net.ParseIP("172.17.0.1"), Mask: net.CIDRMask(16, 32)}},
	}

	d.listIfaces = func() ([]net.Interface, error) {
		mu.Lock()
		defer mu.Unlock()
		out := make([]net.Interface, len(currentIfaces))
		copy(out, currentIfaces)
		return out, nil
	}
	d.addrsOf = func(iface net.Interface) ([]net.Addr, error) {
		mu.Lock()
		defer mu.Unlock()
		return ifaceIPs[iface.Name], nil
	}

	var registerCount, shutdownCount int
	var lastRegisteredNames []string
	d.registerMDNS = func(_, _, _ string, _ int, _ []string, ifaces []net.Interface) (mdnsServer, error) {
		mu.Lock()
		defer mu.Unlock()
		registerCount++
		lastRegisteredNames = make([]string, len(ifaces))
		for i, f := range ifaces {
			lastRegisteredNames[i] = f.Name
		}
		return &fakeMDNSServer{onShutdown: func() {
			mu.Lock()
			shutdownCount++
			mu.Unlock()
		}}, nil
	}

	// 1. Start() with DisableMDNS=false registers wlan0 (excluding docker0) and starts watch loop.
	if err := d.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = d.Shutdown(ctx)
	}()

	mu.Lock()
	if registerCount != 1 || shutdownCount != 0 || len(lastRegisteredNames) != 1 || lastRegisteredNames[0] != "wlan0" {
		t.Fatalf("step 1: reg=%d shut=%d names=%v", registerCount, shutdownCount, lastRegisteredNames)
	}
	mu.Unlock()

	// 2. Same interfaces/IPs on next tick -> no-op.
	d.refreshMDNS()
	mu.Lock()
	if registerCount != 1 || shutdownCount != 0 {
		t.Fatalf("step 2 expected no-op: reg=%d shut=%d", registerCount, shutdownCount)
	}
	mu.Unlock()

	// 3. Hot-plug USB tethering (ncm0) -> shuts down old and re-registers wlan0 + ncm0.
	mu.Lock()
	currentIfaces = []net.Interface{wlan, ncm, docker}
	mu.Unlock()
	d.refreshMDNS()
	mu.Lock()
	if registerCount != 2 || shutdownCount != 1 || len(lastRegisteredNames) != 2 ||
		lastRegisteredNames[0] != "wlan0" || lastRegisteredNames[1] != "ncm0" {
		t.Fatalf("step 3 hot-plug: reg=%d shut=%d names=%v", registerCount, shutdownCount, lastRegisteredNames)
	}
	mu.Unlock()

	// 4. Rapid USB replug (new iface.Index, same name/IP) + Wi-Fi IP change -> re-registers.
	mu.Lock()
	currentIfaces = []net.Interface{wlan, ncmReplugged}
	ifaceIPs["wlan0"] = []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.1.99"), Mask: net.CIDRMask(24, 32)}}
	mu.Unlock()
	d.refreshMDNS()
	mu.Lock()
	if registerCount != 3 || shutdownCount != 2 {
		t.Fatalf("step 4 index/ip change: reg=%d shut=%d", registerCount, shutdownCount)
	}
	mu.Unlock()

	// 5. All LAN interfaces disappear -> shuts down active mDNS without re-registering.
	mu.Lock()
	currentIfaces = []net.Interface{docker}
	mu.Unlock()
	d.refreshMDNS()
	mu.Lock()
	if registerCount != 3 || shutdownCount != 3 {
		t.Fatalf("step 5 unplug all: reg=%d shut=%d", registerCount, shutdownCount)
	}
	mu.Unlock()

	// 6. Bring wlan0 back so mDNS is active, then Shutdown() tears down active mDNS + watch loop.
	mu.Lock()
	currentIfaces = []net.Interface{wlan}
	mu.Unlock()
	d.refreshMDNS()
	mu.Lock()
	if registerCount != 4 || shutdownCount != 3 {
		t.Fatalf("step 6 re-enable: reg=%d shut=%d", registerCount, shutdownCount)
	}
	mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := d.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	mu.Lock()
	if shutdownCount != 4 {
		t.Fatalf("step 6 shutdown did not stop active mDNS: shut=%d, want 4", shutdownCount)
	}
	mu.Unlock()

	// 7. Post-shutdown refreshMDNS is a no-op.
	d.refreshMDNS()
	mu.Lock()
	if registerCount != 4 {
		t.Fatalf("step 7 post-shutdown registered: reg=%d, want 4", registerCount)
	}
	mu.Unlock()
}

func TestParseLogLevel(t *testing.T) {
	cases := []struct {
		in      string
		want    slog.Level
		wantErr bool
	}{
		{"", slog.LevelInfo, false},
		{"info", slog.LevelInfo, false},
		{"INFO", slog.LevelInfo, false},
		{"debug", slog.LevelDebug, false},
		{"warn", slog.LevelWarn, false},
		{"warning", slog.LevelWarn, false},
		{"error", slog.LevelError, false},
		{"verbose", slog.LevelInfo, true},
	}
	for _, tc := range cases {
		got, err := parseLogLevel(tc.in)
		if (err != nil) != tc.wantErr {
			t.Errorf("parseLogLevel(%q) err=%v, wantErr=%v", tc.in, err, tc.wantErr)
			continue
		}
		if !tc.wantErr && got != tc.want {
			t.Errorf("parseLogLevel(%q) = %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestDaemonDSUServerLifecycle(t *testing.T) {
	// 1. Empty DSUAddr disables DSU server.
	dir1 := t.TempDir()
	d1, err := NewDaemon(DaemonConfig{
		HostName:       "no-dsu",
		TCPAddr:        "127.0.0.1:0",
		UDPAddr:        "127.0.0.1:0",
		DSUAddr:        "",
		SocketPath:     filepath.Join(dir1, "thumbwaved.sock"),
		StateDir:       filepath.Join(dir1, "state"),
		DisableMDNS:    true,
		BackendFactory: func(string) backend.Backend { return backend.NewFake("generic", 8) },
	})
	if err != nil {
		t.Fatalf("NewDaemon(no-dsu): %v", err)
	}
	if err := d1.Start(); err != nil {
		t.Fatalf("Start(no-dsu): %v", err)
	}
	if addr := d1.DSUAddr(); addr != "" {
		t.Fatalf("expected empty DSUAddr when disabled, got %q", addr)
	}
	ctx1, cancel1 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel1()
	if err := d1.Shutdown(ctx1); err != nil {
		t.Fatalf("Shutdown(no-dsu): %v", err)
	}

	// 2. Non-empty DSUAddr binds DSU server and closes cleanly on Shutdown.
	dir2 := t.TempDir()
	d2, err := NewDaemon(DaemonConfig{
		HostName:       "with-dsu",
		TCPAddr:        "127.0.0.1:0",
		UDPAddr:        "127.0.0.1:0",
		DSUAddr:        "127.0.0.1:0",
		SocketPath:     filepath.Join(dir2, "thumbwaved.sock"),
		StateDir:       filepath.Join(dir2, "state"),
		DisableMDNS:    true,
		BackendFactory: func(string) backend.Backend { return backend.NewFake("generic", 8) },
	})
	if err != nil {
		t.Fatalf("NewDaemon(with-dsu): %v", err)
	}
	if err := d2.Start(); err != nil {
		t.Fatalf("Start(with-dsu): %v", err)
	}
	dsuAddr := d2.DSUAddr()
	if dsuAddr == "" {
		t.Fatal("expected non-empty DSUAddr when enabled")
	}

	ctx2, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	if err := d2.Shutdown(ctx2); err != nil {
		t.Fatalf("Shutdown(with-dsu): %v", err)
	}
	if d2.DSUAddr() != "" {
		t.Fatalf("expected empty DSUAddr after shutdown, got %q", d2.DSUAddr())
	}
}

func TestDaemonProfileAttachAndLiveSwitch(t *testing.T) {
	dir := t.TempDir()
	sockPath := filepath.Join(dir, "thumbwaved.sock")
	d, err := NewDaemon(DaemonConfig{
		HostName:       "profile-host",
		TCPAddr:        "127.0.0.1:0",
		UDPAddr:        "127.0.0.1:0",
		DSUAddr:        "127.0.0.1:0",
		SocketPath:     sockPath,
		StateDir:       filepath.Join(dir, "state"),
		DisableMDNS:    true,
		BackendFactory: func(string) backend.Backend { return backend.NewFake("generic", 8) },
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

	ctl := control.NewClient(sockPath)
	pairResp, err := ctl.Pair(context.Background())
	if err != nil {
		t.Fatalf("Pair: %v", err)
	}
	u, err := url.Parse(pairResp.URI)
	if err != nil {
		t.Fatalf("parse pair URI: %v", err)
	}
	hostPub, err := base64.RawURLEncoding.DecodeString(u.Query().Get("pk"))
	if err != nil {
		t.Fatalf("decode pk: %v", err)
	}

	clientKey, _ := transport.GenerateStaticKeypair(nil)
	rawConn, err := net.DialTimeout("tcp", d.TCPAddr(), 2*time.Second)
	if err != nil {
		t.Fatalf("Dial tcp: %v", err)
	}
	defer rawConn.Close()
	nc, err := transport.DialNoise(rawConn, clientKey, hostPub, nil)
	if err != nil {
		t.Fatalf("DialNoise: %v", err)
	}

	if err := nc.WriteControl(transport.PairRequest{
		ProtocolVersion: transport.ProtocolVersion,
		Token:           pairResp.Token,
	}); err != nil {
		t.Fatalf("PairRequest: %v", err)
	}
	if _, msg, err := nc.ReadControl(); err != nil {
		t.Fatalf("PairResult read: %v", err)
	} else if pr, ok := msg.(transport.PairResult); !ok || !pr.OK {
		t.Fatalf("PairResult = %#v", msg)
	}

	if err := nc.WriteControl(transport.ClientHello{
		ProtocolVersion: transport.ProtocolVersion,
		DeviceName:      "Pixel-Test",
	}); err != nil {
		t.Fatalf("ClientHello: %v", err)
	}
	if _, msg, err := nc.ReadControl(); err != nil {
		t.Fatalf("ServerHello read: %v", err)
	} else if sh, ok := msg.(transport.ServerHello); !ok {
		t.Fatalf("expected ServerHello, got %T", msg)
	} else {
		hasDS := false
		for _, m := range sh.SupportedModes {
			if m == "dualsense" {
				hasDS = true
				break
			}
		}
		if !hasDS {
			t.Fatalf("ServerHello.SupportedModes = %v, want dualsense included", sh.SupportedModes)
		}
	}
	if _, msg, err := nc.ReadControl(); err != nil {
		t.Fatalf("SlotAssigned read: %v", err)
	} else if _, ok := msg.(transport.SlotAssigned); !ok {
		t.Fatalf("expected SlotAssigned, got %T", msg)
	}

	// On attach, host emits SetMotionConfig + ProfileSync for default-generic.
	_, attachMC, err := nc.ReadControl()
	if err != nil {
		t.Fatalf("attach SetMotionConfig read: %v", err)
	}
	if mc, ok := attachMC.(transport.SetMotionConfig); !ok || mc.Enabled {
		t.Fatalf("attach SetMotionConfig = %#v, want Enabled=false", attachMC)
	}
	if _, attachPS, err := nc.ReadControl(); err != nil {
		t.Fatalf("attach ProfileSync read: %v", err)
	} else if _, ok := attachPS.(transport.ProfileSync); !ok {
		t.Fatalf("expected ProfileSync, got %T", attachPS)
	}

	// Live switch via control API targeted at slot 0 -> emits ModeChanged + SetMotionConfig{Enabled:true} + ProfileSync without dropping session.
	slot0 := 0
	if _, err := ctl.UseProfile(context.Background(), "eden-motion", &slot0); err != nil {
		t.Fatalf("UseProfile(eden-motion, slot0): %v", err)
	}
	_, liveMode, err := nc.ReadControl()
	if err != nil {
		t.Fatalf("live ModeChanged read: %v", err)
	}
	if mc, ok := liveMode.(transport.ModeChanged); !ok || mc.ActiveMode != "generic_dsu" || mc.Switching {
		t.Fatalf("live ModeChanged = %#v, want ActiveMode=generic_dsu Switching=false", liveMode)
	}
	_, liveMC, err := nc.ReadControl()
	if err != nil {
		t.Fatalf("live SetMotionConfig read: %v", err)
	}
	if mc, ok := liveMC.(transport.SetMotionConfig); !ok || !mc.Enabled || mc.TargetHz != 100 {
		t.Fatalf("live SetMotionConfig = %#v, want Enabled=true TargetHz=100", liveMC)
	}
	_, livePS, err := nc.ReadControl()
	if err != nil {
		t.Fatalf("live ProfileSync read: %v", err)
	}
	if ps, ok := livePS.(transport.ProfileSync); !ok {
		t.Fatalf("expected ProfileSync, got %T", livePS)
	} else if !json.Valid(ps.Profile) {
		t.Fatalf("invalid ProfileSync JSON: %s", ps.Profile)
	}
	if d.Status().ActiveSessions != 1 {
		t.Fatalf("ActiveSessions = %d, want 1", d.Status().ActiveSessions)
	}
}

func TestDaemonAttachesDualSenseFromActiveProfile(t *testing.T) {
	stateDir := t.TempDir()
	sock := filepath.Join(t.TempDir(), "thumbwaved.sock")
	d, err := NewDaemon(DaemonConfig{
		HostName:    "test-host",
		TCPAddr:     "127.0.0.1:0",
		UDPAddr:     "127.0.0.1:0",
		DSUAddr:     "127.0.0.1:0",
		SocketPath:  sock,
		StateDir:    stateDir,
		DisableMDNS: true,
		BackendFactory: func(mode string) backend.Backend {
			if mode == "dualsense" {
				return backend.NewFake("dualsense", 8)
			}
			return backend.NewFake("generic", 8)
		},
	})
	if err != nil {
		t.Fatalf("NewDaemon: %v", err)
	}
	if err := d.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = d.Shutdown(context.Background()) }()

	ctl := control.NewClient(sock)
	if _, err := ctl.UseProfile(context.Background(), "dualsense", nil); err != nil {
		t.Fatalf("UseProfile(dualsense, nil): %v", err)
	}
	pairResp, err := ctl.Pair(context.Background())
	if err != nil {
		t.Fatalf("Pair: %v", err)
	}
	u, err := url.Parse(pairResp.URI)
	if err != nil {
		t.Fatalf("parse URI: %v", err)
	}
	hostPub, err := base64.RawURLEncoding.DecodeString(u.Query().Get("pk"))
	if err != nil {
		t.Fatalf("decode pk: %v", err)
	}
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	rawConn, err := net.DialTimeout("tcp", d.TCPAddr(), time.Second)
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	defer rawConn.Close()
	nc, err := transport.DialNoise(rawConn, clientKey, hostPub, nil)
	if err != nil {
		t.Fatalf("DialNoise: %v", err)
	}

	if err := nc.WriteControl(transport.PairRequest{
		ProtocolVersion: transport.ProtocolVersion,
		Token:           pairResp.Token,
	}); err != nil {
		t.Fatalf("PairRequest: %v", err)
	}
	if _, _, err := nc.ReadControl(); err != nil {
		t.Fatalf("PairResult read: %v", err)
	}
	if err := nc.WriteControl(transport.ClientHello{
		ProtocolVersion: transport.ProtocolVersion,
		DeviceName:      "Pixel-DS",
	}); err != nil {
		t.Fatalf("ClientHello: %v", err)
	}
	if _, _, err := nc.ReadControl(); err != nil {
		t.Fatalf("ServerHello read: %v", err)
	}
	_, msg, err := nc.ReadControl()
	if err != nil {
		t.Fatalf("SlotAssigned read: %v", err)
	}
	sa, ok := msg.(transport.SlotAssigned)
	if !ok || sa.ActiveMode != "dualsense" {
		t.Fatalf("SlotAssigned = %#v, want ActiveMode=dualsense", msg)
	}
	_, attachMC, err := nc.ReadControl()
	if err != nil {
		t.Fatalf("attach SetMotionConfig read: %v", err)
	}
	if mc, ok := attachMC.(transport.SetMotionConfig); !ok || !mc.Enabled || mc.TargetHz != 100 {
		t.Fatalf("dualsense attach SetMotionConfig = %#v, want Enabled=true TargetHz=100", attachMC)
	}
}
