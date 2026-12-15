package session

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flynn/noise"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
	"github.com/bal16/thumbwave/host/internal/transport"
)

type testClient struct {
	nc        *transport.NoiseConn
	udpConn   *net.UDPConn
	srvUDP    *net.UDPAddr
	cipher    *transport.UDPCipher
	slot      transport.SlotAssigned
	clientKey noise.DHKey
}

func dialTestNoisePair(t *testing.T, hostKey, clientKey noise.DHKey) (hostNC, clientNC *transport.NoiseConn) {
	t.Helper()
	c1, c2 := net.Pipe()
	t.Cleanup(func() {
		_ = c1.Close()
		_ = c2.Close()
	})

	var (
		wg      sync.WaitGroup
		hostErr error
		cliErr  error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		hostNC, hostErr = transport.AcceptNoise(c1, hostKey, 2*time.Second, nil)
		if hostErr == nil {
			hostNC.SetPaired(true)
		}
	}()
	go func() {
		defer wg.Done()
		clientNC, cliErr = transport.DialNoise(c2, clientKey, hostKey.Public, nil)
	}()
	wg.Wait()

	if hostErr != nil {
		t.Fatalf("AcceptNoise: %v", hostErr)
	}
	if cliErr != nil {
		t.Fatalf("DialNoise: %v", cliErr)
	}
	return hostNC, clientNC
}

func newTestUDPServer(t *testing.T) (*UDPDemuxer, *net.UDPAddr) {
	t.Helper()
	srvConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen server udp: %v", err)
	}
	d := NewUDPDemuxer(srvConn)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = d.Run(ctx)
		close(done)
	}()
	t.Cleanup(func() {
		cancel()
		_ = srvConn.Close()
		<-done
	})
	return d, srvConn.LocalAddr().(*net.UDPAddr)
}

func attachTestClient(t *testing.T, mgr *Manager, srvUDP *net.UDPAddr, hostKey, clientKey noise.DHKey) (*Session, *testClient) {
	t.Helper()
	return attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKey, "")
}

func attachTestClientWithMode(t *testing.T, mgr *Manager, srvUDP *net.UDPAddr, hostKey, clientKey noise.DHKey, mode string) (*Session, *testClient) {
	t.Helper()
	hostNC, cliNC := dialTestNoisePair(t, hostKey, clientKey)

	// Read SlotAssigned concurrently with Attach because net.Pipe is unbuffered.
	type slotRes struct {
		msg transport.SlotAssigned
		err error
	}
	slotCh := make(chan slotRes, 1)
	go func() {
		mt, msg, err := cliNC.ReadControl()
		if err != nil {
			slotCh <- slotRes{err: err}
			return
		}
		if mt != transport.CtrlSlotAssigned {
			t.Errorf("expected CtrlSlotAssigned, got 0x%02x", mt)
			return
		}
		slotCh <- slotRes{msg: msg.(transport.SlotAssigned)}
	}()

	sess, err := mgr.Attach(hostNC, clientKey.Public, model.ClientCaps{HasVibrator: true}, mode)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}

	res := <-slotCh
	if res.err != nil {
		t.Fatalf("client ReadControl(SlotAssigned): %v", res.err)
	}

	secret, err := base64.RawURLEncoding.DecodeString(res.msg.UDPMasterSecret)
	if err != nil {
		t.Fatalf("decode udp_master_secret: %v", err)
	}
	kC2H, kH2C, err := transport.DeriveUDPKeys(secret, cliNC.HandshakeHash())
	if err != nil {
		t.Fatalf("DeriveUDPKeys: %v", err)
	}
	// Client sends with kC2H and receives with kH2C.
	cliCipher, err := transport.NewUDPCipher(res.msg.SessionID, kC2H, kH2C)
	if err != nil {
		t.Fatalf("client NewUDPCipher: %v", err)
	}

	cliUDP, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen client udp: %v", err)
	}
	t.Cleanup(func() { _ = cliUDP.Close() })

	return sess, &testClient{
		nc:        cliNC,
		udpConn:   cliUDP,
		srvUDP:    srvUDP,
		cipher:    cliCipher,
		slot:      res.msg,
		clientKey: clientKey,
	}
}

func (c *testClient) sendPing(t *testing.T, token uint32, tsUs uint64) {
	t.Helper()
	pt := transport.EncodePing(transport.PingPacket{Token: token, TimestampUs: tsUs})
	pkt, err := c.cipher.Seal(transport.MsgPing, pt[:])
	if err != nil {
		t.Fatalf("seal ping: %v", err)
	}
	if _, err := c.udpConn.WriteToUDP(pkt, c.srvUDP); err != nil {
		t.Fatalf("send ping: %v", err)
	}
}

func (c *testClient) readUDP(t *testing.T, timeout time.Duration) (transport.DatagramHeader, []byte) {
	t.Helper()
	_ = c.udpConn.SetReadDeadline(time.Now().Add(timeout))
	buf := make([]byte, transport.MaxDatagramSize)
	n, from, err := c.udpConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("client read udp: %v", err)
	}
	hdr, pt, err := c.cipher.Open(buf[:n], from)
	if err != nil {
		t.Fatalf("client open udp: %v", err)
	}
	return hdr, pt
}

func waitUntil(t *testing.T, cond func() bool, desc string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for: %s", desc)
}

func TestSessionPingPongAndAuthOnlyRoaming(t *testing.T) {
	hostKey, err := transport.GenerateStaticKeypair(nil)
	if err != nil {
		t.Fatalf("host key: %v", err)
	}
	clientKey, err := transport.GenerateStaticKeypair(nil)
	if err != nil {
		t.Fatalf("client key: %v", err)
	}

	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory:  func(string) backend.Backend { return backend.NewFake("generic", 16) },
		Demuxer:         demuxer,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)

	// 1. Valid PING binds client's return address and elicits PONG.
	cli.sendPing(t, 0xCAFEBABE, 123456)
	hdr, pt := cli.readUDP(t, 2*time.Second)
	if hdr.Type != transport.MsgPong {
		t.Fatalf("got msg type 0x%02x, want MsgPong", hdr.Type)
	}
	pong, err := transport.DecodePong(pt)
	if err != nil {
		t.Fatalf("DecodePong: %v", err)
	}
	if pong.Token != 0xCAFEBABE || pong.TimestampUs != 123456 {
		t.Fatalf("pong = %+v, want token 0xCAFEBABE ts 123456", pong)
	}
	origAddr := sess.RemoteAddr().String()
	if origAddr != cli.udpConn.LocalAddr().String() {
		t.Fatalf("RemoteAddr = %s, want %s", origAddr, cli.udpConn.LocalAddr().String())
	}

	// 2. Forged/corrupted packet from a DIFFERENT UDP socket must NOT update RemoteAddr.
	attackerConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("attacker udp: %v", err)
	}
	defer attackerConn.Close()

	forged := makeRawUDPPacket(sess.ID(), make([]byte, transport.PingSize+transport.AEADTagSize))
	if _, err := attackerConn.WriteToUDP(forged, srvUDP); err != nil {
		t.Fatalf("attacker write: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	if got := sess.RemoteAddr().String(); got != origAddr {
		t.Fatalf("unauthenticated packet mutated RemoteAddr to %s, want %s", got, origAddr)
	}

	// 3. Authenticated packet from a NEW client socket (roaming) DOES update RemoteAddr.
	roamConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("roam udp: %v", err)
	}
	defer roamConn.Close()

	ptPing := transport.EncodePing(transport.PingPacket{Token: 77, TimestampUs: 999})
	roamPkt, err := cli.cipher.Seal(transport.MsgPing, ptPing[:])
	if err != nil {
		t.Fatalf("seal roam ping: %v", err)
	}
	if _, err := roamConn.WriteToUDP(roamPkt, srvUDP); err != nil {
		t.Fatalf("send roam ping: %v", err)
	}

	_ = roamConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, transport.MaxDatagramSize)
	n, from, err := roamConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("roam read pong: %v", err)
	}
	hdr, _, err = cli.cipher.Open(buf[:n], from)
	if err != nil || hdr.Type != transport.MsgPong {
		t.Fatalf("roam open pong: hdr=%+v err=%v", hdr, err)
	}
	if got := sess.RemoteAddr().String(); got != roamConn.LocalAddr().String() {
		t.Fatalf("roamed RemoteAddr = %s, want %s", got, roamConn.LocalAddr().String())
	}
}

// blockingBackend blocks ApplyInput until released, to test non-blocking stale InputState drops.
type blockingBackend struct {
	*backend.Fake
	blockOnce sync.Once
	started   chan struct{}
	release   chan struct{}
}

func (b *blockingBackend) ApplyInput(s model.InputState) error {
	b.blockOnce.Do(func() {
		close(b.started)
		<-b.release
	})
	return b.Fake.ApplyInput(s)
}

func TestSessionNonBlockingStaleInputDropAndSeqOrdering(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)

	bb := &blockingBackend{
		Fake:    backend.NewFake("generic", 16),
		started: make(chan struct{}),
		release: make(chan struct{}),
	}

	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory:  func(string) backend.Backend { return bb },
		Demuxer:         demuxer,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	_, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)

	sendInput := func(seq uint16, buttons uint32) {
		pt := transport.EncodeInputState(transport.InputStatePacket{Seq: seq, Buttons: buttons})
		pkt, err := cli.cipher.Seal(transport.MsgInputState, pt[:])
		if err != nil {
			t.Fatalf("seal input: %v", err)
		}
		if _, err := cli.udpConn.WriteToUDP(pkt, srvUDP); err != nil {
			t.Fatalf("send input: %v", err)
		}
	}

	// Send seq=1 to block inputApplier inside ApplyInput.
	sendInput(1, 0x01)
	select {
	case <-bb.started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for first ApplyInput")
	}

	// While blocked, send seq=2, seq=3, seq=4, then an out-of-order seq=2.
	// Buffer size 1 should drop stale 2 & 3, retain 4, and ignore out-of-order 2.
	sendInput(2, 0x02)
	sendInput(3, 0x03)
	sendInput(4, 0x04)
	sendInput(2, 0x99)
	time.Sleep(40 * time.Millisecond)

	close(bb.release)

	waitUntil(t, func() bool {
		inputs := bb.Inputs()
		return len(inputs) >= 2 && inputs[len(inputs)-1].Seq == 4
	}, "latest InputState seq=4 applied")

	inputs := bb.Inputs()
	if len(inputs) != 2 {
		t.Fatalf("applied %d inputs (%+v), want 2 (seq=1 and seq=4)", len(inputs), inputs)
	}
	if inputs[0].Seq != 1 || inputs[1].Seq != 4 || inputs[1].Buttons != 0x04 {
		t.Fatalf("unexpected inputs: %+v", inputs)
	}
}

func TestSessionFeedbackToUDPRumbleAndMotion(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)

	fakeBe := backend.NewFake("generic", 16)
	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory:  func(string) backend.Backend { return fakeBe },
		Demuxer:         demuxer,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	_, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)

	// Bind return address via PING.
	cli.sendPing(t, 1, 100)
	hdr, _ := cli.readUDP(t, 2*time.Second)
	if hdr.Type != transport.MsgPong {
		t.Fatalf("expected PONG, got 0x%02x", hdr.Type)
	}

	// Emit rumble feedback from backend -> client receives encrypted UDP RUMBLE.
	ok := fakeBe.EmitFeedback(model.Feedback{
		Rumble: &model.RumbleEffect{
			ID:       7,
			Op:       model.RumblePlay,
			Strong:   50000,
			Weak:     25000,
			Duration: 300 * time.Millisecond,
			Delay:    10 * time.Millisecond,
		},
	})
	if !ok {
		t.Fatal("EmitFeedback returned false")
	}

	hdr, pt := cli.readUDP(t, 2*time.Second)
	if hdr.Type != transport.MsgRumble {
		t.Fatalf("got msg type 0x%02x, want MsgRumble", hdr.Type)
	}
	rp, err := transport.DecodeRumble(pt)
	if err != nil {
		t.Fatalf("DecodeRumble: %v", err)
	}
	if rp.EffectID != 7 || rp.Op != transport.RumbleOpPlay || rp.Strong != 50000 || rp.Weak != 25000 || rp.DurationMs != 300 || rp.DelayMs != 10 {
		t.Fatalf("unexpected rumble packet: %+v", rp)
	}

	// Send MOTION packet -> backend receives ApplyMotion.
	mpBytes, err := transport.EncodeMotion(transport.MotionPacket{
		TimestampUs: 42000,
		Accel:       [3]float32{0, 9.8, 0},
		Gyro:        [3]float32{0.1, -0.2, 0.3},
		Rotation:    1,
	})
	if err != nil {
		t.Fatalf("EncodeMotion: %v", err)
	}
	pkt, err := cli.cipher.Seal(transport.MsgMotion, mpBytes[:])
	if err != nil {
		t.Fatalf("seal motion: %v", err)
	}
	if _, err := cli.udpConn.WriteToUDP(pkt, srvUDP); err != nil {
		t.Fatalf("send motion: %v", err)
	}

	waitUntil(t, func() bool {
		return len(fakeBe.Motions()) == 1
	}, "backend received motion")
	if got := fakeBe.Motions()[0]; got.TimestampUs != 42000 || got.Rotation != 1 {
		t.Fatalf("unexpected motion: %+v", got)
	}
}

func TestSessionSupersedingPreservesSlotAndBackend(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)

	var (
		mu       sync.Mutex
		backends []*backend.Fake
	)
	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory: func(string) backend.Backend {
			mu.Lock()
			defer mu.Unlock()
			fb := backend.NewFake("generic", 16)
			backends = append(backends, fb)
			return fb
		},
		Demuxer:         demuxer,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess1, cli1 := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)
	if sess1.Slot() != 0 || mgr.ActiveSessions() != 1 {
		t.Fatalf("sess1 slot=%d active=%d", sess1.Slot(), mgr.ActiveSessions())
	}

	// Send input on session 1.
	pt1 := transport.EncodeInputState(transport.InputStatePacket{Seq: 1, Buttons: 0x05})
	pkt1, _ := cli1.cipher.Seal(transport.MsgInputState, pt1[:])
	_, _ = cli1.udpConn.WriteToUDP(pkt1, srvUDP)
	waitUntil(t, func() bool { return len(backends[0].Inputs()) == 1 }, "sess1 input applied")

	// Same client reconnects -> supersedes session 1 without closing or resetting backend.
	sess2, cli2 := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)

	if sess2.Slot() != sess1.Slot() {
		t.Fatalf("superseded slot = %d, want %d", sess2.Slot(), sess1.Slot())
	}
	if sess2.ID() == sess1.ID() {
		t.Fatal("superseded session must have a fresh session_id")
	}
	if cli2.slot.UDPMasterSecret == cli1.slot.UDPMasterSecret {
		t.Fatal("superseded session must have a fresh udp_master_secret")
	}
	if mgr.ActiveSessions() != 1 || mgr.SessionBySlot(0) != sess2 {
		t.Fatalf("manager state after supersede: active=%d slot0=%v", mgr.ActiveSessions(), mgr.SessionBySlot(0))
	}

	mu.Lock()
	numBackends := len(backends)
	be := backends[0]
	mu.Unlock()
	if numBackends != 1 {
		t.Fatalf("created %d backends, want 1 (reused)", numBackends)
	}
	if be.Closed() {
		t.Fatal("backend must NOT be closed on session supersede")
	}
	// Backend remains open and resets virtual input to neutral on supersede (ARCHITECTURE.md §8).
	if inputs := be.Inputs(); len(inputs) != 2 || inputs[0].Buttons != 0x05 || !inputs[1].IsNeutral() {
		t.Fatalf("backend inputs after supersede = %+v, want [buttons=0x05, neutral]", inputs)
	}

	// Old session should be done.
	select {
	case <-sess1.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("old session did not terminate on supersede")
	}

	// New session works on the same backend (and feedback routes to cli2).
	cli2.sendPing(t, 99, 1000)
	hdr, _ := cli2.readUDP(t, 2*time.Second)
	if hdr.Type != transport.MsgPong {
		t.Fatalf("cli2 expected PONG, got 0x%02x", hdr.Type)
	}

	be.EmitFeedback(model.Feedback{
		Rumble: &model.RumbleEffect{ID: 1, Op: model.RumblePlay, Strong: 12345, Duration: 100 * time.Millisecond},
	})
	hdr, pt := cli2.readUDP(t, 2*time.Second)
	if hdr.Type != transport.MsgRumble {
		t.Fatalf("cli2 expected RUMBLE, got 0x%02x", hdr.Type)
	}
	rp, _ := transport.DecodeRumble(pt)
	if rp.Strong != 12345 {
		t.Fatalf("cli2 rumble strong = %d, want 12345", rp.Strong)
	}
}

func TestSessionDisconnectResetsBackendAndFreesSlot(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)

	fakeBe := backend.NewFake("generic", 16)
	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory:  func(string) backend.Backend { return fakeBe },
		Demuxer:         demuxer,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)

	// Bind UDP and send non-neutral input.
	cli.sendPing(t, 1, 10)
	_, _ = cli.readUDP(t, 2*time.Second)

	pt := transport.EncodeInputState(transport.InputStatePacket{Seq: 5, Buttons: 0x0F, LX: 12000})
	pkt, _ := cli.cipher.Seal(transport.MsgInputState, pt[:])
	_, _ = cli.udpConn.WriteToUDP(pkt, srvUDP)
	waitUntil(t, func() bool { return len(fakeBe.Inputs()) == 1 }, "non-neutral input applied")

	// Start reading TCP StopAll on client side before sending Disconnect.
	stopAllTCP := make(chan bool, 1)
	go func() {
		for {
			mt, _, err := cli.nc.ReadControl()
			if err != nil {
				stopAllTCP <- false
				return
			}
			if mt == transport.CtrlStopAll {
				stopAllTCP <- true
				return
			}
		}
	}()

	if err := cli.nc.WriteControl(transport.Disconnect{Code: "user", Message: "bye"}); err != nil {
		t.Fatalf("WriteControl(Disconnect): %v", err)
	}

	select {
	case <-sess.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("session did not close after Disconnect")
	}

	// Verify UDP StopAll was sent.
	hdr, rpt := cli.readUDP(t, 2*time.Second)
	if hdr.Type != transport.MsgRumble {
		t.Fatalf("expected UDP MsgRumble StopAll, got 0x%02x", hdr.Type)
	}
	rp, err := transport.DecodeRumble(rpt)
	if err != nil || rp.Op != transport.RumbleOpStopAll {
		t.Fatalf("expected RumbleOpStopAll, got %+v err=%v", rp, err)
	}

	// Verify TCP StopAll was received.
	if got := <-stopAllTCP; !got {
		t.Fatal("did not receive TCP StopAll on disconnect")
	}

	// Verify backend reset to neutral, closed, and slot freed.
	inputs := fakeBe.Inputs()
	if len(inputs) < 2 || !inputs[len(inputs)-1].IsNeutral() {
		t.Fatalf("last backend input should be neutral, got %+v", inputs)
	}
	if !fakeBe.Closed() {
		t.Fatal("backend should be closed on disconnect")
	}
	if mgr.ActiveSessions() != 0 || mgr.SessionBySlot(0) != nil {
		t.Fatalf("slot not freed: active=%d slot0=%v", mgr.ActiveSessions(), mgr.SessionBySlot(0))
	}
}

func TestSessionWatchdogTimeoutResetsAndFreesSlot(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)

	fakeBe := backend.NewFake("generic", 16)
	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory:  func(string) backend.Backend { return fakeBe },
		Demuxer:         demuxer,
		WatchdogTimeout: 120 * time.Millisecond,
		PingInterval:    40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)

	// Bind UDP and apply non-neutral input, then go silent.
	cli.sendPing(t, 1, 10)
	_, _ = cli.readUDP(t, 2*time.Second)

	pt := transport.EncodeInputState(transport.InputStatePacket{Seq: 1, Buttons: 0x01})
	pkt, _ := cli.cipher.Seal(transport.MsgInputState, pt[:])
	_, _ = cli.udpConn.WriteToUDP(pkt, srvUDP)
	waitUntil(t, func() bool { return len(fakeBe.Inputs()) == 1 }, "input applied")

	// Drain client TCP reads so host's best-effort StopAll write over net.Pipe does not block.
	tcpStopAll := make(chan bool, 1)
	go func() {
		for {
			mt, _, err := cli.nc.ReadControl()
			if err != nil {
				tcpStopAll <- false
				return
			}
			if mt == transport.CtrlStopAll {
				tcpStopAll <- true
				return
			}
		}
	}()

	select {
	case <-sess.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("watchdog did not close idle session")
	}

	// Drain any host PINGs until we see UDP RUMBLE StopAll.
	sawStopAll := false
	for i := 0; i < 10; i++ {
		hdr, rpt := cli.readUDP(t, 500*time.Millisecond)
		if hdr.Type == transport.MsgRumble {
			rp, err := transport.DecodeRumble(rpt)
			if err == nil && rp.Op == transport.RumbleOpStopAll {
				sawStopAll = true
				break
			}
		}
	}
	if !sawStopAll {
		t.Fatal("did not receive UDP RUMBLE StopAll on watchdog timeout")
	}
	if got := <-tcpStopAll; !got {
		t.Fatal("did not receive TCP StopAll on watchdog timeout")
	}

	inputs := fakeBe.Inputs()
	if len(inputs) < 2 || !inputs[len(inputs)-1].IsNeutral() {
		t.Fatalf("last backend input should be neutral, got %+v", inputs)
	}
	if !fakeBe.Closed() {
		t.Fatal("backend should be closed after watchdog timeout")
	}
	if mgr.ActiveSessions() != 0 || mgr.SessionBySlot(0) != nil {
		t.Fatalf("slot not freed after watchdog: active=%d", mgr.ActiveSessions())
	}
}

func TestManagerDefaultConfigAndMaxSlots(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	demuxer, srvUDP := newTestUDPServer(t)

	mgr, err := NewManager(Config{
		BackendFactory: func(string) backend.Backend { return backend.NewFake("generic", 16) },
		MaxSlots:       2,
		Demuxer:        demuxer,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	if mgr.watchdogTimeout != 2*time.Second || mgr.pingInterval != 200*time.Millisecond {
		t.Fatalf("unexpected default timings: watchdog=%v ping=%v", mgr.watchdogTimeout, mgr.pingInterval)
	}

	k1, _ := transport.GenerateStaticKeypair(nil)
	k2, _ := transport.GenerateStaticKeypair(nil)
	k3, _ := transport.GenerateStaticKeypair(nil)

	s1, _ := attachTestClient(t, mgr, srvUDP, hostKey, k1)
	s2, _ := attachTestClient(t, mgr, srvUDP, hostKey, k2)
	if s1.Slot() != 0 || s2.Slot() != 1 || mgr.ActiveSessions() != 2 {
		t.Fatalf("slots=%d,%d active=%d", s1.Slot(), s2.Slot(), mgr.ActiveSessions())
	}

	// 3rd distinct client should fail with ErrSlotUnavailable.
	hostNC, cliNC := dialTestNoisePair(t, hostKey, k3)
	errCh := make(chan uint16, 1)
	go func() {
		mt, msg, err := cliNC.ReadControl()
		if err == nil && mt == transport.CtrlError {
			errCh <- msg.(transport.ControlError).Code
			return
		}
		errCh <- 0
	}()

	if _, err := mgr.Attach(hostNC, k3.Public, model.ClientCaps{}, ""); err == nil {
		t.Fatal("expected error when all slots full")
	}
	if code := <-errCh; code != transport.ErrCodeSlotUnavailable {
		t.Fatalf("client got error code %d, want %d", code, transport.ErrCodeSlotUnavailable)
	}
}

type fakeMotionSink struct {
	mu        sync.Mutex
	connected map[int]bool
	inputs    []model.InputState
	motions   []model.Motion
}

func newFakeMotionSink() *fakeMotionSink {
	return &fakeMotionSink{connected: make(map[int]bool)}
}

func (f *fakeMotionSink) SetSlotConnected(slot int, connected bool) {
	f.mu.Lock()
	f.connected[slot] = connected
	f.mu.Unlock()
}

func (f *fakeMotionSink) ApplyInput(_ int, s model.InputState) error {
	f.mu.Lock()
	f.inputs = append(f.inputs, s)
	f.mu.Unlock()
	return nil
}

func (f *fakeMotionSink) ApplyMotion(_ int, m model.Motion) error {
	f.mu.Lock()
	f.motions = append(f.motions, m)
	f.mu.Unlock()
	return nil
}

func (f *fakeMotionSink) isConnected(slot int) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.connected[slot]
}

func (f *fakeMotionSink) counts() (inputs int, motions int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.inputs), len(f.motions)
}

func TestSessionMotionSinkModeGating(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)

	fakeBe := backend.NewFake("generic", 16)
	sink := newFakeMotionSink()
	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory: func(string) backend.Backend { return fakeBe },
		Demuxer:        demuxer,
		MotionSink:     sink,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)
	if sess.Mode() != "generic" {
		t.Fatalf("default mode = %q, want generic", sess.Mode())
	}
	if sink.isConnected(sess.Slot()) {
		t.Fatal("sink should not be connected in generic mode")
	}

	// Send motion + input in generic mode -> sink must NOT receive them.
	mot1, err := transport.EncodeMotion(transport.MotionPacket{TimestampUs: 100, Accel: [3]float32{0, 0, 9.8}})
	if err != nil {
		t.Fatalf("EncodeMotion: %v", err)
	}
	mpkt1, _ := cli.cipher.Seal(transport.MsgMotion, mot1[:])
	_, _ = cli.udpConn.WriteToUDP(mpkt1, srvUDP)

	in1 := transport.EncodeInputState(transport.InputStatePacket{Seq: 1, Buttons: 0x01})
	pkt1, _ := cli.cipher.Seal(transport.MsgInputState, in1[:])
	_, _ = cli.udpConn.WriteToUDP(pkt1, srvUDP)

	waitUntil(t, func() bool { return len(fakeBe.Inputs()) == 1 }, "backend received input")
	if inCnt, motCnt := sink.counts(); inCnt != 0 || motCnt != 0 {
		t.Fatalf("sink received data in generic mode: inputs=%d motions=%d", inCnt, motCnt)
	}

	// Switch to generic_dsu -> sink connected=true and receives input + motion.
	sess.SetMode("generic_dsu")
	if sess.Mode() != "generic_dsu" || !sink.isConnected(sess.Slot()) {
		t.Fatalf("mode=%q connected=%v, want generic_dsu and true", sess.Mode(), sink.isConnected(sess.Slot()))
	}

	in2 := transport.EncodeInputState(transport.InputStatePacket{Seq: 2, Buttons: 0x02})
	pkt2, _ := cli.cipher.Seal(transport.MsgInputState, in2[:])
	_, _ = cli.udpConn.WriteToUDP(pkt2, srvUDP)

	mot2, err := transport.EncodeMotion(transport.MotionPacket{TimestampUs: 200, Accel: [3]float32{1, 0, 9.8}})
	if err != nil {
		t.Fatalf("EncodeMotion: %v", err)
	}
	mpkt2, _ := cli.cipher.Seal(transport.MsgMotion, mot2[:])
	_, _ = cli.udpConn.WriteToUDP(mpkt2, srvUDP)

	waitUntil(t, func() bool {
		inCnt, motCnt := sink.counts()
		return inCnt >= 1 && motCnt >= 1
	}, "sink received input and motion in generic_dsu mode")

	// Switch back to generic -> sink connected=false.
	sess.SetMode("generic")
	if sink.isConnected(sess.Slot()) {
		t.Fatal("sink should be disconnected after switching away from generic_dsu")
	}

	// Switch to generic_dsu again and close session -> sink connected=false.
	sess.SetMode("generic_dsu")
	if !sink.isConnected(sess.Slot()) {
		t.Fatal("sink should be connected")
	}
	_ = sess.Close()
	if sink.isConnected(sess.Slot()) {
		t.Fatal("sink should be disconnected on session close")
	}
}

func TestSetModeRejectsDSUWhenMotionSinkNil(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	fakeBe := backend.NewFake("generic", 16)
	demuxer, srvUDP := newTestUDPServer(t)
	mgr, err := NewManager(Config{
		BackendFactory: func(string) backend.Backend { return fakeBe },
		Demuxer:        demuxer,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)
	if err := cli.nc.WriteControl(transport.SetMode{Mode: "generic_dsu"}); err != nil {
		t.Fatalf("WriteControl SetMode: %v", err)
	}
	_, reply, err := cli.nc.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl: %v", err)
	}
	mc, ok := reply.(transport.ModeChanged)
	if !ok {
		t.Fatalf("expected ModeChanged, got %T", reply)
	}
	if mc.ActiveMode != "generic" || sess.Mode() != "generic" {
		t.Fatalf("mode changed unexpectedly: reply=%q sess=%q, want generic", mc.ActiveMode, sess.Mode())
	}
}

func TestSessionApplyProfileAndClientProfileSelect(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	fakeBe := backend.NewFake("generic", 16)
	sink := newFakeMotionSink()
	demuxer, srvUDP := newTestUDPServer(t)

	selectedCh := make(chan string, 1)
	mgr, err := NewManager(Config{
		BackendFactory: func(string) backend.Backend { return fakeBe },
		Demuxer:        demuxer,
		MotionSink:     sink,
		OnProfileSelect: func(_ *Session, selectID string) {
			selectedCh <- selectID
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)
	syncRaw := json.RawMessage(`{"active":{"id":"eden-motion"},"profiles":[{"id":"eden-motion"}]}`)
	go mgr.BroadcastProfile("generic_dsu", true, 120, syncRaw)

	_, msg0, err := cli.nc.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl 0: %v", err)
	}
	if modeMsg, ok := msg0.(transport.ModeChanged); !ok || modeMsg.ActiveMode != "generic_dsu" || modeMsg.Switching {
		t.Fatalf("msg0 = %#v, want ModeChanged{ActiveMode:generic_dsu, Switching:false}", msg0)
	}

	_, msg1, err := cli.nc.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl 1: %v", err)
	}
	mc, ok := msg1.(transport.SetMotionConfig)
	if !ok || !mc.Enabled || mc.TargetHz != 120 {
		t.Fatalf("msg1 = %#v, want SetMotionConfig{Enabled:true, TargetHz:120}", msg1)
	}

	_, msg2, err := cli.nc.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl 2: %v", err)
	}
	ps, ok := msg2.(transport.ProfileSync)
	if !ok || string(ps.Profile) != string(syncRaw) {
		t.Fatalf("msg2 = %#v, want ProfileSync=%s", msg2, syncRaw)
	}
	if sess.Mode() != "generic_dsu" || !sink.isConnected(sess.Slot()) {
		t.Fatalf("mode=%q connected=%v, want generic_dsu and true", sess.Mode(), sink.isConnected(sess.Slot()))
	}

	// Client sends ProfileSync {"select_id":"cemu-motion"} -> OnProfileSelect invoked without dropping session.
	if err := cli.nc.WriteControl(transport.ProfileSync{Profile: json.RawMessage(`{"select_id":"cemu-motion"}`)}); err != nil {
		t.Fatalf("WriteControl ProfileSync: %v", err)
	}
	select {
	case got := <-selectedCh:
		if got != "cemu-motion" {
			t.Fatalf("select_id = %q, want cemu-motion", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnProfileSelect")
	}
	if mgr.ActiveSessions() != 1 {
		t.Fatalf("ActiveSessions = %d, want 1", mgr.ActiveSessions())
	}
}

func TestDualSenseSyncProfileAndDSUGated(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	dsKey, _ := transport.GenerateStaticKeypair(nil)
	genKey, _ := transport.GenerateStaticKeypair(nil)
	sink := newFakeMotionSink()
	demuxer, srvUDP := newTestUDPServer(t)

	var gotFactoryModes []string
	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			gotFactoryModes = append(gotFactoryModes, mode)
			if mode == "dualsense" {
				return backend.NewFake("dualsense", 16)
			}
			return backend.NewFake("generic", 16)
		},
		Demuxer:    demuxer,
		MotionSink: sink,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	// 1. Attach with "dualsense" -> backend instantiated as "dualsense", DSU disabled.
	dsSess, dsCli := attachTestClientWithMode(t, mgr, srvUDP, hostKey, dsKey, "dualsense")
	if dsSess.Mode() != "dualsense" {
		t.Fatalf("dsSess.Mode() = %q, want dualsense", dsSess.Mode())
	}
	if len(gotFactoryModes) != 1 || gotFactoryModes[0] != "dualsense" {
		t.Fatalf("gotFactoryModes = %v, want [dualsense]", gotFactoryModes)
	}

	// SyncProfile with "generic_dsu" on a dualsense session stays on "dualsense",
	// emits SetMotionConfig{Enabled: true, TargetHz: 100} (native IMU), and keeps MotionSink disconnected.
	syncRaw := json.RawMessage(`{"active":{"id":"eden-motion"}}`)
	go func() {
		_ = dsSess.SyncProfile("generic_dsu", true, 100, syncRaw)
	}()
	_, msg1, err := dsCli.nc.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl SetMotionConfig: %v", err)
	}
	if mc, ok := msg1.(transport.SetMotionConfig); !ok || !mc.Enabled || mc.TargetHz != 100 {
		t.Fatalf("dualsense SetMotionConfig = %#v, want Enabled=true TargetHz=100", msg1)
	}
	if _, _, err := dsCli.nc.ReadControl(); err != nil {
		t.Fatalf("ReadControl ProfileSync: %v", err)
	}
	if dsSess.Mode() != "dualsense" || sink.isConnected(dsSess.Slot()) {
		t.Fatalf("mode=%q dsuConnected=%v, want dualsense and false", dsSess.Mode(), sink.isConnected(dsSess.Slot()))
	}

	// 2. Attach with "generic" -> SyncProfile("dualsense") clamps to "generic".
	genSess, genCli := attachTestClientWithMode(t, mgr, srvUDP, hostKey, genKey, "generic")
	go func() {
		_ = genSess.SyncProfile("dualsense", true, 100, syncRaw)
	}()
	_, msg2, err := genCli.nc.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl generic SetMotionConfig: %v", err)
	}
	if mc, ok := msg2.(transport.SetMotionConfig); !ok || mc.Enabled {
		t.Fatalf("generic SetMotionConfig = %#v, want Enabled=false", msg2)
	}
	if _, _, err := genCli.nc.ReadControl(); err != nil {
		t.Fatalf("ReadControl generic ProfileSync: %v", err)
	}
	if genSess.Mode() != "generic" {
		t.Fatalf("genSess.Mode() = %q, want generic", genSess.Mode())
	}
}

func TestSessionTouchpadCounterFilterNeutralResetAndLightbarCache(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	fakeBe := backend.NewFake("dualsense", 16)
	demuxer, srvUDP := newTestUDPServer(t)

	mgr, err := NewManager(Config{
		BackendFactory: func(string) backend.Backend { return fakeBe },
		Demuxer:        demuxer,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKey, "dualsense")

	// 1. Emit LIGHTBAR feedback BEFORE RemoteAddr() binds -> cached and flushed on first UDP packet.
	lbColor := [3]uint8{0x00, 0xff, 0xaa}
	led := uint8(0x05)
	fakeBe.EmitFeedback(model.Feedback{Lightbar: &lbColor, PlayerLED: &led})
	time.Sleep(20 * time.Millisecond)

	// Send first UDP packet (Touchpad) -> binds RemoteAddr, applies touchpad, and flushes cached LIGHTBAR.
	tp5, err := transport.EncodeTouchpad(transport.TouchpadPacket{
		Contacts: [2]transport.TouchpadContact{
			{Active: true, TrackingID: 3, X: 400, Y: 250},
		},
	})
	if err != nil {
		t.Fatalf("EncodeTouchpad: %v", err)
	}
	pkt5, err := cli.cipher.Seal(transport.MsgTouchpad, tp5[:])
	if err != nil {
		t.Fatalf("Seal touchpad 1: %v", err)
	}
	if _, err := cli.udpConn.WriteToUDP(pkt5, cli.srvUDP); err != nil {
		t.Fatalf("WriteToUDP touchpad 1: %v", err)
	}

	// Client must receive the flushed LIGHTBAR packet (skipping any watchdog MsgPing).
	var gotLB transport.LightbarPacket
	for {
		hdr, pt := cli.readUDP(t, time.Second)
		if hdr.Type == transport.MsgPing {
			continue
		}
		if hdr.Type != transport.MsgLightbar {
			t.Fatalf("expected flushed MsgLightbar, got 0x%02x", hdr.Type)
		}
		gotLB, err = transport.DecodeLightbar(pt)
		break
	}
	if err != nil || gotLB.R != 0x00 || gotLB.G != 0xff || gotLB.B != 0xaa || gotLB.PlayerLED != 0x05 {
		t.Fatalf("DecodeLightbar = %+v, err=%v", gotLB, err)
	}

	// Verify touchpad 1 applied, then send newer touchpad packet, then close -> neutral reset.
	waitUntil(t, func() bool { return len(fakeBe.Touchpads()) == 1 }, "touchpad 1 applied")

	tp6, _ := transport.EncodeTouchpad(transport.TouchpadPacket{
		Contacts: [2]transport.TouchpadContact{
			{Active: true, TrackingID: 3, X: 800, Y: 500},
		},
	})
	pkt6, err := cli.cipher.Seal(transport.MsgTouchpad, tp6[:])
	if err != nil {
		t.Fatalf("Seal touchpad 2: %v", err)
	}
	if _, err := cli.udpConn.WriteToUDP(pkt6, cli.srvUDP); err != nil {
		t.Fatalf("WriteToUDP touchpad 2: %v", err)
	}
	waitUntil(t, func() bool { return len(fakeBe.Touchpads()) == 2 }, "touchpad 2 applied")

	if err := sess.Close(); err != nil {
		t.Fatalf("sess.Close: %v", err)
	}
	tps := fakeBe.Touchpads()
	if len(tps) < 3 || tps[len(tps)-1] != model.NeutralTouchpadState() {
		t.Fatalf("expected final touchpad state to be neutral on Close, got %+v", tps)
	}
}

func TestAttachDualSenseFallbackToGeneric(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	sink := newFakeMotionSink()
	demuxer, _ := newTestUDPServer(t)

	dsCreateCalls := 0
	genCreateCalls := 0
	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			if mode == "dualsense" {
				dsCreateCalls++
				be := backend.NewFake("dualsense", 16)
				be.CreateErr = errors.New("/dev/uhid: permission denied")
				return be
			}
			genCreateCalls++
			return backend.NewFake("generic", 16)
		},
		Demuxer:    demuxer,
		MotionSink: sink,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	hostNC, cliNC := dialTestNoisePair(t, hostKey, clientKey)
	type attachMsgs struct {
		slot transport.SlotAssigned
		mc   transport.ModeChanged
		err  error
	}
	msgCh := make(chan attachMsgs, 1)
	go func() {
		mt1, m1, err := cliNC.ReadControl()
		if err != nil {
			msgCh <- attachMsgs{err: err}
			return
		}
		if mt1 != transport.CtrlSlotAssigned {
			msgCh <- attachMsgs{err: fmt.Errorf("msg1 = 0x%02x, want SlotAssigned", mt1)}
			return
		}
		mt2, m2, err := cliNC.ReadControl()
		if err != nil {
			msgCh <- attachMsgs{err: err}
			return
		}
		if mt2 != transport.CtrlModeChanged {
			msgCh <- attachMsgs{err: fmt.Errorf("msg2 = 0x%02x, want ModeChanged", mt2)}
			return
		}
		msgCh <- attachMsgs{slot: m1.(transport.SlotAssigned), mc: m2.(transport.ModeChanged)}
	}()

	sess, err := mgr.Attach(hostNC, clientKey.Public, model.ClientCaps{HasVibrator: true}, "dualsense")
	if err != nil {
		t.Fatalf("Attach fallback error = %v", err)
	}
	msgs := <-msgCh
	if msgs.err != nil {
		t.Fatalf("client ReadControl: %v", msgs.err)
	}
	if msgs.slot.ActiveMode != "generic" {
		t.Fatalf("SlotAssigned.ActiveMode = %q, want generic", msgs.slot.ActiveMode)
	}
	if msgs.mc.ActiveMode != "generic" || msgs.mc.Switching || !strings.Contains(msgs.mc.FallbackReason, "/dev/uhid: permission denied") {
		t.Fatalf("ModeChanged = %+v, want generic + !Switching + fallback_reason", msgs.mc)
	}
	if sess.Mode() != "generic" {
		t.Fatalf("sess.Mode() = %q, want generic", sess.Mode())
	}

	// SyncProfile("dualsense", motionEnabled=true) must clamp to active fallback "generic"
	// without retrying dualsense.Create() or enabling motion.
	syncRaw := json.RawMessage(`{"active":{"id":"dualsense","mode":"dualsense"}}`)
	go func() {
		_ = sess.SyncProfile("dualsense", true, 100, syncRaw)
	}()
	_, sm1, err := cliNC.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl SetMotionConfig: %v", err)
	}
	if mc, ok := sm1.(transport.SetMotionConfig); !ok || mc.Enabled {
		t.Fatalf("SetMotionConfig = %#v, want Enabled=false", sm1)
	}
	if _, _, err := cliNC.ReadControl(); err != nil {
		t.Fatalf("ReadControl ProfileSync: %v", err)
	}
	if dsCreateCalls != 1 || genCreateCalls != 1 {
		t.Fatalf("create calls ds=%d gen=%d, want 1 and 1", dsCreateCalls, genCreateCalls)
	}

	// Superseding reconnect reuses the existing fallback generic backend without recreating.
	hostNC2, cliNC2 := dialTestNoisePair(t, hostKey, clientKey)
	slot2Ch := make(chan transport.SlotAssigned, 1)
	go func() {
		_, m, err := cliNC2.ReadControl()
		if err == nil {
			slot2Ch <- m.(transport.SlotAssigned)
		}
	}()
	sess2, err := mgr.Attach(hostNC2, clientKey.Public, model.ClientCaps{HasVibrator: true}, "dualsense")
	if err != nil {
		t.Fatalf("superseding Attach: %v", err)
	}
	slot2 := <-slot2Ch
	if slot2.ActiveMode != "generic" || sess2.Mode() != "generic" {
		t.Fatalf("superseded mode = (%q, %q), want generic", slot2.ActiveMode, sess2.Mode())
	}
	if dsCreateCalls != 1 || genCreateCalls != 1 {
		t.Fatalf("after supersede create calls ds=%d gen=%d, want 1 and 1", dsCreateCalls, genCreateCalls)
	}
}

func TestAttachDualSenseAndGenericBothFailEmitsBackendUnavailable(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	demuxer, _ := newTestUDPServer(t)

	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			be := backend.NewFake(mode, 16)
			be.CreateErr = fmt.Errorf("%s unavailable", mode)
			return be
		},
		Demuxer: demuxer,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	hostNC, cliNC := dialTestNoisePair(t, hostKey, clientKey)
	errCh := make(chan transport.ControlError, 1)
	go func() {
		mt, m, err := cliNC.ReadControl()
		if err == nil && mt == transport.CtrlError {
			errCh <- m.(transport.ControlError)
		}
	}()

	if _, err := mgr.Attach(hostNC, clientKey.Public, model.ClientCaps{}, "dualsense"); err == nil {
		t.Fatal("expected Attach error when both dualsense and generic fail")
	}
	select {
	case ce := <-errCh:
		if ce.Name != "backend_unavailable" {
			t.Fatalf("ControlError.Name = %q, want backend_unavailable", ce.Name)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for backend_unavailable ControlError")
	}
}

func TestLiveBackendSwitchingAndFallback(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	sink := newFakeMotionSink()
	demuxer, srvUDP := newTestUDPServer(t)

	var (
		mu             sync.Mutex
		failDualSense  bool
		failGeneric    bool
		createdGeneric []*backend.Fake
		createdDS      []*backend.Fake
	)
	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			mu.Lock()
			defer mu.Unlock()
			if mode == "dualsense" {
				be := backend.NewFake("dualsense", 16)
				if failDualSense {
					be.CreateErr = errors.New("/dev/uhid: permission denied")
				}
				createdDS = append(createdDS, be)
				return be
			}
			be := backend.NewFake("generic", 16)
			if failGeneric {
				be.CreateErr = errors.New("/dev/uinput: permission denied")
			}
			createdGeneric = append(createdGeneric, be)
			return be
		},
		Demuxer:    demuxer,
		MotionSink: sink,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKey, "generic")

	// Bind UDP remote address by sending a PING.
	pingBuf := transport.EncodePing(transport.PingPacket{Token: 1, TimestampUs: 100})
	pingPkt, err := cli.cipher.Seal(transport.MsgPing, pingBuf[:])
	if err != nil {
		t.Fatalf("Seal ping: %v", err)
	}
	if _, err := cli.udpConn.WriteToUDP(pingPkt, cli.srvUDP); err != nil {
		t.Fatalf("WriteToUDP ping: %v", err)
	}
	waitUntil(t, func() bool { return sess.RemoteAddr() != nil }, "UDP bound")

	// 1. Live switch generic -> dualsense via ApplyProfile.
	syncDS := json.RawMessage(`{"active":{"id":"dualsense","mode":"dualsense"}}`)
	errCh := make(chan error, 1)
	go func() {
		errCh <- sess.ApplyProfile("dualsense", true, 100, syncDS)
	}()

	expectCtrl := func(wantType uint8) transport.ControlMessage {
		t.Helper()
		mt, m, err := cli.nc.ReadControl()
		if err != nil {
			t.Fatalf("ReadControl(0x%02x): %v", wantType, err)
		}
		if mt != wantType {
			t.Fatalf("got ctrl 0x%02x (%#v), want 0x%02x", mt, m, wantType)
		}
		return m
	}

	_ = expectCtrl(transport.CtrlStopAll)
	mcStart := expectCtrl(transport.CtrlModeChanged).(transport.ModeChanged)
	if !mcStart.Switching {
		t.Fatalf("expected Switching=true, got %+v", mcStart)
	}
	mcDone := expectCtrl(transport.CtrlModeChanged).(transport.ModeChanged)
	if mcDone.ActiveMode != "dualsense" || mcDone.Switching || mcDone.FallbackReason != "" {
		t.Fatalf("expected dualsense !Switching, got %+v", mcDone)
	}
	motionCfg := expectCtrl(transport.CtrlSetMotionConfig).(transport.SetMotionConfig)
	if !motionCfg.Enabled || motionCfg.TargetHz != 100 {
		t.Fatalf("SetMotionConfig = %+v, want Enabled=true TargetHz=100", motionCfg)
	}
	_ = expectCtrl(transport.CtrlProfileSync)
	if err := <-errCh; err != nil {
		t.Fatalf("ApplyProfile dualsense: %v", err)
	}

	mu.Lock()
	gen0 := createdGeneric[0]
	ds0 := createdDS[0]
	mu.Unlock()
	if !gen0.Closed() || len(gen0.Inputs()) == 0 {
		t.Fatalf("old generic closed=%v inputs=%d, want closed and neutral reset", gen0.Closed(), len(gen0.Inputs()))
	}

	// Verify feedbackWriter now reads from the new dualsense backend.
	ds0.EmitFeedback(model.Feedback{
		Rumble: &model.RumbleEffect{Seq: 1, ID: 0, Op: model.RumblePlay, Strong: 0x4000, Weak: 0x2000, Duration: 50 * time.Millisecond},
	})
	_ = cli.udpConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 256)
	var gotRumble bool
	for range 4 {
		n, _, err := cli.udpConn.ReadFromUDP(buf)
		if err != nil {
			t.Fatalf("ReadFromUDP rumble: %v", err)
		}
		hdr, _, err := cli.cipher.Open(buf[:n], nil)
		if err != nil {
			t.Fatalf("Open UDP: %v", err)
		}
		if hdr.Type == transport.MsgRumble {
			gotRumble = true
			break
		}
	}
	if !gotRumble {
		t.Fatal("expected MsgRumble from newly switched dualsense backend")
	}

	// 2. Live switch dualsense -> generic_dsu via ApplyProfile.
	syncDSU := json.RawMessage(`{"active":{"id":"eden-motion","mode":"generic_dsu"}}`)
	go func() {
		errCh <- sess.ApplyProfile("generic_dsu", true, 120, syncDSU)
	}()
	_ = expectCtrl(transport.CtrlStopAll)
	_ = expectCtrl(transport.CtrlModeChanged) // switching=true
	mcDSU := expectCtrl(transport.CtrlModeChanged).(transport.ModeChanged)
	if mcDSU.ActiveMode != "generic_dsu" || mcDSU.Switching {
		t.Fatalf("expected generic_dsu !Switching, got %+v", mcDSU)
	}
	motionDSU := expectCtrl(transport.CtrlSetMotionConfig).(transport.SetMotionConfig)
	if !motionDSU.Enabled || motionDSU.TargetHz != 120 {
		t.Fatalf("DSU SetMotionConfig = %+v, want Enabled=true TargetHz=120", motionDSU)
	}
	_ = expectCtrl(transport.CtrlProfileSync)
	if err := <-errCh; err != nil {
		t.Fatalf("ApplyProfile generic_dsu: %v", err)
	}
	if !ds0.Closed() || len(ds0.Touchpads()) == 0 || !sink.isConnected(sess.Slot()) {
		t.Fatalf("ds0 closed=%v touchpads=%d dsu=%v", ds0.Closed(), len(ds0.Touchpads()), sink.isConnected(sess.Slot()))
	}

	// 3. Same-backend switch generic_dsu -> generic via CtrlSetMode (no backend recreation).
	if err := cli.nc.WriteControl(transport.SetMode{Mode: "generic"}); err != nil {
		t.Fatalf("WriteControl SetMode(generic): %v", err)
	}
	mcGen := expectCtrl(transport.CtrlModeChanged).(transport.ModeChanged)
	if mcGen.ActiveMode != "generic" || mcGen.Switching || sink.isConnected(sess.Slot()) {
		t.Fatalf("same-backend switch = %+v dsu=%v, want generic !Switching !dsu", mcGen, sink.isConnected(sess.Slot()))
	}
	mu.Lock()
	genCountBeforeFail := len(createdGeneric)
	mu.Unlock()
	if genCountBeforeFail != 2 {
		t.Fatalf("expected 2 generic backends so far, got %d", genCountBeforeFail)
	}

	// 4. Live switch generic -> dualsense where dualsense.Create fails -> fallback to generic.
	mu.Lock()
	failDualSense = true
	mu.Unlock()
	go func() {
		errCh <- sess.ApplyProfile("dualsense", true, 100, syncDS)
	}()
	_ = expectCtrl(transport.CtrlStopAll)
	_ = expectCtrl(transport.CtrlModeChanged) // switching=true
	mcFallback := expectCtrl(transport.CtrlModeChanged).(transport.ModeChanged)
	if mcFallback.ActiveMode != "generic" || mcFallback.Switching || !strings.Contains(mcFallback.FallbackReason, "/dev/uhid: permission denied") {
		t.Fatalf("fallback ModeChanged = %+v, want generic + fallback_reason", mcFallback)
	}
	motionFB := expectCtrl(transport.CtrlSetMotionConfig).(transport.SetMotionConfig)
	if motionFB.Enabled {
		t.Fatalf("fallback SetMotionConfig.Enabled = true, want false")
	}
	_ = expectCtrl(transport.CtrlProfileSync)
	if err := <-errCh; err != nil {
		t.Fatalf("ApplyProfile fallback: %v", err)
	}

	// 5. Concurrent input traffic during SwitchMode passes -race.
	stopInput := make(chan struct{})
	var inputWG sync.WaitGroup
	inputWG.Add(1)
	go func() {
		defer inputWG.Done()
		var seq uint16
		for {
			select {
			case <-stopInput:
				return
			default:
				seq++
				sess.enqueueInput(model.InputState{Seq: seq, Buttons: 1})
				time.Sleep(time.Millisecond)
			}
		}
	}()

	// 6. Live switch where BOTH dualsense and generic fail -> Error(backend_unavailable) + Close.
	mu.Lock()
	failGeneric = true
	mu.Unlock()
	go func() {
		_ = sess.SwitchMode("dualsense")
	}()
	_ = expectCtrl(transport.CtrlStopAll)
	_ = expectCtrl(transport.CtrlModeChanged) // switching=true
	ce := expectCtrl(transport.CtrlError).(transport.ControlError)
	if ce.Name != "backend_unavailable" {
		t.Fatalf("ControlError.Name = %q, want backend_unavailable", ce.Name)
	}
	<-sess.Done()
	close(stopInput)
	inputWG.Wait()
}

func TestLiveSwitchDualSenseGenericDualSenseReflushesLightbar(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	demuxer, srvUDP := newTestUDPServer(t)

	var dsMu sync.Mutex
	var dsBackends []*backend.Fake
	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			fb := backend.NewFake(mode, 16)
			if mode == "dualsense" {
				dsMu.Lock()
				dsBackends = append(dsBackends, fb)
				dsMu.Unlock()
			}
			return fb
		},
		Demuxer: demuxer,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKey, "dualsense")

	// Bind UDP RemoteAddr() first so lightbarPending is false before switching.
	ping := transport.EncodePing(transport.PingPacket{Token: 1, TimestampUs: 100})
	pkt, err := cli.cipher.Seal(transport.MsgPing, ping[:])
	if err != nil {
		t.Fatalf("Seal ping: %v", err)
	}
	if _, err := cli.udpConn.WriteToUDP(pkt, cli.srvUDP); err != nil {
		t.Fatalf("WriteToUDP ping: %v", err)
	}
	waitUntil(t, func() bool { return sess.udpCipher.RemoteAddr() != nil }, "udp bound")

	// Emit Lightbar on ds1 and drain it.
	lbColor := [3]uint8{0x12, 0x34, 0x56}
	led := uint8(0x09)
	dsMu.Lock()
	ds1 := dsBackends[0]
	dsMu.Unlock()
	ds1.EmitFeedback(model.Feedback{Lightbar: &lbColor, PlayerLED: &led})
	for {
		hdr, _ := cli.readUDP(t, time.Second)
		if hdr.Type == transport.MsgPing || hdr.Type == transport.MsgPong {
			continue
		}
		if hdr.Type != transport.MsgLightbar {
			t.Fatalf("expected initial MsgLightbar, got 0x%02x", hdr.Type)
		}
		break
	}

	expectCtrl := func(wantType uint8) any {
		t.Helper()
		for {
			ct, msg, err := cli.nc.ReadControl()
			if err != nil {
				t.Fatalf("ReadControl(%d): %v", wantType, err)
			}
			if ct == wantType {
				return msg
			}
		}
	}

	// Switch dualsense -> generic.
	errCh := make(chan error, 2)
	go func() { errCh <- sess.SwitchMode("generic") }()
	_ = expectCtrl(transport.CtrlStopAll)
	_ = expectCtrl(transport.CtrlModeChanged) // switching=true
	mcGen := expectCtrl(transport.CtrlModeChanged).(transport.ModeChanged)
	if mcGen.ActiveMode != "generic" || mcGen.Switching {
		t.Fatalf("mcGen = %+v, want generic !Switching", mcGen)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("SwitchMode(generic): %v", err)
	}

	// Switch generic -> dualsense: ModeChanged(switching=false) arrives, then cached LIGHTBAR is re-flushed.
	go func() { errCh <- sess.SwitchMode("dualsense") }()
	_ = expectCtrl(transport.CtrlStopAll)
	_ = expectCtrl(transport.CtrlModeChanged) // switching=true
	mcDS := expectCtrl(transport.CtrlModeChanged).(transport.ModeChanged)
	if mcDS.ActiveMode != "dualsense" || mcDS.Switching {
		t.Fatalf("mcDS = %+v, want dualsense !Switching", mcDS)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("SwitchMode(dualsense): %v", err)
	}

	var gotLB transport.LightbarPacket
	for {
		hdr, pt := cli.readUDP(t, time.Second)
		if hdr.Type == transport.MsgPing || hdr.Type == transport.MsgPong || hdr.Type == transport.MsgRumble {
			continue
		}
		if hdr.Type != transport.MsgLightbar {
			t.Fatalf("expected re-flushed MsgLightbar, got 0x%02x", hdr.Type)
		}
		gotLB, err = transport.DecodeLightbar(pt)
		break
	}
	if err != nil || gotLB.R != 0x12 || gotLB.G != 0x34 || gotLB.B != 0x56 || gotLB.PlayerLED != 0x09 {
		t.Fatalf("re-flushed DecodeLightbar = %+v, err=%v", gotLB, err)
	}
}

func TestSupersedeMidSwitchNilBackendRecreatesBackend(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	demuxer, srvUDP := newTestUDPServer(t)

	var created atomic.Int32
	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			created.Add(1)
			return backend.NewFake(mode, 16)
		},
		Demuxer: demuxer,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess1, _ := attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKey, "generic")

	// Simulate mid-SwitchMode state where s.backend was cleared to nil before supersede.
	sess1.backendMu.Lock()
	oldBe := sess1.backend
	sess1.backend = nil
	sess1.backendMu.Unlock()
	if oldBe != nil {
		_ = oldBe.Close()
	}

	sess2, _ := attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKey, "generic")
	if sess2.currentBackend() == nil {
		t.Fatal("sess2.currentBackend() = nil, want recreated backend after supersede")
	}
	if sess2.Mode() != "generic" {
		t.Fatalf("sess2.Mode() = %q, want generic", sess2.Mode())
	}
	if created.Load() != 2 {
		t.Fatalf("BackendFactory calls = %d, want 2", created.Load())
	}
	if mgr.ActiveSessions() != 1 {
		t.Fatalf("ActiveSessions = %d, want 1", mgr.ActiveSessions())
	}
}

func TestSupersedePreservesProfileID(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	demuxer, srvUDP := newTestUDPServer(t)

	mgr, err := NewManager(Config{
		BackendFactory:  func(string) backend.Backend { return backend.NewFake("generic", 16) },
		Demuxer:         demuxer,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess1, _ := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)
	sess1.SetProfileID("eden-motion")

	sess2, _ := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)
	if sess2.Slot() != sess1.Slot() {
		t.Fatalf("superseded slot = %d, want %d", sess2.Slot(), sess1.Slot())
	}
	if got := sess2.ProfileID(); got != "eden-motion" {
		t.Fatalf("superseded ProfileID = %q, want eden-motion preserved across reconnect", got)
	}
}

func TestMultiSlotProfileSwitchIsolation(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKeyA, _ := transport.GenerateStaticKeypair(nil)
	clientKeyB, _ := transport.GenerateStaticKeypair(nil)
	sink := newFakeMotionSink()
	demuxer, srvUDP := newTestUDPServer(t)

	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			if mode == "dualsense" {
				return backend.NewFake("dualsense", 16)
			}
			return backend.NewFake("generic", 16)
		},
		Demuxer:         demuxer,
		MotionSink:      sink,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sessA, cliA := attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKeyA, "generic")
	sessA.SetProfileID("default-generic")
	sessB, _ := attachTestClientWithMode(t, mgr, srvUDP, hostKey, clientKeyB, "dualsense")
	sessB.SetProfileID("dualsense")

	if sessA.Slot() == sessB.Slot() {
		t.Fatalf("slots must differ, both = %d", sessA.Slot())
	}
	if mgr.ActiveSessions() != 2 {
		t.Fatalf("ActiveSessions = %d, want 2", mgr.ActiveSessions())
	}
	if sessA.Mode() != "generic" || sessB.Mode() != "dualsense" {
		t.Fatalf("modes A=%q B=%q, want generic/dualsense", sessA.Mode(), sessB.Mode())
	}
	backendB := sessB.currentBackend()

	// Switch only slot A to generic_dsu; drain its 3 control messages.
	syncRaw := json.RawMessage(`{"active":{"id":"eden-motion","mode":"generic_dsu"},"profiles":[]}`)
	errCh := make(chan error, 1)
	go func() { errCh <- sessA.ApplyProfile("generic_dsu", true, 100, syncRaw) }()
	for range 3 {
		if _, _, err := cliA.nc.ReadControl(); err != nil {
			t.Fatalf("client A ReadControl during ApplyProfile: %v", err)
		}
	}
	if err := <-errCh; err != nil {
		t.Fatalf("sessA.ApplyProfile: %v", err)
	}

	if sessA.Mode() != "generic_dsu" || sessA.ProfileID() != "default-generic" {
		t.Fatalf("sessA mode=%q profile=%q, want generic_dsu/default-generic", sessA.Mode(), sessA.ProfileID())
	}
	if !sink.isConnected(sessA.Slot()) || sink.isConnected(sessB.Slot()) {
		t.Fatalf("DSU connected A=%v B=%v, want true/false", sink.isConnected(sessA.Slot()), sink.isConnected(sessB.Slot()))
	}
	if sessB.Mode() != "dualsense" || sessB.ProfileID() != "dualsense" {
		t.Fatalf("sessB disturbed: mode=%q profile=%q, want dualsense/dualsense", sessB.Mode(), sessB.ProfileID())
	}
	if sessB.currentBackend() != backendB {
		t.Fatal("sessB backend was replaced by slot A switch")
	}
	if fb, ok := backendB.(*backend.Fake); ok && fb.Closed() {
		t.Fatal("sessB backend was closed by slot A switch")
	}
}

func TestMultiSlotFourClientsFillAndRumbleRouting(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	sink := newFakeMotionSink()
	demuxer, srvUDP := newTestUDPServer(t)

	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			if mode == "dualsense" {
				return backend.NewFake("dualsense", 16)
			}
			return backend.NewFake("generic", 16)
		},
		Demuxer:         demuxer,
		MotionSink:      sink,
		WatchdogTimeout: 30 * time.Second,
		PingInterval:    10 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	keys := make([]noise.DHKey, 4)
	for i := range keys {
		keys[i], _ = transport.GenerateStaticKeypair(nil)
	}
	modes := []string{"generic", "dualsense", "generic_dsu", "generic"}
	sessions := make([]*Session, 4)
	clients := make([]*testClient, 4)
	slots := map[int]bool{}
	for i, mode := range modes {
		sessions[i], clients[i] = attachTestClientWithMode(t, mgr, srvUDP, hostKey, keys[i], mode)
		slots[sessions[i].Slot()] = true
	}
	for slot := range DefaultMaxSlots {
		if !slots[slot] {
			t.Fatalf("slot %d never assigned, assigned=%v", slot, slots)
		}
		if sessions[slot].Mode() != modes[slot] {
			t.Fatalf("slot %d mode = %q, want %q", slot, sessions[slot].Mode(), modes[slot])
		}
	}
	if mgr.ActiveSessions() != DefaultMaxSlots {
		t.Fatalf("ActiveSessions = %d, want %d", mgr.ActiveSessions(), DefaultMaxSlots)
	}

	// 5th distinct client gets ErrSlotUnavailable when full.
	k5, _ := transport.GenerateStaticKeypair(nil)
	hostNC, cliNC := dialTestNoisePair(t, hostKey, k5)
	errCh := make(chan uint16, 1)
	go func() {
		mt, msg, err := cliNC.ReadControl()
		if err == nil && mt == transport.CtrlError {
			errCh <- msg.(transport.ControlError).Code
			return
		}
		errCh <- 0
	}()
	if _, err := mgr.Attach(hostNC, k5.Public, model.ClientCaps{HasVibrator: true}, "generic"); !errors.Is(err, ErrSlotUnavailable) {
		t.Fatalf("5th Attach err = %v, want ErrSlotUnavailable", err)
	}
	if code := <-errCh; code != transport.ErrCodeSlotUnavailable {
		t.Fatalf("5th client error code = %d, want %d", code, transport.ErrCodeSlotUnavailable)
	}

	// Bind A/B UDP addresses via ping (pong proves bind and drains it).
	for i, cli := range clients[:2] {
		cli.sendPing(t, uint32(i+1), 0)
		hdr, _ := cli.readUDP(t, 2*time.Second)
		if hdr.Type != transport.MsgPong {
			t.Fatalf("client %d got msg type 0x%02x, want MsgPong", i, hdr.Type)
		}
	}

	backendA := sessions[0].currentBackend().(*backend.Fake)
	backendB := sessions[1].currentBackend().(*backend.Fake)
	expectRumble := func(cli *testClient, backend *backend.Fake, id uint16, other *testClient) {
		t.Helper()
		if !backend.EmitFeedback(model.Feedback{Rumble: &model.RumbleEffect{ID: id, Op: model.RumblePlay, Strong: 40000, Duration: 100 * time.Millisecond}}) {
			t.Fatalf("EmitFeedback(%d) returned false", id)
		}
		hdr, pt := cli.readUDP(t, 2*time.Second)
		if hdr.Type != transport.MsgRumble {
			t.Fatalf("got msg type 0x%02x, want MsgRumble", hdr.Type)
		}
		rp, err := transport.DecodeRumble(pt)
		if err != nil {
			t.Fatalf("DecodeRumble: %v", err)
		}
		if rp.EffectID != id {
			t.Fatalf("rumble EffectID = %d, want %d (wrong slot's feedback)", rp.EffectID, id)
		}
		_ = other.udpConn.SetReadDeadline(time.Now().Add(150 * time.Millisecond))
		buf := make([]byte, transport.MaxDatagramSize)
		if n, _, err := other.udpConn.ReadFromUDP(buf); err == nil {
			t.Fatalf("other slot received unexpected %d bytes (rumble cross-talk)", n)
		}
	}
	expectRumble(clients[1], backendB, 11, clients[0])
	expectRumble(clients[0], backendA, 12, clients[1])
}

func TestSessionTelemetryCountersAndFallback(t *testing.T) {
	hostKey, _ := transport.GenerateStaticKeypair(nil)
	clientKey, _ := transport.GenerateStaticKeypair(nil)
	demuxer, srvUDP := newTestUDPServer(t)

	mgr, err := NewManager(Config{
		BackendFactory: func(mode string) backend.Backend {
			if mode == "dualsense" {
				be := backend.NewFake("dualsense", 16)
				be.CreateErr = errors.New("/dev/uhid: permission denied")
				return be
			}
			return backend.NewFake("generic", 16)
		},
		Demuxer:         demuxer,
		WatchdogTimeout: 2 * time.Second,
		PingInterval:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	sess, cli := attachTestClient(t, mgr, srvUDP, hostKey, clientKey)
	sess.SetProfileID("dualsense")

	// Live-switch to dualsense fails to create and falls back to generic.
	switchErr := make(chan error, 1)
	go func() { switchErr <- sess.SwitchMode("dualsense") }()
	for range 3 { // StopAll, ModeChanged(switching=true), ModeChanged(switching=false, fallback)
		if _, _, err := cli.nc.ReadControl(); err != nil {
			t.Fatalf("client ReadControl during SwitchMode: %v", err)
		}
	}
	if err := <-switchErr; err != nil {
		t.Fatalf("SwitchMode(dualsense): %v", err)
	}

	tel := sess.Telemetry()
	if tel.Slot != sess.Slot() || tel.Mode != "generic" || tel.ProfileID != "dualsense" {
		t.Fatalf("Telemetry identity = %+v, want slot=%d mode=generic profile=dualsense", tel, sess.Slot())
	}
	if !strings.Contains(tel.FallbackReason, "permission denied") {
		t.Fatalf("FallbackReason = %q, want persisted dualsense create failure", tel.FallbackReason)
	}
	if tel.RxPackets != 0 || tel.RxDropped != 0 {
		t.Fatalf("initial counters = %+v, want rx=0 dropped=0", tel)
	}

	// Valid ping: rx++ and pong tx++.
	cli.sendPing(t, 42, 1000)
	hdr, _ := cli.readUDP(t, 2*time.Second)
	if hdr.Type != transport.MsgPong {
		t.Fatalf("got msg type 0x%02x, want MsgPong", hdr.Type)
	}
	waitUntil(t, func() bool {
		tel = sess.Telemetry()
		return tel.RxPackets >= 1 && tel.TxPackets >= 1
	}, "rx/tx counters after ping")

	// Forged packet: decrypt failure counts as dropped, not rx.
	forged := makeRawUDPPacket(sess.ID(), make([]byte, transport.PingSize+transport.AEADTagSize))
	if _, err := cli.udpConn.WriteToUDP(forged, srvUDP); err != nil {
		t.Fatalf("forged write: %v", err)
	}
	waitUntil(t, func() bool { return sess.Telemetry().RxDropped >= 1 }, "rx_dropped after forged packet")
	if got := sess.Telemetry().RxPackets; got != 1 {
		t.Fatalf("RxPackets = %d after forged packet, want still 1", got)
	}

	// Authenticated but undecodable payload: dropped only, never rx.
	badPing, err := cli.cipher.Seal(transport.MsgPing, []byte{0x01})
	if err != nil {
		t.Fatalf("seal truncated ping: %v", err)
	}
	if _, err := cli.udpConn.WriteToUDP(badPing, srvUDP); err != nil {
		t.Fatalf("truncated ping write: %v", err)
	}
	waitUntil(t, func() bool { return sess.Telemetry().RxDropped >= 2 }, "rx_dropped after truncated ping")
	if got := sess.Telemetry().RxPackets; got != 1 {
		t.Fatalf("RxPackets = %d after truncated ping, want still 1 (no double-count)", got)
	}
	if got := sess.Telemetry().UptimeSec; got < 0 || got > 60 {
		t.Fatalf("UptimeSec = %d, want 0..60 for fresh session", got)
	}
}
