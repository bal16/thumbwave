package transport_test

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/transport"
)

func TestUDPKeyDerivationAndAEADMatchesT06Vectors(t *testing.T) {
	v := loadJSON[noiseAEADVectors](t, "noise_aead_vectors.json")

	kC2H, kH2C, err := transport.DeriveUDPKeys(mustHex(t, v.UDPMasterSecretHex), mustHex(t, v.HandshakeHashHex))
	if err != nil {
		t.Fatalf("DeriveUDPKeys: %v", err)
	}
	if !bytes.Equal(kC2H[:], mustHex(t, v.KC2HHex)) {
		t.Fatalf("k_c2h got %x, want %s", kC2H, v.KC2HHex)
	}
	if !bytes.Equal(kH2C[:], mustHex(t, v.KH2CHex)) {
		t.Fatalf("k_h2c got %x, want %s", kH2C, v.KH2CHex)
	}

	clientCipher, err := transport.NewUDPCipher(v.SessionID, kC2H, kH2C)
	if err != nil {
		t.Fatalf("NewUDPCipher(client): %v", err)
	}
	hostCipher, err := transport.NewUDPCipher(v.SessionID, kH2C, kC2H)
	if err != nil {
		t.Fatalf("NewUDPCipher(host): %v", err)
	}

	// Client -> Host INPUT_STATE counter=0 matches exact T0.6 wire bytes.
	c2hPT := mustHex(t, v.UDPC2H0PlaintextHex)
	c2hWire, err := clientCipher.Seal(v.UDPC2H0Type, c2hPT)
	if err != nil {
		t.Fatalf("client Seal: %v", err)
	}
	if !bytes.Equal(c2hWire, mustHex(t, v.UDPC2H0WireHex)) {
		t.Fatalf("c2h wire got %x, want %s", c2hWire, v.UDPC2H0WireHex)
	}
	clientAddr := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 10), Port: 50000}
	hdr, gotPT, err := hostCipher.Open(c2hWire, clientAddr)
	if err != nil {
		t.Fatalf("host Open(c2h): %v", err)
	}
	if hdr.Type != v.UDPC2H0Type || hdr.Counter != 0 || hdr.SessionID != v.SessionID || !bytes.Equal(gotPT, c2hPT) {
		t.Fatalf("host Open mismatch: hdr=%+v pt=%x", hdr, gotPT)
	}
	if hostCipher.RemoteAddr().String() != clientAddr.String() {
		t.Fatalf("host RemoteAddr got %v, want %v", hostCipher.RemoteAddr(), clientAddr)
	}

	// Host -> Client RUMBLE counter=0 matches exact T0.6 wire bytes.
	h2cPT := mustHex(t, v.UDPH2C0PlaintextHex)
	h2cWire, err := hostCipher.Seal(v.UDPH2C0Type, h2cPT)
	if err != nil {
		t.Fatalf("host Seal: %v", err)
	}
	if !bytes.Equal(h2cWire, mustHex(t, v.UDPH2C0WireHex)) {
		t.Fatalf("h2c wire got %x, want %s", h2cWire, v.UDPH2C0WireHex)
	}
	hostAddr := &net.UDPAddr{IP: net.IPv4(192, 168, 1, 2), Port: 47801}
	hdr, gotPT, err = clientCipher.Open(h2cWire, hostAddr)
	if err != nil {
		t.Fatalf("client Open(h2c): %v", err)
	}
	if hdr.Type != v.UDPH2C0Type || hdr.Counter != 0 || !bytes.Equal(gotPT, h2cPT) {
		t.Fatalf("client Open mismatch: hdr=%+v pt=%x", hdr, gotPT)
	}
}

func TestUDPCipherRejectsTamperedForgedReplayedWithoutMutation(t *testing.T) {
	v := loadJSON[noiseAEADVectors](t, "noise_aead_vectors.json")
	kC2H, kH2C, err := transport.DeriveUDPKeys(mustHex(t, v.UDPMasterSecretHex), mustHex(t, v.HandshakeHashHex))
	if err != nil {
		t.Fatalf("DeriveUDPKeys: %v", err)
	}

	client, _ := transport.NewUDPCipher(v.SessionID, kC2H, kH2C)
	host, _ := transport.NewUDPCipher(v.SessionID, kH2C, kC2H)
	wrongKeyClient, _ := transport.NewUDPCipher(v.SessionID, kH2C, kC2H) // swapped keys

	goodAddr := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 5), Port: 40001}
	evilAddr := &net.UDPAddr{IP: net.IPv4(10, 0, 0, 99), Port: 6666}

	pt := mustHex(t, v.UDPC2H0PlaintextHex)
	pkt0, err := client.Seal(transport.MsgInputState, pt)
	if err != nil {
		t.Fatalf("Seal(0): %v", err)
	}
	if _, _, err := host.Open(pkt0, goodAddr); err != nil {
		t.Fatalf("Open(0): %v", err)
	}

	// Build valid counter=1 packet.
	pkt1, err := client.Seal(transport.MsgInputState, pt)
	if err != nil {
		t.Fatalf("Seal(1): %v", err)
	}

	// 1) Tampered ciphertext must fail without mutating window or RemoteAddr.
	tamperedCT := append([]byte(nil), pkt1...)
	tamperedCT[transport.HeaderSize] ^= 0xFF
	if _, _, err := host.Open(tamperedCT, evilAddr); err == nil {
		t.Fatal("expected error on tampered ciphertext")
	}

	// 2) Tampered AAD (header byte) must fail without mutating window or RemoteAddr.
	tamperedAAD := append([]byte(nil), pkt1...)
	tamperedAAD[3] = transport.MsgPing
	if _, _, err := host.Open(tamperedAAD, evilAddr); err == nil {
		t.Fatal("expected error on tampered AAD")
	}

	// 3) Wrong key must fail without mutating window or RemoteAddr.
	wrongPkt, _ := wrongKeyClient.Seal(transport.MsgInputState, pt)
	if _, _, err := host.Open(wrongPkt, evilAddr); err == nil {
		t.Fatal("expected error on wrong key")
	}

	// 4) Replay of counter=0 must fail without mutating RemoteAddr.
	if _, _, err := host.Open(pkt0, evilAddr); err == nil {
		t.Fatal("expected error on replayed counter=0")
	}

	// RemoteAddr must still be goodAddr, and the genuine pkt1 must still be accepted!
	if host.RemoteAddr().String() != goodAddr.String() {
		t.Fatalf("RemoteAddr mutated by rejected packets: got %v, want %v", host.RemoteAddr(), goodAddr)
	}
	if _, _, err := host.Open(pkt1, goodAddr); err != nil {
		t.Fatalf("valid pkt1 rejected after failed attempts (window was mutated!): %v", err)
	}

	// 5) Valid AEAD packet with wrong payload length for known type must be rejected without mutating RemoteAddr.
	badLenPkt, err := client.Seal(transport.MsgInputState, pt[:15])
	if err != nil {
		t.Fatalf("Seal(badLen): %v", err)
	}
	if _, _, err := host.Open(badLenPkt, evilAddr); err == nil {
		t.Fatal("expected error on mismatched payload length")
	}
	if host.RemoteAddr().String() != goodAddr.String() {
		t.Fatalf("RemoteAddr mutated by bad-length packet: got %v, want %v", host.RemoteAddr(), goodAddr)
	}
}

func TestReconnectUsesFreshHandshakeKeysSessionIDAndZeroCounter(t *testing.T) {
	hostStatic, _ := transport.GenerateStaticKeypair(nil)
	clientStatic, _ := transport.GenerateStaticKeypair(nil)

	type sessionMaterial struct {
		hash      []byte
		secret    [32]byte
		sessionID uint32
		kC2H      [32]byte
		kH2C      [32]byte
		client    *transport.UDPCipher
		host      *transport.UDPCipher
	}

	establish := func() sessionMaterial {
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
		defer cNC.Close()
		if hNC == nil {
			t.Fatal("AcceptNoise failed")
		}
		defer hNC.Close()

		secret, err := transport.NewUDPMasterSecret(nil)
		if err != nil {
			t.Fatalf("NewUDPMasterSecret: %v", err)
		}
		sid, err := transport.NewUDPSessionID(nil)
		if err != nil || sid == 0 {
			t.Fatalf("NewUDPSessionID: sid=%d err=%v", sid, err)
		}
		kC2H, kH2C, err := transport.DeriveUDPKeys(secret[:], hNC.HandshakeHash())
		if err != nil {
			t.Fatalf("DeriveUDPKeys: %v", err)
		}
		cc, _ := transport.NewUDPCipher(sid, kC2H, kH2C)
		hc, _ := transport.NewUDPCipher(sid, kH2C, kC2H)
		return sessionMaterial{
			hash: hNC.HandshakeHash(), secret: secret, sessionID: sid,
			kC2H: kC2H, kH2C: kH2C, client: cc, host: hc,
		}
	}

	s1 := establish()
	s2 := establish()

	if bytes.Equal(s1.hash, s2.hash) {
		t.Fatal("reconnect produced identical handshake_hash")
	}
	if s1.secret == s2.secret || s1.kC2H == s2.kC2H || s1.kH2C == s2.kH2C {
		t.Fatal("reconnect reused UDP keys")
	}
	if s1.sessionID == s2.sessionID {
		t.Fatal("reconnect reused session_id")
	}

	// Both sessions start at counter 0, and s1 packet is rejected by s2 host.
	ping := transport.EncodePing(transport.PingPacket{Token: 1, TimestampUs: 100})
	p1, err := s1.client.Seal(transport.MsgPing, ping[:])
	if err != nil {
		t.Fatalf("s1 Seal: %v", err)
	}
	p2, err := s2.client.Seal(transport.MsgPing, ping[:])
	if err != nil {
		t.Fatalf("s2 Seal: %v", err)
	}
	hdr2, _, err := s2.host.Open(p2, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1234})
	if err != nil || hdr2.Counter != 0 {
		t.Fatalf("s2 Open: hdr=%+v err=%v (want counter 0)", hdr2, err)
	}
	if _, _, err := s2.host.Open(p1, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 1234}); err == nil {
		t.Fatal("s2 host accepted packet from stale s1 session")
	}
}
