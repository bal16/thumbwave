package session_test

import (
	"encoding/base64"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/flynn/noise"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
	"github.com/bal16/thumbwave/host/internal/session"
	"github.com/bal16/thumbwave/host/internal/transport"
)

func dialUnpairedPair(t *testing.T, hostStatic, clientStatic noise.DHKey) (*transport.NoiseConn, *transport.NoiseConn) {
	t.Helper()
	cConn, hConn := net.Pipe()
	done := make(chan *transport.NoiseConn, 1)
	go func() {
		nc, err := transport.AcceptNoise(hConn, hostStatic, 2*time.Second, nil)
		if err != nil {
			t.Errorf("AcceptNoise: %v", err)
			done <- nil
			return
		}
		done <- nc
	}()
	cNC, err := transport.DialNoise(cConn, clientStatic, hostStatic.Public, nil)
	if err != nil {
		t.Fatalf("DialNoise: %v", err)
	}
	hNC := <-done
	if hNC == nil {
		t.Fatal("AcceptNoise failed")
	}
	return cNC, hNC
}

func TestPairingTokenEntropyAndURI(t *testing.T) {
	store, err := session.OpenDeviceStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenDeviceStore: %v", err)
	}
	pm := session.NewPairManager(store, session.PairConfig{})

	tok1, exp1, err := pm.IssueToken()
	if err != nil {
		t.Fatalf("IssueToken(1): %v", err)
	}
	tok2, _, err := pm.IssueToken()
	if err != nil {
		t.Fatalf("IssueToken(2): %v", err)
	}
	if tok1 == tok2 {
		t.Fatal("IssueToken returned duplicate tokens")
	}
	raw, err := base64.RawURLEncoding.DecodeString(tok1)
	if err != nil || len(raw) < 16 {
		t.Fatalf("token must decode to >=16 bytes (128-bit), got len=%d err=%v", len(raw), err)
	}
	if ttl := time.Until(exp1); ttl < 115*time.Second || ttl > 125*time.Second {
		t.Fatalf("default token TTL = %v, want ~120s", ttl)
	}

	hostStatic, _ := transport.GenerateStaticKeypair(nil)
	uri := session.FormatPairingURI([]string{"192.168.1.10:47800", "[fe80::1]:47800"}, hostStatic.Public, tok1, "Living Room PC")
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "thumbwave" || u.Host != "pair" {
		t.Fatalf("invalid pairing URI: %q (%v)", uri, err)
	}
	q := u.Query()
	if q.Get("v") != "0" || q.Get("tok") != tok1 || q.Get("name") != "Living Room PC" {
		t.Fatalf("unexpected pairing URI params: %v", q)
	}
	if q.Get("host") != "192.168.1.10:47800,[fe80::1]:47800" {
		t.Fatalf("unexpected host param: %q", q.Get("host"))
	}
}

func TestPairingSingleUseExpiryVersionAndRateLimit(t *testing.T) {
	store, err := session.OpenDeviceStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenDeviceStore: %v", err)
	}

	var clockMu sync.Mutex
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	pm := session.NewPairManager(store, session.PairConfig{
		TokenTTL:            120 * time.Second,
		MaxAttemptsPerIP:    3,
		MaxAttemptsPerToken: 2,
		IPWindow:            time.Minute,
		Now: func() time.Time {
			clockMu.Lock()
			defer clockMu.Unlock()
			return now
		},
	})

	hostStatic, _ := transport.GenerateStaticKeypair(nil)
	client1, _ := transport.GenerateStaticKeypair(nil)
	client2, _ := transport.GenerateStaticKeypair(nil)

	// 1) Valid pairing succeeds and persists client1.
	tok, _, err := pm.IssueToken()
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}
	cNC, hNC := dialUnpairedPair(t, hostStatic, client1)
	defer cNC.Close()
	defer hNC.Close()

	done := make(chan error, 1)
	go func() {
		_, err := pm.HandleUnpaired(hNC, "192.168.1.50")
		done <- err
	}()
	if err := cNC.WriteControl(transport.PairRequest{ProtocolVersion: 0, Token: tok}); err != nil {
		t.Fatalf("WriteControl: %v", err)
	}
	msgType, msg, err := cNC.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("HandleUnpaired: %v", err)
	}
	if pr, ok := msg.(transport.PairResult); msgType != transport.CtrlPairResult || !ok || !pr.OK {
		t.Fatalf("expected PairResult{OK:true}, got type=0x%02x msg=%#v", msgType, msg)
	}
	if !store.IsTrusted(client1.Public) {
		t.Fatal("client1 must be trusted after successful pairing")
	}

	// 2) Reusing the consumed token fails with token_invalid and closes TCP.
	assertPairRejected := func(name, ip string, client noise.DHKey, req transport.PairRequest, wantCode uint16, wantErr error) {
		t.Helper()
		cc, hc := dialUnpairedPair(t, hostStatic, client)
		defer cc.Close()
		defer hc.Close()

		resCh := make(chan error, 1)
		go func() {
			_, err := pm.HandleUnpaired(hc, ip)
			resCh <- err
		}()
		if err := cc.WriteControl(req); err != nil {
			t.Fatalf("%s WriteControl: %v", name, err)
		}
		mt, m, err := cc.ReadControl()
		if err != nil {
			t.Fatalf("%s ReadControl(error reply): %v", name, err)
		}
		if ce, ok := m.(transport.ControlError); mt != transport.CtrlError || !ok || ce.Code != wantCode {
			t.Fatalf("%s got type=0x%02x msg=%#v, want ControlError code=%d", name, mt, m, wantCode)
		}
		gotErr := <-resCh
		if gotErr == nil {
			t.Fatalf("%s HandleUnpaired expected error, got nil", name)
		}
		if wantErr != nil && !errors.Is(gotErr, wantErr) {
			t.Fatalf("%s HandleUnpaired err=%v, want %v", name, gotErr, wantErr)
		}
		// Host must close TCP immediately after sending Error.
		if _, _, err := cc.ReadControl(); err == nil {
			t.Fatalf("%s expected TCP close after rejection", name)
		}
	}

	assertPairRejected("reused_token", "192.168.1.51", client2, transport.PairRequest{ProtocolVersion: 0, Token: tok}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)

	// 3) Unsupported protocol version fails with unsupported_version.
	tokVer, _, _ := pm.IssueToken()
	assertPairRejected("bad_version", "192.168.1.52", client2, transport.PairRequest{ProtocolVersion: 9, Token: tokVer}, transport.ErrCodeUnsupportedVersion, session.ErrUnsupportedVersion)

	// 4) Expired token fails with token_invalid.
	tokExp, _, _ := pm.IssueToken()
	clockMu.Lock()
	now = now.Add(121 * time.Second)
	clockMu.Unlock()
	assertPairRejected("expired_token", "192.168.1.53", client2, transport.PairRequest{ProtocolVersion: 0, Token: tokExp}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)

	// 5) Per-IP rate limit blocks further attempts from same IP (even with different ephemeral ports & fresh valid token).
	assertPairRejected("ip_attempt_1", "10.0.0.99:40001", client2, transport.PairRequest{ProtocolVersion: 0, Token: "wrong-1"}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)
	assertPairRejected("ip_attempt_2", "10.0.0.99:40002", client2, transport.PairRequest{ProtocolVersion: 0, Token: "wrong-2"}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)
	assertPairRejected("ip_attempt_3", "10.0.0.99:40003", client2, transport.PairRequest{ProtocolVersion: 0, Token: "wrong-3"}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)
	tokFresh, _, _ := pm.IssueToken()
	assertPairRejected("ip_rate_limited", "10.0.0.99:40004", client2, transport.PairRequest{ProtocolVersion: 0, Token: tokFresh}, transport.ErrCodeTokenInvalid, session.ErrRateLimited)

	// 6) Per-token rate limit evicts active token after MaxAttemptsPerToken (2) failed guesses from distinct IPs.
	assertPairRejected("tok_guess_1", "10.0.0.10", client2, transport.PairRequest{ProtocolVersion: 0, Token: "bad-a"}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)
	assertPairRejected("tok_guess_2", "10.0.0.11", client2, transport.PairRequest{ProtocolVersion: 0, Token: "bad-b"}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)
	assertPairRejected("tok_evicted", "10.0.0.12", client2, transport.PairRequest{ProtocolVersion: 0, Token: tokFresh}, transport.ErrCodeTokenInvalid, session.ErrTokenInvalid)
}

func TestRevokeAndDisconnectActiveSessionEmitsStopAll(t *testing.T) {
	store, err := session.OpenDeviceStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenDeviceStore: %v", err)
	}
	pm := session.NewPairManager(store, session.PairConfig{})

	hostStatic, _ := transport.GenerateStaticKeypair(nil)
	clientStatic, _ := transport.GenerateStaticKeypair(nil)
	dev, err := store.Add(clientStatic.Public, "Pixel 8")
	if err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	var fakeBE *backend.Fake
	mgr, err := session.NewManager(session.Config{
		BackendFactory: func(string) backend.Backend {
			fakeBE = backend.NewFake("generic", 8)
			return fakeBE
		},
		MaxSlots:        2,
		WatchdogTimeout: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	defer mgr.Close()

	cNC, hNC := dialUnpairedPair(t, hostStatic, clientStatic)
	defer cNC.Close()
	hNC.SetPaired(true)

	// Read SlotAssigned concurrently so net.Pipe doesn't block Attach.
	saDone := make(chan error, 1)
	go func() {
		_, _, err := cNC.ReadControl()
		saDone <- err
	}()

	sess, err := mgr.Attach(hNC, clientStatic.Public, model.ClientCaps{HasVibrator: true}, "")
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := <-saDone; err != nil {
		t.Fatalf("read SlotAssigned: %v", err)
	}

	// Revoke active client -> must remove trust, emit StopAll, reset neutral, and free slot.
	stopAllCh := make(chan transport.ControlMessage, 1)
	go func() {
		mt, m, err := cNC.ReadControl()
		if err == nil && mt == transport.CtrlStopAll {
			stopAllCh <- m
		}
	}()

	ok, err := pm.RevokeAndDisconnect(dev.ID, mgr)
	if err != nil || !ok {
		t.Fatalf("RevokeAndDisconnect: ok=%v err=%v", ok, err)
	}
	if store.IsTrusted(clientStatic.Public) {
		t.Fatal("client still trusted after RevokeAndDisconnect")
	}

	select {
	case <-sess.Done():
	case <-time.After(time.Second):
		t.Fatal("active session did not terminate on revoke")
	}
	select {
	case <-stopAllCh:
	case <-time.After(time.Second):
		t.Fatal("client did not receive StopAll on revoke")
	}

	if mgr.ActiveSessions() != 0 {
		t.Fatalf("ActiveSessions = %d, want 0", mgr.ActiveSessions())
	}
	inputs := fakeBE.Inputs()
	if len(inputs) == 0 || !inputs[len(inputs)-1].IsNeutral() {
		t.Fatalf("backend was not reset to neutral on revoke: %+v", inputs)
	}
}

func TestPairManager_RePairAlreadyTrustedClient(t *testing.T) {
	store, err := session.OpenDeviceStore(filepath.Join(t.TempDir(), "devices.json"))
	if err != nil {
		t.Fatalf("OpenDeviceStore: %v", err)
	}
	pm := session.NewPairManager(store, session.PairConfig{})
	hostStatic, _ := transport.GenerateStaticKeypair(nil)
	clientStatic, _ := transport.GenerateStaticKeypair(nil)

	if _, err := store.Add(clientStatic.Public, "Pixel 6a"); err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	tok, _, err := pm.IssueToken()
	if err != nil {
		t.Fatalf("IssueToken: %v", err)
	}
	cNC, hNC := dialUnpairedPair(t, hostStatic, clientStatic)
	defer cNC.Close()
	defer hNC.Close()
	hNC.SetPaired(true)

	done := make(chan error, 1)
	go func() {
		_, err := pm.HandlePairRequest(hNC, transport.PairRequest{ProtocolVersion: 0, Token: tok}, "10.42.151.1")
		done <- err
	}()

	mt, msg, err := cNC.ReadControl()
	if err != nil {
		t.Fatalf("ReadControl: %v", err)
	}
	if mt != transport.CtrlPairResult {
		t.Fatalf("got ctrl type 0x%02x, want PairResult", mt)
	}
	res, ok := msg.(transport.PairResult)
	if !ok || !res.OK {
		t.Fatalf("got %#v, want PairResult{OK: true}", msg)
	}
	if err := <-done; err != nil {
		t.Fatalf("HandlePairRequest: %v", err)
	}
}
