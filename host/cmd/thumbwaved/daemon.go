package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/flynn/noise"
	"github.com/grandcat/zeroconf"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/backend/dsu"
	"github.com/bal16/thumbwave/host/internal/backend/dualsense"
	"github.com/bal16/thumbwave/host/internal/backend/generic"
	"github.com/bal16/thumbwave/host/internal/control"
	"github.com/bal16/thumbwave/host/internal/model"
	"github.com/bal16/thumbwave/host/internal/profile"
	"github.com/bal16/thumbwave/host/internal/session"
	"github.com/bal16/thumbwave/host/internal/transport"
)

const (
	defaultTCPAddr    = ":47800"
	defaultUDPAddr    = ":47801"
	defaultDSUAddr    = "127.0.0.1:26760"
	mdnsService       = "_thumbwave._tcp"
	mdnsDomain        = "local."
	mdnsWatchInterval = 5 * time.Second
)

type DaemonConfig struct {
	HostName    string
	TCPAddr     string
	UDPAddr     string
	DSUAddr     string
	SocketPath  string
	StateDir    string
	ProfilePath string
	DisableMDNS bool
	// MaxSlots bounds concurrent Player Slots (1..4, thumbwaved
	// validates at startup). Zero defaults to session.DefaultMaxSlots.
	MaxSlots int
	// BackendFactory optionally overrides Registry backend creation.
	BackendFactory func(mode string) backend.Backend
	// Registry supplies mode metadata and backend constructors.
	// Nil defaults to backend.DefaultModeRegistry with the built-in
	// generic and dualsense constructors registered by the daemon.
	// A caller-supplied Registry must carry its own constructors;
	// profile mode validation always uses the built-in mode seed.
	Registry *backend.Registry
	Logger   *slog.Logger
}

type mdnsServer interface {
	Shutdown()
}

type Daemon struct {
	cfg      DaemonConfig
	registry *backend.Registry
	logger   *slog.Logger
	hostKey  noise.DHKey
	store    *session.DeviceStore
	pairMgr  *session.PairManager
	profiles *profile.Store

	tcpLn    net.Listener
	udpConn  *net.UDPConn
	dsuSrv   *dsu.Server
	demuxer  *session.UDPDemuxer
	sessions *session.Manager
	apiSrv   *control.Server
	mdnsMu   sync.Mutex
	mdnsSrv  mdnsServer
	mdnsKey  string

	listIfaces   func() ([]net.Interface, error)
	addrsOf      func(net.Interface) ([]net.Addr, error)
	registerMDNS func(instance, service, domain string, port int, text []string, ifaces []net.Interface) (mdnsServer, error)

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	shutdownOnce sync.Once
}

func defaultStateDir() string {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "thumbwave")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return fmt.Sprintf("/tmp/thumbwave-%d", os.Getuid())
	}
	return filepath.Join(home, ".local", "state", "thumbwave")
}

func NewDaemon(cfg DaemonConfig) (*Daemon, error) {
	if cfg.HostName == "" {
		h, err := os.Hostname()
		if err != nil || h == "" {
			h = "thumbwave-host"
		}
		cfg.HostName = h
	}
	explicitStateDir := cfg.StateDir != ""
	if cfg.TCPAddr == "" {
		cfg.TCPAddr = defaultTCPAddr
	}
	if cfg.UDPAddr == "" {
		cfg.UDPAddr = defaultUDPAddr
	}
	if cfg.SocketPath == "" {
		cfg.SocketPath = control.DefaultSocketPath()
	}
	if cfg.StateDir == "" {
		cfg.StateDir = defaultStateDir()
	}
	registry := cfg.Registry
	if registry == nil {
		registry = backend.DefaultModeRegistry()
		// The daemon owns constructor wiring for its default registry.
		// A caller-supplied Registry must carry its own constructors.
		if cfg.BackendFactory == nil {
			constructors := []struct {
				name string
				fn   func() backend.Backend
			}{
				{backend.ModeGeneric, func() backend.Backend { return generic.New() }},
				{backend.ModeDualSense, func() backend.Backend { return dualsense.New() }},
			}
			for _, c := range constructors {
				if err := registry.RegisterBackend(c.name, c.fn); err != nil {
					return nil, fmt.Errorf("register %s backend: %w", c.name, err)
				}
			}
		}
	}

	hostKey, err := loadOrCreateHostKey(filepath.Join(cfg.StateDir, "host_key.json"))
	if err != nil {
		return nil, fmt.Errorf("load host key: %w", err)
	}
	store, err := session.OpenDeviceStore(filepath.Join(cfg.StateDir, "trusted_clients.json"))
	if err != nil {
		return nil, fmt.Errorf("open device store: %w", err)
	}
	pairMgr := session.NewPairManager(store, session.PairConfig{})

	profilePath := cfg.ProfilePath
	if profilePath == "" {
		if explicitStateDir {
			profilePath = filepath.Join(cfg.StateDir, "profiles.json")
		} else {
			profilePath = profile.DefaultPath()
		}
	}
	profiles, err := profile.OpenStore(profilePath)
	if err != nil {
		return nil, fmt.Errorf("open profile store: %w", err)
	}

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Daemon{
		cfg:        cfg,
		registry:   registry,
		logger:     logger,
		hostKey:    hostKey,
		store:      store,
		pairMgr:    pairMgr,
		profiles:   profiles,
		listIfaces: net.Interfaces,
		addrsOf: func(iface net.Interface) ([]net.Addr, error) {
			return iface.Addrs()
		},
		registerMDNS: func(instance, service, domain string, port int, text []string, ifaces []net.Interface) (mdnsServer, error) {
			srv, err := zeroconf.Register(instance, service, domain, port, text, ifaces)
			if err != nil {
				return nil, err
			}
			return srv, nil
		},
		ctx:    ctx,
		cancel: cancel,
	}, nil
}

func (d *Daemon) modeRegistry() *backend.Registry {
	if d.registry != nil {
		return d.registry
	}
	return backend.DefaultModeRegistry()
}

func (d *Daemon) Start() (retErr error) {
	defer func() {
		if retErr != nil {
			_ = d.Shutdown(context.Background())
		}
	}()

	tcpLn, err := net.Listen("tcp", d.cfg.TCPAddr)
	if err != nil {
		return fmt.Errorf("listen tcp %s: %w", d.cfg.TCPAddr, err)
	}
	d.tcpLn = tcpLn

	udpAddr, err := net.ResolveUDPAddr("udp", d.cfg.UDPAddr)
	if err != nil {
		return fmt.Errorf("resolve udp %s: %w", d.cfg.UDPAddr, err)
	}
	udpConn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return fmt.Errorf("listen udp %s: %w", d.cfg.UDPAddr, err)
	}
	d.udpConn = udpConn
	d.demuxer = session.NewUDPDemuxer(udpConn)

	var motionSink backend.MotionSink
	if d.cfg.DSUAddr != "" {
		dsuSrv, err := dsu.NewServer(dsu.Config{Addr: d.cfg.DSUAddr})
		if err != nil {
			return fmt.Errorf("init dsu server: %w", err)
		}
		if err := dsuSrv.Start(); err != nil {
			return fmt.Errorf("start dsu server: %w", err)
		}
		d.dsuSrv = dsuSrv
		motionSink = dsuSrv
		d.logger.Info("dsu listening", "addr", dsuSrv.Addr())
	}

	mgr, err := session.NewManager(session.Config{
		BackendFactory: d.cfg.BackendFactory,
		Registry:       d.modeRegistry(),
		MaxSlots:       d.cfg.MaxSlots,
		Demuxer:        d.demuxer,
		MotionSink:     motionSink,
		OnProfileSelect: func(sess *session.Session, selectID string) {
			d.useProfileForSession(sess, selectID)
		},
	})
	if err != nil {
		return fmt.Errorf("init session manager: %w", err)
	}
	d.sessions = mgr

	apiSrv, err := control.NewServer(d.cfg.SocketPath, d)
	if err != nil {
		return fmt.Errorf("init local api: %w", err)
	}
	d.apiSrv = apiSrv

	if !d.cfg.DisableMDNS {
		d.refreshMDNS()
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			d.mdnsWatchLoop()
		}()
	}

	d.wg.Add(3)
	go func() {
		defer d.wg.Done()
		_ = d.demuxer.Run(d.ctx)
	}()
	go func() {
		defer d.wg.Done()
		_ = d.apiSrv.Serve()
	}()
	go func() {
		defer d.wg.Done()
		d.acceptLoop()
	}()

	return nil
}

func (d *Daemon) TCPAddr() string {
	if d.tcpLn == nil {
		return ""
	}
	return d.tcpLn.Addr().String()
}

func (d *Daemon) TCPPort() int {
	if d.tcpLn == nil {
		return 0
	}
	return d.tcpLn.Addr().(*net.TCPAddr).Port
}

func (d *Daemon) UDPPort() int {
	if d.udpConn == nil {
		return 0
	}
	return d.udpConn.LocalAddr().(*net.UDPAddr).Port
}

func (d *Daemon) DSUAddr() string {
	if d.dsuSrv == nil {
		return ""
	}
	return d.dsuSrv.Addr()
}

// Shutdown executes ordered graceful teardown per docs/ARCHITECTURE.md Section 7.
func (d *Daemon) Shutdown(ctx context.Context) error {
	var firstErr error
	d.shutdownOnce.Do(func() {
		d.cancel()

		// 1. Stop mDNS advertisement and stop accepting new TCP connections.
		d.mdnsMu.Lock()
		if d.mdnsSrv != nil {
			d.mdnsSrv.Shutdown()
			d.mdnsSrv = nil
			d.mdnsKey = ""
		}
		d.mdnsMu.Unlock()
		if d.tcpLn != nil {
			_ = d.tcpLn.Close()
		}

		// 2. Close all active sessions (sends StopAll + Disconnect and destroys virtual backends).
		if d.sessions != nil {
			if err := d.sessions.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}

		// 3. Stop UDP demuxer socket and DSU sidecar server.
		if d.udpConn != nil {
			_ = d.udpConn.Close()
		}
		if d.dsuSrv != nil {
			if err := d.dsuSrv.Close(); err != nil && firstErr == nil {
				firstErr = err
			}
		}

		// 4. Shut down and unlink the local Unix socket API.
		if d.apiSrv != nil {
			if err := d.apiSrv.Close(ctx); err != nil && firstErr == nil {
				firstErr = err
			}
		}

		d.wg.Wait()
	})
	return firstErr
}

// CreatePair implements control.API.
func (d *Daemon) CreatePair() (control.PairResponse, error) {
	tok, exp, err := d.pairMgr.IssueToken()
	if err != nil {
		return control.PairResponse{}, fmt.Errorf("create pair: %w", err)
	}
	ifaces, _ := net.Interfaces()
	hosts := control.CandidateHosts(ifaces, d.TCPPort())
	if len(hosts) == 0 {
		hosts = []string{fmt.Sprintf("127.0.0.1:%d", d.TCPPort())}
	}
	uri := session.FormatPairingURI(hosts, d.hostKey.Public, tok, d.cfg.HostName)
	return control.PairResponse{
		URI:       uri,
		Token:     tok,
		ExpiresAt: exp,
	}, nil
}

// Status implements control.API.
func (d *Daemon) Status() control.StatusResponse {
	sessions := []control.SessionInfo{}
	if d.sessions != nil {
		for _, sess := range d.sessions.Sessions() {
			tel := sess.Telemetry()
			sessions = append(sessions, control.SessionInfo{
				Slot:           tel.Slot,
				Mode:           tel.Mode,
				ProfileID:      tel.ProfileID,
				RxPackets:      tel.RxPackets,
				TxPackets:      tel.TxPackets,
				RxDropped:      tel.RxDropped,
				FallbackReason: tel.FallbackReason,
				UptimeSec:      tel.UptimeSec,
			})
		}
	}
	return control.StatusResponse{
		HostName:       d.cfg.HostName,
		TCPPort:        d.TCPPort(),
		UDPPort:        d.UDPPort(),
		ActiveSessions: len(sessions),
		TrustedDevices: len(d.store.List()),
		Sessions:       sessions,
	}
}

// ListDevices implements control.API.
func (d *Daemon) ListDevices() []session.TrustedDevice {
	return d.store.List()
}

// RevokeDevice implements control.API.
func (d *Daemon) RevokeDevice(id string) (bool, error) {
	ok, err := d.pairMgr.RevokeAndDisconnect(id, d.sessions)
	if err != nil {
		return false, fmt.Errorf("revoke device: %w", err)
	}
	if ok {
		// Revoke accepts either a 16-hex fingerprint ID or a 43-char base64url public key;
		// never log raw keys (AGENTS.md Hard Rule 4).
		if len(id) <= 16 {
			d.logger.Info("device revoked", "device_id", id)
		} else {
			d.logger.Info("device revoked")
		}
	}
	return ok, nil
}

// ListProfiles implements control.API.
func (d *Daemon) ListProfiles() (string, []profile.Profile) {
	return d.profiles.Active().ID, d.profiles.List()
}

// UseProfile implements control.API. With a slot it activates the
// profile on that Player Slot only; without one it updates the global
// default for newly attaching slots only and leaves connected
// sessions untouched.
func (d *Daemon) UseProfile(id string, slot *int) (profile.Profile, error) {
	if slot != nil {
		maxSlots := d.cfg.MaxSlots
		if maxSlots <= 0 {
			maxSlots = session.DefaultMaxSlots
		}
		if *slot < 0 || *slot >= maxSlots {
			return profile.Profile{}, fmt.Errorf("use profile %q: slot %d out of range 0..%d: %w", id, *slot, maxSlots-1, profile.ErrInvalidProfile)
		}
		p, ok := d.profiles.Get(id)
		if !ok {
			return profile.Profile{}, fmt.Errorf("use profile %q: %w", id, profile.ErrNotFound)
		}
		if d.sessions == nil {
			return profile.Profile{}, fmt.Errorf("use profile %q for slot %d: %w", id, *slot, session.ErrSlotUnavailable)
		}
		sess := d.sessions.SessionBySlot(*slot)
		if sess == nil {
			return profile.Profile{}, fmt.Errorf("use profile %q for slot %d: %w", id, *slot, session.ErrSlotUnavailable)
		}
		d.useProfileForSession(sess, p.ID)
		d.logger.Info("profile activated for slot", "slot", *slot, "profile_id", p.ID, "mode", p.Mode)
		return p, nil
	}
	p, err := d.profiles.Use(id)
	if err != nil {
		return profile.Profile{}, err
	}
	d.logger.Info("profile activated", "profile_id", p.ID, "mode", p.Mode)
	return p, nil
}

// CreateProfile implements control.API.
func (d *Daemon) CreateProfile(p profile.Profile) (profile.Profile, error) {
	created, err := d.profiles.Create(p)
	if err != nil {
		return profile.Profile{}, err
	}
	d.refreshSessionProfiles("")
	return created, nil
}

// DeleteProfile implements control.API.
func (d *Daemon) DeleteProfile(id string) error {
	if err := d.profiles.Delete(id); err != nil {
		return err
	}
	d.refreshSessionProfiles(id)
	return nil
}

// useProfileForSession applies profile id to one session without
// changing the global active profile or any other slot.
func (d *Daemon) useProfileForSession(sess *session.Session, id string) {
	p, ok := d.profiles.Get(id)
	if !ok {
		d.logger.Warn("profile select rejected", "profile_id", id, "slot", sess.Slot())
		return
	}
	syncRaw, err := d.profiles.MarshalSyncPayloadFor(p.ID)
	if err != nil {
		d.logger.Warn("marshal profile sync failed", "profile_id", p.ID, "slot", sess.Slot(), "err", err)
		return
	}
	if err := sess.SelectProfile(p.ID, p.Mode, p.Motion.Enabled, p.Motion.TargetHz, syncRaw); err != nil {
		d.logger.Warn("apply profile failed", "profile_id", p.ID, "slot", sess.Slot(), "err", err)
	}
}

// resolveSessionProfile returns the profile for pid, falling back to
// the global active profile when pid is empty or unknown.
func (d *Daemon) resolveSessionProfile(profileID string) profile.Profile {
	if p, ok := d.profiles.Get(profileID); ok {
		return p
	}
	return d.profiles.Active()
}

// syncProfileToSession sends p's per-slot ProfileSync to sess without
// switching its backend (mode is clamped to the active backend).
func (d *Daemon) syncProfileToSession(sess *session.Session, p profile.Profile) {
	syncRaw, err := d.profiles.MarshalSyncPayloadFor(p.ID)
	if err != nil {
		d.logger.Warn("marshal profile sync failed", "profile_id", p.ID, "slot", sess.Slot(), "err", err)
		return
	}
	if err := sess.SyncProfile(p.Mode, p.Motion.Enabled, p.Motion.TargetHz, syncRaw); err != nil {
		d.logger.Warn("sync profile failed", "profile_id", p.ID, "slot", sess.Slot(), "err", err)
	}
}

// refreshSessionProfiles re-sends each session its own profile (with
// an up-to-date profile list). Sessions whose profile was deleted
// (deletedID) fall back to the default profile for real: SelectProfile
// switches their backend back to the default profile's mode.
func (d *Daemon) refreshSessionProfiles(deletedID string) {
	if d.sessions == nil {
		return
	}
	for _, sess := range d.sessions.Sessions() {
		if deletedID != "" && sess.ProfileID() == deletedID {
			d.useProfileForSession(sess, profile.DefaultProfileID)
			continue
		}
		p := d.resolveSessionProfile(sess.ProfileID())
		sess.SetProfileID(p.ID)
		d.syncProfileToSession(sess, p)
	}
}

// applyProfileToSession syncs the session's own selected profile
// (falling back to the global active profile), preserving per-slot
// selection across reconnects.
func (d *Daemon) applyProfileToSession(sess *session.Session) {
	p := d.resolveSessionProfile(sess.ProfileID())
	sess.SetProfileID(p.ID)
	d.syncProfileToSession(sess, p)
}

func (d *Daemon) mdnsWatchLoop() {
	ticker := time.NewTicker(mdnsWatchInterval)
	defer ticker.Stop()
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			d.refreshMDNS()
		}
	}
}

// refreshMDNS reconciles the active zeroconf advertisement with current LAN/USB interfaces so
// hot-plugged USB tethering or Wi-Fi switches are advertised without restarting thumbwaved.
func (d *Daemon) refreshMDNS() {
	ifaces, err := d.listIfaces()
	if err != nil {
		d.logger.Warn("mDNS interface lookup failed", "err", err)
		return
	}
	filtered := control.FilterLANInterfaces(ifaces)
	key := ifaceFingerprint(filtered, d.addrsOf)

	d.mdnsMu.Lock()
	defer d.mdnsMu.Unlock()
	if d.ctx.Err() != nil || key == d.mdnsKey {
		return
	}
	if d.mdnsSrv != nil {
		d.mdnsSrv.Shutdown()
		d.mdnsSrv = nil
		d.mdnsKey = ""
	}
	if len(filtered) == 0 {
		d.logger.Info("mDNS advertisement stopped (no LAN interfaces)")
		return
	}
	txt := control.MDNSTXTRecords(d.cfg.HostName, d.hostKey.Public)
	srv, err := d.registerMDNS(d.cfg.HostName, mdnsService, mdnsDomain, d.TCPPort(), txt, filtered)
	if err != nil {
		d.logger.Warn("mDNS registration failed", "err", err)
		return
	}
	d.mdnsSrv = srv
	d.mdnsKey = key
	names := make([]string, len(filtered))
	for i, f := range filtered {
		names[i] = f.Name
	}
	d.logger.Info("mDNS advertising", "ifaces", strings.Join(names, ","), "port", d.TCPPort())
}

func ifaceFingerprint(ifaces []net.Interface, addrsOf func(net.Interface) ([]net.Addr, error)) string {
	if len(ifaces) == 0 {
		return ""
	}
	parts := make([]string, 0, len(ifaces))
	for _, iface := range ifaces {
		var ips []string
		if addrs, err := addrsOf(iface); err == nil {
			ips = make([]string, 0, len(addrs))
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP != nil && !ipNet.IP.IsLoopback() {
					ips = append(ips, ipNet.IP.String())
				}
			}
			sort.Strings(ips)
		}
		parts = append(parts, fmt.Sprintf("%d:%s=%s", iface.Index, iface.Name, strings.Join(ips, ",")))
	}
	sort.Strings(parts)
	return strings.Join(parts, ";")
}

func (d *Daemon) acceptLoop() {
	for {
		conn, err := d.tcpLn.Accept()
		if err != nil {
			return
		}
		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetKeepAlive(true)
			_ = tc.SetKeepAlivePeriod(15 * time.Second)
		}
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			d.handleTCPConn(conn)
		}()
	}
}

func (d *Daemon) handleTCPConn(conn net.Conn) {
	// Ensure Shutdown() cancels any pre-session handshake/ClientHello wait immediately.
	stopCancel := context.AfterFunc(d.ctx, func() { _ = conn.Close() })
	defer func() {
		if stopCancel != nil {
			stopCancel()
		}
	}()

	remote := conn.RemoteAddr().String()
	connLog := d.logger.With("remote", remote)
	nc, err := transport.AcceptNoise(conn, d.hostKey, transport.UnpairedIdleTimeout, nil)
	if err != nil {
		connLog.Warn("noise handshake failed", "err", err)
		return
	}

	peerKey := nc.PeerStatic()
	alreadyTrusted := d.store.IsTrusted(peerKey)
	if !alreadyTrusted {
		dev, err := d.pairMgr.HandleUnpaired(nc, remote)
		if err != nil {
			connLog.Warn("pairing rejected", "err", err)
			return
		}
		connLog.Info("client paired", "device_id", dev.ID)
	} else {
		nc.SetPaired(true)
	}

	// Enforce a bounded wait for ClientHello (or re-pair PairRequest if already-trusted client forgot host locally).
	_ = conn.SetReadDeadline(time.Now().Add(transport.UnpairedIdleTimeout))
	_, msg, err := nc.ReadControl()
	if err != nil {
		connLog.Warn("control read failed before session", "err", err)
		_ = nc.Close()
		return
	}
	if alreadyTrusted {
		if req, isPairReq := msg.(transport.PairRequest); isPairReq {
			dev, err := d.pairMgr.HandlePairRequest(nc, req, remote)
			if err != nil {
				connLog.Warn("re-pairing rejected", "err", err)
				return
			}
			connLog.Info("client re-paired", "device_id", dev.ID)
			_ = conn.SetReadDeadline(time.Now().Add(transport.UnpairedIdleTimeout))
			_, msg, err = nc.ReadControl()
			if err != nil {
				connLog.Warn("control read failed after re-pair", "err", err)
				_ = nc.Close()
				return
			}
		}
	}
	_ = conn.SetReadDeadline(time.Time{})
	hello, ok := msg.(transport.ClientHello)
	if !ok {
		connLog.Warn("unexpected control message before ClientHello")
		_ = nc.Close()
		return
	}
	if hello.ProtocolVersion != transport.ProtocolVersion {
		connLog.Warn("unsupported protocol version", "version", hello.ProtocolVersion)
		_ = nc.WriteControl(transport.ControlError{
			Code:    transport.ErrCodeUnsupportedVersion,
			Name:    "unsupported_version",
			Message: "incompatible protocol version",
		})
		_ = nc.Close()
		return
	}
	trusted, _ := d.store.UpdateName(peerKey, hello.DeviceName)
	if !trusted {
		connLog.Warn("client not paired")
		_ = conn.SetWriteDeadline(time.Now().Add(500 * time.Millisecond))
		_ = nc.WriteControl(transport.ControlError{
			Code:    transport.ErrCodeNotPaired,
			Name:    "not_paired",
			Message: "client is not paired",
		})
		_ = nc.Close()
		return
	}

	supportedModes := d.modeRegistry().SupportedModes(d.dsuSrv != nil)
	if err := nc.WriteControl(transport.ServerHello{
		ProtocolVersion: transport.ProtocolVersion,
		HostName:        d.cfg.HostName,
		SupportedModes:  supportedModes,
		UDPPort:         uint16(d.UDPPort()),
	}); err != nil {
		connLog.Warn("write ServerHello failed", "err", err)
		_ = nc.Close()
		return
	}

	caps := model.ClientCaps{
		HasVibrator:         hello.Caps.HasVibrator,
		HasAmplitudeControl: hello.Caps.HasAmplitudeControl,
		Primitives:          hello.Caps.Primitives,
		Sensors:             hello.Caps.Sensors,
		MaxSensorHz:         hello.Caps.MaxSensorHz,
		AndroidSDK:          hello.Caps.AndroidSDK,
	}
	stopCancel()
	stopCancel = nil
	activeProfile := d.profiles.Active()
	sess, err := d.sessions.Attach(nc, peerKey, caps, activeProfile.Mode)
	if err != nil {
		connLog.Warn("session attach failed", "device", hello.DeviceName, "err", err)
		_ = nc.Close()
		return
	}
	// Close any TOCTOU window if the client was revoked concurrently with Attach.
	if !d.store.IsTrusted(peerKey) {
		connLog.Info("closing session for concurrently revoked client", "device", hello.DeviceName)
		_ = sess.Close()
		return
	}
	if sess.ProfileID() == "" {
		sess.SetProfileID(activeProfile.ID)
	}
	d.applyProfileToSession(sess)
	sessLog := connLog.With(
		"slot", sess.Slot(),
		"session_id", sess.ID(),
		"device", hello.DeviceName,
	)
	sessLog.Info("session attached")
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		<-sess.Done()
		sessLog.Info("session ended")
	}()
}

type persistedHostKey struct {
	Private string `json:"private"`
	Public  string `json:"public"`
}

func loadOrCreateHostKey(path string) (noise.DHKey, error) {
	if raw, err := os.ReadFile(path); err == nil {
		var hk persistedHostKey
		if err := json.Unmarshal(raw, &hk); err != nil {
			return noise.DHKey{}, fmt.Errorf("parse host key: %w", err)
		}
		priv, err1 := base64.RawURLEncoding.DecodeString(hk.Private)
		pub, err2 := base64.RawURLEncoding.DecodeString(hk.Public)
		if err1 != nil || err2 != nil || len(priv) != 32 || len(pub) != 32 {
			return noise.DHKey{}, errors.New("corrupt host key file")
		}
		return noise.DHKey{Private: priv, Public: pub}, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return noise.DHKey{}, fmt.Errorf("read host key: %w", err)
	}

	kp, err := transport.GenerateStaticKeypair(nil)
	if err != nil {
		return noise.DHKey{}, fmt.Errorf("generate host key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return noise.DHKey{}, fmt.Errorf("create state dir: %w", err)
	}
	data, err := json.Marshal(persistedHostKey{
		Private: base64.RawURLEncoding.EncodeToString(kp.Private),
		Public:  base64.RawURLEncoding.EncodeToString(kp.Public),
	})
	if err != nil {
		return noise.DHKey{}, fmt.Errorf("marshal host key: %w", err)
	}
	if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
		return noise.DHKey{}, fmt.Errorf("write host key: %w", err)
	}
	return kp, nil
}
