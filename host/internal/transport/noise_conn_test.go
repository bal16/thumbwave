package transport_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/transport"
)

type noiseAEADVectors struct {
	Prologue            string `json:"prologue"`
	HKDFInfoC2H         string `json:"hkdf_info_c2h"`
	HKDFInfoH2C         string `json:"hkdf_info_h2c"`
	HostStaticSeedHex   string `json:"host_static_seed_hex"`
	HostStaticPubHex    string `json:"host_static_pub_hex"`
	ClientStaticSeedHex string `json:"client_static_seed_hex"`
	ClientStaticPubHex  string `json:"client_static_pub_hex"`
	ClientEphRngHex     string `json:"client_eph_rng_hex"`
	HostEphRngHex       string `json:"host_eph_rng_hex"`
	NoiseMsg1Hex        string `json:"noise_msg1_hex"`
	NoiseMsg2Hex        string `json:"noise_msg2_hex"`
	HandshakeHashHex    string `json:"handshake_hash_hex"`
	SessionID           uint32 `json:"session_id"`
	UDPMasterSecretHex  string `json:"udp_master_secret_hex"`
	KC2HHex             string `json:"k_c2h_hex"`
	KH2CHex             string `json:"k_h2c_hex"`
	UDPC2H0Type         uint8  `json:"udp_c2h_0_type"`
	UDPC2H0PlaintextHex string `json:"udp_c2h_0_plaintext_hex"`
	UDPC2H0WireHex      string `json:"udp_c2h_0_wire_hex"`
	UDPH2C0Type         uint8  `json:"udp_h2c_0_type"`
	UDPH2C0PlaintextHex string `json:"udp_h2c_0_plaintext_hex"`
	UDPH2C0WireHex      string `json:"udp_h2c_0_wire_hex"`
}

// recordingConn captures written wire bytes so we can assert exact 2-byte BE Noise handshake frames.
type recordingConn struct {
	net.Conn
	written bytes.Buffer
}

func (r *recordingConn) Write(p []byte) (int, error) {
	r.written.Write(p)
	return r.Conn.Write(p)
}

func TestNoiseIKHandshakeMatchesT06Vectors(t *testing.T) {
	v := loadJSON[noiseAEADVectors](t, "noise_aead_vectors.json")

	hostStatic, err := transport.GenerateStaticKeypair(bytes.NewReader(mustHex(t, v.HostStaticSeedHex)))
	if err != nil {
		t.Fatalf("GenerateStaticKeypair(host): %v", err)
	}
	if !bytes.Equal(hostStatic.Public, mustHex(t, v.HostStaticPubHex)) {
		t.Fatalf("host static pub got %x, want %s", hostStatic.Public, v.HostStaticPubHex)
	}

	clientStatic, err := transport.GenerateStaticKeypair(bytes.NewReader(mustHex(t, v.ClientStaticSeedHex)))
	if err != nil {
		t.Fatalf("GenerateStaticKeypair(client): %v", err)
	}
	if !bytes.Equal(clientStatic.Public, mustHex(t, v.ClientStaticPubHex)) {
		t.Fatalf("client static pub got %x, want %s", clientStatic.Public, v.ClientStaticPubHex)
	}

	rawClient, rawHost := net.Pipe()
	recClient := &recordingConn{Conn: rawClient}
	recHost := &recordingConn{Conn: rawHost}

	type acceptRes struct {
		conn *transport.NoiseConn
		err  error
	}
	hostDone := make(chan acceptRes, 1)
	go func() {
		nc, err := transport.AcceptNoise(recHost, hostStatic, 2*time.Second, bytes.NewReader(mustHex(t, v.HostEphRngHex)))
		hostDone <- acceptRes{nc, err}
	}()

	clientNC, err := transport.DialNoise(recClient, clientStatic, hostStatic.Public, bytes.NewReader(mustHex(t, v.ClientEphRngHex)))
	if err != nil {
		t.Fatalf("DialNoise: %v", err)
	}
	defer clientNC.Close()

	hRes := <-hostDone
	if hRes.err != nil {
		t.Fatalf("AcceptNoise: %v", hRes.err)
	}
	hostNC := hRes.conn
	defer hostNC.Close()

	// Verify exact 2-byte BE length-prefixed handshake frames match T0.6 vectors.
	wantMsg1 := mustHex(t, v.NoiseMsg1Hex)
	wantMsg1Wire := binary.BigEndian.AppendUint16(nil, uint16(len(wantMsg1)))
	wantMsg1Wire = append(wantMsg1Wire, wantMsg1...)
	if !bytes.Equal(recClient.written.Bytes(), wantMsg1Wire) {
		t.Fatalf("msg1 wire mismatch:\n got %x\nwant %x", recClient.written.Bytes(), wantMsg1Wire)
	}

	wantMsg2 := mustHex(t, v.NoiseMsg2Hex)
	wantMsg2Wire := binary.BigEndian.AppendUint16(nil, uint16(len(wantMsg2)))
	wantMsg2Wire = append(wantMsg2Wire, wantMsg2...)
	if !bytes.Equal(recHost.written.Bytes(), wantMsg2Wire) {
		t.Fatalf("msg2 wire mismatch:\n got %x\nwant %x", recHost.written.Bytes(), wantMsg2Wire)
	}

	wantHash := mustHex(t, v.HandshakeHashHex)
	if !bytes.Equal(hostNC.HandshakeHash(), wantHash) || !bytes.Equal(clientNC.HandshakeHash(), wantHash) {
		t.Fatalf("handshake hash mismatch: host=%x client=%x want=%x", hostNC.HandshakeHash(), clientNC.HandshakeHash(), wantHash)
	}
	if !bytes.Equal(hostNC.PeerStatic(), clientStatic.Public) {
		t.Fatalf("host PeerStatic got %x, want %x", hostNC.PeerStatic(), clientStatic.Public)
	}

	// Verify encrypted bidirectional control message round-trip.
	hostNC.SetPaired(true)
	errCh := make(chan error, 1)
	go func() {
		errCh <- clientNC.WriteControl(transport.PairRequest{ProtocolVersion: 0, Token: "tok123"})
	}()
	msgType, msg, err := hostNC.ReadControl()
	if err != nil {
		t.Fatalf("host ReadControl: %v", err)
	}
	if err := <-errCh; err != nil {
		t.Fatalf("client WriteControl: %v", err)
	}
	if msgType != transport.CtrlPairRequest {
		t.Fatalf("got type 0x%02x, want PairRequest", msgType)
	}
	if pr, ok := msg.(transport.PairRequest); !ok || pr.Token != "tok123" {
		t.Fatalf("got %#v, want PairRequest{Token: tok123}", msg)
	}
}

func TestNoiseUnpairedIdleTimeoutAndInvalidControlClose(t *testing.T) {
	if transport.UnpairedIdleTimeout != 5*time.Second {
		t.Fatalf("UnpairedIdleTimeout = %v, want 5s", transport.UnpairedIdleTimeout)
	}

	hostStatic, _ := transport.GenerateStaticKeypair(nil)
	clientStatic, _ := transport.GenerateStaticKeypair(nil)

	t.Run("unpaired_idle_timeout", func(t *testing.T) {
		cConn, hConn := net.Pipe()
		defer cConn.Close()
		done := make(chan error, 1)
		go func() {
			nc, err := transport.AcceptNoise(hConn, hostStatic, 50*time.Millisecond, nil)
			if err != nil {
				done <- err
				return
			}
			defer nc.Close()
			_, _, err = nc.ReadControl()
			done <- err
		}()
		clientNC, err := transport.DialNoise(cConn, clientStatic, hostStatic.Public, nil)
		if err != nil {
			t.Fatalf("DialNoise: %v", err)
		}
		defer clientNC.Close()

		// Client stays silent; host unpaired ReadControl must time out.
		err = <-done
		var netErr net.Error
		if !errors.As(err, &netErr) || !netErr.Timeout() {
			t.Fatalf("expected timeout error on silent unpaired peer, got %v", err)
		}
	})

	t.Run("unpaired_invalid_control_closes_immediately", func(t *testing.T) {
		cConn, hConn := net.Pipe()
		defer cConn.Close()
		hostErr := make(chan error, 1)
		go func() {
			nc, err := transport.AcceptNoise(hConn, hostStatic, 2*time.Second, nil)
			if err != nil {
				hostErr <- err
				return
			}
			// Unpaired by default; invalid control message must return error AND close conn.
			_, _, err = nc.ReadControl()
			hostErr <- err
		}()

		clientNC, err := transport.DialNoise(cConn, clientStatic, hostStatic.Public, nil)
		if err != nil {
			t.Fatalf("DialNoise: %v", err)
		}
		defer clientNC.Close()

		// Send malformed JSON control payload via raw encrypted frame.
		if err := clientNC.WriteRaw([]byte{transport.CtrlPairRequest, '{'}); err != nil {
			t.Fatalf("WriteRaw: %v", err)
		}

		if err := <-hostErr; err == nil {
			t.Fatal("expected error for malformed control message")
		}
		// Host must have closed TCP immediately so client read fails promptly.
		_ = cConn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		if _, _, err := clientNC.ReadControl(); err == nil {
			t.Fatal("expected client read to fail after host closed unpaired connection")
		}
	})

	t.Run("unpaired_non_pair_request_closes_immediately", func(t *testing.T) {
		cConn, hConn := net.Pipe()
		defer cConn.Close()
		hostErr := make(chan error, 1)
		go func() {
			nc, err := transport.AcceptNoise(hConn, hostStatic, 2*time.Second, nil)
			if err != nil {
				hostErr <- err
				return
			}
			_, _, err = nc.ReadControl()
			hostErr <- err
		}()

		clientNC, err := transport.DialNoise(cConn, clientStatic, hostStatic.Public, nil)
		if err != nil {
			t.Fatalf("DialNoise: %v", err)
		}
		defer clientNC.Close()

		if err := clientNC.WriteControl(transport.SetMode{Mode: "generic"}); err != nil {
			t.Fatalf("WriteControl: %v", err)
		}
		// Host replies with Error(not_paired) before closing TCP (PROTOCOL.md §4.2).
		_ = cConn.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		gotType, gotMsg, err := clientNC.ReadControl()
		if err != nil {
			t.Fatalf("expected Error(not_paired) before close, got read err: %v", err)
		}
		ctrlErr, ok := gotMsg.(transport.ControlError)
		if !ok || gotType != transport.CtrlError || ctrlErr.Code != transport.ErrCodeNotPaired {
			t.Fatalf("got (0x%02x, %#v), want ControlError(not_paired)", gotType, gotMsg)
		}
		if err := <-hostErr; !errors.Is(err, transport.ErrUnexpectedUnpairedMsg) {
			t.Fatalf("got %v, want ErrUnexpectedUnpairedMsg", err)
		}
		if _, _, err := clientNC.ReadControl(); err == nil {
			t.Fatal("expected subsequent client read to fail after host closed unpaired connection")
		}
	})
}
