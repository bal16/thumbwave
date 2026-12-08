// PROTOTYPE: Phase 0 T0.6 throwaway spike — Noise_IK + HKDF-SHA256 + UDP ChaCha20-Poly1305.
// Throwaway code under spikes/ only; never import from host/ or android/.
package main

import (
	"bytes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/flynn/noise"
	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	noisePrologue = "thumbwave-v0"
	hkdfInfoC2H   = "thumbwave-udp-c2h-v0"
	hkdfInfoH2C   = "thumbwave-udp-h2c-v0"

	udpMagic0   = 'T' // 0x54
	udpMagic1   = 'W' // 0x57
	udpVersion  = 0
	udpHdrLen   = 16
	udpTagLen   = 16
	replayWinSz = 128

	ctrlMsgClientHello  = 0x01
	ctrlMsgSlotAssigned = 0x05

	udpTypeInputState = 0x01
	udpTypeRumble     = 0x10
)

type clientHelloMsg struct {
	Version int    `json:"version"`
	Device  string `json:"device"`
}

type slotAssignedMsg struct {
	SlotIndex       int    `json:"slot_index"`
	ActiveMode      string `json:"active_mode"`
	SessionID       uint32 `json:"session_id"`
	UDPMasterSecret string `json:"udp_master_secret"` // hex-encoded 32-byte fallback secret
	UDPPort         int    `json:"udp_port"`
}

// replayWindow is a minimal 128-packet sliding anti-replay window.
type replayWindow struct {
	initialized bool
	maxCounter  uint64
	bitmapLo    uint64 // bits 0..63  (offsets 0..63 below maxCounter)
	bitmapHi    uint64 // bits 64..127 (offsets 64..127 below maxCounter)
}

func (w *replayWindow) checkReadOnly(counter uint64) bool {
	if !w.initialized {
		return true
	}
	if counter > w.maxCounter {
		return true
	}
	diff := w.maxCounter - counter
	if diff >= replayWinSz {
		return false
	}
	if diff < 64 {
		return (w.bitmapLo & (1 << diff)) == 0
	}
	return (w.bitmapHi & (1 << (diff - 64))) == 0
}

func (w *replayWindow) accept(counter uint64) {
	if !w.initialized {
		w.initialized = true
		w.maxCounter = counter
		w.bitmapLo = 1
		w.bitmapHi = 0
		return
	}
	if counter > w.maxCounter {
		shift := counter - w.maxCounter
		if shift >= replayWinSz {
			w.bitmapLo = 1
			w.bitmapHi = 0
		} else if shift >= 64 {
			w.bitmapHi = w.bitmapLo << (shift - 64)
			w.bitmapLo = 1
		} else {
			w.bitmapHi = (w.bitmapHi << shift) | (w.bitmapLo >> (64 - shift))
			w.bitmapLo = (w.bitmapLo << shift) | 1
		}
		w.maxCounter = counter
		return
	}
	diff := w.maxCounter - counter
	if diff < 64 {
		w.bitmapLo |= 1 << diff
	} else if diff < replayWinSz {
		w.bitmapHi |= 1 << (diff - 64)
	}
}

func writeFrame(w io.Writer, payload []byte) error {
	if len(payload) > noise.MaxMsgLen {
		return fmt.Errorf("frame too large: %d", len(payload))
	}
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], uint16(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readFrame(r io.Reader) ([]byte, error) {
	var hdr [2]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := int(binary.BigEndian.Uint16(hdr[:]))
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	return buf, nil
}

func deriveUDPKeys(masterSecret, handshakeHash []byte) (kC2H, kH2C [32]byte, err error) {
	r1 := hkdf.New(sha256.New, masterSecret, handshakeHash, []byte(hkdfInfoC2H))
	if _, err = io.ReadFull(r1, kC2H[:]); err != nil {
		return kC2H, kH2C, fmt.Errorf("derive k_c2h: %w", err)
	}
	r2 := hkdf.New(sha256.New, masterSecret, handshakeHash, []byte(hkdfInfoH2C))
	if _, err = io.ReadFull(r2, kH2C[:]); err != nil {
		return kC2H, kH2C, fmt.Errorf("derive k_h2c: %w", err)
	}
	return kC2H, kH2C, nil
}

func sealUDP(aead cipher.AEAD, msgType byte, sessionID uint32, counter uint64, plaintext []byte) []byte {
	pkt := make([]byte, udpHdrLen, udpHdrLen+len(plaintext)+udpTagLen)
	pkt[0] = udpMagic0
	pkt[1] = udpMagic1
	pkt[2] = udpVersion
	pkt[3] = msgType
	binary.LittleEndian.PutUint32(pkt[4:8], sessionID)
	binary.LittleEndian.PutUint64(pkt[8:16], counter)

	var nonce [chacha20poly1305.NonceSize]byte
	binary.LittleEndian.PutUint64(nonce[4:12], counter)

	return aead.Seal(pkt, nonce[:], plaintext, pkt[:udpHdrLen])
}

func openUDP(aead cipher.AEAD, expectedSessionID uint32, expectedLen int, win *replayWindow, pkt []byte) (byte, uint64, []byte, error) {
	if len(pkt) < udpHdrLen+udpTagLen {
		return 0, 0, nil, errors.New("packet too short")
	}
	if pkt[0] != udpMagic0 || pkt[1] != udpMagic1 {
		return 0, 0, nil, errors.New("bad magic")
	}
	if pkt[2] != udpVersion {
		return 0, 0, nil, fmt.Errorf("unsupported version: %d", pkt[2])
	}
	msgType := pkt[3]
	sessionID := binary.LittleEndian.Uint32(pkt[4:8])
	counter := binary.LittleEndian.Uint64(pkt[8:16])

	// Step 1: check session_id and anti-replay window read-only.
	if sessionID == 0 || sessionID != expectedSessionID {
		return 0, 0, nil, fmt.Errorf("unknown session_id: 0x%08x", sessionID)
	}
	if !win.checkReadOnly(counter) {
		return 0, 0, nil, fmt.Errorf("replayed or stale counter: %d", counter)
	}

	// Step 2: AEAD decrypt & authenticate (AAD = 16-byte header).
	var nonce [chacha20poly1305.NonceSize]byte
	binary.LittleEndian.PutUint64(nonce[4:12], counter)
	pt, err := aead.Open(nil, nonce[:], pkt[udpHdrLen:], pkt[:udpHdrLen])
	if err != nil {
		return 0, 0, nil, fmt.Errorf("aead open failed: %w", err)
	}

	// Step 3: advance anti-replay window only after authentication succeeds.
	win.accept(counter)

	// Step 4: validate decrypted payload length.
	if expectedLen >= 0 && len(pt) != expectedLen {
		return 0, 0, nil, fmt.Errorf("unexpected payload len %d (want %d)", len(pt), expectedLen)
	}
	return msgType, counter, pt, nil
}

func mustFixedBytes(seed byte, n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = seed + byte(i)
	}
	return b
}

func main() {
	fixedVectors := flag.Bool("fixed-vectors", true, "use deterministic keys/secrets for cross-language test vectors")
	serve := flag.Bool("serve", false, "run live TCP+UDP interop server for Android client")
	tcpAddr := flag.String("tcp", ":47800", "TCP listen address in -serve mode")
	udpAddr := flag.String("udp", ":47801", "UDP listen address in -serve mode")
	flag.Parse()

	if *serve {
		if err := runServer(*fixedVectors, *tcpAddr, *udpAddr); err != nil {
			fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("PASS: live Go<->Android Noise_IK + UDP ChaCha20-Poly1305 round-trip succeeded")
		return
	}

	if err := run(*fixedVectors); err != nil {
		fmt.Fprintf(os.Stderr, "FAIL: %v\n", err)
		os.Exit(1)
	}
	fmt.Println("PASS: all Noise_IK + HKDF-SHA256 + UDP ChaCha20-Poly1305 checks succeeded")
}

func runServer(fixed bool, tcpListen, udpListen string) error {
	cs := noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)

	var (
		hostStatic      noise.DHKey
		hostEphRng      io.Reader
		udpMasterSecret []byte
		sessionID       uint32
		err             error
	)
	if fixed {
		hostStatic, err = cs.GenerateKeypair(bytes.NewReader(mustFixedBytes(0x10, 32)))
		if err != nil {
			return fmt.Errorf("generate fixed host static keypair: %w", err)
		}
		hostEphRng = bytes.NewReader(mustFixedBytes(0x70, 32))
		udpMasterSecret = mustFixedBytes(0x90, 32)
		sessionID = 0x11223344
	} else {
		hostStatic, err = cs.GenerateKeypair(rand.Reader)
		if err != nil {
			return fmt.Errorf("generate host static keypair: %w", err)
		}
		hostEphRng = rand.Reader
		udpMasterSecret = make([]byte, 32)
		if _, err = io.ReadFull(rand.Reader, udpMasterSecret); err != nil {
			return fmt.Errorf("read udp_master_secret: %w", err)
		}
		var sid [4]byte
		for sessionID == 0 {
			if _, err = io.ReadFull(rand.Reader, sid[:]); err != nil {
				return fmt.Errorf("read session_id: %w", err)
			}
			sessionID = binary.LittleEndian.Uint32(sid[:])
		}
	}

	uAddr, err := net.ResolveUDPAddr("udp4", udpListen)
	if err != nil {
		return fmt.Errorf("resolve udp: %w", err)
	}
	hostUDP, err := net.ListenUDP("udp4", uAddr)
	if err != nil {
		return fmt.Errorf("listen udp: %w", err)
	}
	defer hostUDP.Close()
	hostUDPPort := hostUDP.LocalAddr().(*net.UDPAddr).Port

	ln, err := net.Listen("tcp4", tcpListen)
	if err != nil {
		return fmt.Errorf("listen tcp: %w", err)
	}
	defer ln.Close()

	fmt.Printf("READY tcp=%s udp=%d host_pk=%x\n", ln.Addr().String(), hostUDPPort, hostStatic.Public)

	conn, err := ln.Accept()
	if err != nil {
		return fmt.Errorf("accept tcp: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))

	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   cs,
		Random:        hostEphRng,
		Pattern:       noise.HandshakeIK,
		Initiator:     false,
		Prologue:      []byte(noisePrologue),
		StaticKeypair: hostStatic,
	})
	if err != nil {
		return fmt.Errorf("new handshake: %w", err)
	}

	msg1, err := readFrame(conn)
	if err != nil {
		return fmt.Errorf("read msg1: %w", err)
	}
	payload1, _, _, err := hs.ReadMessage(nil, msg1)
	if err != nil {
		return fmt.Errorf("ReadMessage(1): %w", err)
	}
	if len(payload1) != 0 {
		return fmt.Errorf("expected empty msg1 payload, got %d bytes", len(payload1))
	}

	msg2, csRecv, csSend, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return fmt.Errorf("WriteMessage(2): %w", err)
	}
	if err := writeFrame(conn, msg2); err != nil {
		return fmt.Errorf("write msg2: %w", err)
	}
	handshakeHash := append([]byte(nil), hs.ChannelBinding()...)
	fmt.Printf("HANDSHAKE peer=%s client_pk=%x hash=%x\n", conn.RemoteAddr(), hs.PeerStatic(), handshakeHash)

	ctHello, err := readFrame(conn)
	if err != nil {
		return fmt.Errorf("read ClientHello: %w", err)
	}
	ptHello, err := csRecv.Decrypt(nil, nil, ctHello)
	if err != nil {
		return fmt.Errorf("decrypt ClientHello: %w", err)
	}
	if len(ptHello) < 1 || ptHello[0] != ctrlMsgClientHello {
		return fmt.Errorf("unexpected control msg type: %x", ptHello)
	}
	fmt.Printf("TCP_RX ClientHello=%s\n", string(ptHello[1:]))

	kC2H, kH2C, err := deriveUDPKeys(udpMasterSecret, handshakeHash)
	if err != nil {
		return fmt.Errorf("derive UDP keys: %w", err)
	}

	saJSON, err := json.Marshal(slotAssignedMsg{
		SlotIndex:       0,
		ActiveMode:      "xbox360",
		SessionID:       sessionID,
		UDPMasterSecret: hex.EncodeToString(udpMasterSecret),
		UDPPort:         hostUDPPort,
	})
	if err != nil {
		return fmt.Errorf("marshal SlotAssigned: %w", err)
	}
	saCT, err := csSend.Encrypt(nil, nil, append([]byte{ctrlMsgSlotAssigned}, saJSON...))
	if err != nil {
		return fmt.Errorf("encrypt SlotAssigned: %w", err)
	}
	if err := writeFrame(conn, saCT); err != nil {
		return fmt.Errorf("write SlotAssigned: %w", err)
	}

	aeadC2H, err := chacha20poly1305.New(kC2H[:])
	if err != nil {
		return fmt.Errorf("init c2h AEAD: %w", err)
	}
	aeadH2C, err := chacha20poly1305.New(kH2C[:])
	if err != nil {
		return fmt.Errorf("init h2c AEAD: %w", err)
	}

	hostWin := &replayWindow{}
	buf := make([]byte, 512)
	_ = hostUDP.SetReadDeadline(time.Now().Add(15 * time.Second))
	n, clientAddr, err := hostUDP.ReadFromUDP(buf)
	if err != nil {
		return fmt.Errorf("udp read: %w", err)
	}
	gotType, gotCounter, gotPT, err := openUDP(aeadC2H, sessionID, 16, hostWin, buf[:n])
	if err != nil {
		return fmt.Errorf("openUDP(c2h): %w", err)
	}
	if gotType != udpTypeInputState {
		return fmt.Errorf("unexpected udp msg type: 0x%02x", gotType)
	}
	fmt.Printf("UDP_RX from=%s counter=%d payload=%x\n", clientAddr, gotCounter, gotPT)

	rumblePayload := []byte{
		0x01, 0x00, // rumble_seq = 1
		0x07, 0x00, // effect_id = 7
		0x01,       // op = play
		0xff, 0xff, // strong = 65535
		0x00, 0x80, // weak = 32768
		0xf4, 0x01, // duration_ms = 500
		0x00, 0x00, // delay_ms = 0
	}
	h2cPkt := sealUDP(aeadH2C, udpTypeRumble, sessionID, 0, rumblePayload)
	if _, err := hostUDP.WriteToUDP(h2cPkt, clientAddr); err != nil {
		return fmt.Errorf("udp write: %w", err)
	}
	fmt.Printf("UDP_TX to=%s type=0x%02x bytes=%d\n", clientAddr, udpTypeRumble, len(h2cPkt))
	return nil
}

func run(fixed bool) error {
	cs := noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)

	var (
		hostStatic, clientStatic noise.DHKey
		clientEphRng, hostEphRng io.Reader
		udpMasterSecret          []byte
		sessionID                uint32
		err                      error
	)

	if fixed {
		hostStatic, err = cs.GenerateKeypair(bytes.NewReader(mustFixedBytes(0x10, 32)))
		if err != nil {
			return err
		}
		clientStatic, err = cs.GenerateKeypair(bytes.NewReader(mustFixedBytes(0x30, 32)))
		if err != nil {
			return err
		}
		clientEphRng = bytes.NewReader(mustFixedBytes(0x50, 32))
		hostEphRng = bytes.NewReader(mustFixedBytes(0x70, 32))
		udpMasterSecret = mustFixedBytes(0x90, 32)
		sessionID = 0x11223344
	} else {
		hostStatic, err = cs.GenerateKeypair(rand.Reader)
		if err != nil {
			return err
		}
		clientStatic, err = cs.GenerateKeypair(rand.Reader)
		if err != nil {
			return err
		}
		clientEphRng = rand.Reader
		hostEphRng = rand.Reader
		udpMasterSecret = make([]byte, 32)
		if _, err = io.ReadFull(rand.Reader, udpMasterSecret); err != nil {
			return err
		}
		var sid [4]byte
		for sessionID == 0 {
			if _, err = io.ReadFull(rand.Reader, sid[:]); err != nil {
				return err
			}
			sessionID = binary.LittleEndian.Uint32(sid[:])
		}
	}

	// Open loopback UDP sockets for host and client.
	hostUDP, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		return fmt.Errorf("listen host udp: %w", err)
	}
	defer hostUDP.Close()
	hostUDPPort := hostUDP.LocalAddr().(*net.UDPAddr).Port

	clientUDP, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		return fmt.Errorf("listen client udp: %w", err)
	}
	defer clientUDP.Close()

	// Open loopback TCP listener for host Noise_IK control channel.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen tcp: %w", err)
	}
	defer ln.Close()

	type hostResult struct {
		handshakeHash []byte
		peerStatic    []byte
		hostEph       noise.DHKey
		msg1Wire      []byte
		msg2Wire      []byte
		kC2H, kH2C    [32]byte
		err           error
	}
	hostCh := make(chan hostResult, 1)

	// Host goroutine: Noise_IK responder + TCP transport + UDP receiver/sender.
	go func() {
		var res hostResult
		defer func() { hostCh <- res }()

		conn, err := ln.Accept()
		if err != nil {
			res.err = fmt.Errorf("host accept: %w", err)
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

		hs, err := noise.NewHandshakeState(noise.Config{
			CipherSuite:   cs,
			Random:        hostEphRng,
			Pattern:       noise.HandshakeIK,
			Initiator:     false,
			Prologue:      []byte(noisePrologue),
			StaticKeypair: hostStatic,
		})
		if err != nil {
			res.err = fmt.Errorf("host new handshake: %w", err)
			return
		}

		// <- e, es, s, ss (empty payload)
		msg1, err := readFrame(conn)
		if err != nil {
			res.err = fmt.Errorf("host read msg1: %w", err)
			return
		}
		res.msg1Wire = msg1
		payload1, _, _, err := hs.ReadMessage(nil, msg1)
		if err != nil {
			res.err = fmt.Errorf("host ReadMessage(1): %w", err)
			return
		}
		if len(payload1) != 0 {
			res.err = fmt.Errorf("host expected empty msg1 payload, got %d bytes", len(payload1))
			return
		}
		res.peerStatic = append([]byte(nil), hs.PeerStatic()...)

		// -> e, ee, se (empty payload); Split returns (cs1=c2h, cs2=h2c).
		msg2, csRecv, csSend, err := hs.WriteMessage(nil, nil)
		if err != nil {
			res.err = fmt.Errorf("host WriteMessage(2): %w", err)
			return
		}
		res.msg2Wire = msg2
		res.hostEph = hs.LocalEphemeral()
		if err := writeFrame(conn, msg2); err != nil {
			res.err = fmt.Errorf("host write msg2: %w", err)
			return
		}
		res.handshakeHash = append([]byte(nil), hs.ChannelBinding()...)

		// Receive encrypted ClientHello (client -> host uses csRecv = cs1).
		ctHello, err := readFrame(conn)
		if err != nil {
			res.err = fmt.Errorf("host read ClientHello: %w", err)
			return
		}
		ptHello, err := csRecv.Decrypt(nil, nil, ctHello)
		if err != nil {
			res.err = fmt.Errorf("host decrypt ClientHello: %w", err)
			return
		}
		if len(ptHello) < 1 || ptHello[0] != ctrlMsgClientHello {
			res.err = fmt.Errorf("host unexpected control msg type: %x", ptHello)
			return
		}

		// Derive directional UDP keys using fallback udp_master_secret + handshake_hash.
		res.kC2H, res.kH2C, err = deriveUDPKeys(udpMasterSecret, res.handshakeHash)
		if err != nil {
			res.err = err
			return
		}

		// Send encrypted SlotAssigned carrying session_id and fallback udp_master_secret.
		saJSON, err := json.Marshal(slotAssignedMsg{
			SlotIndex:       0,
			ActiveMode:      "xbox360",
			SessionID:       sessionID,
			UDPMasterSecret: hex.EncodeToString(udpMasterSecret),
			UDPPort:         hostUDPPort,
		})
		if err != nil {
			res.err = err
			return
		}
		saPlain := append([]byte{ctrlMsgSlotAssigned}, saJSON...)
		saCT, err := csSend.Encrypt(nil, nil, saPlain)
		if err != nil {
			res.err = fmt.Errorf("host encrypt SlotAssigned: %w", err)
			return
		}
		if err := writeFrame(conn, saCT); err != nil {
			res.err = fmt.Errorf("host write SlotAssigned: %w", err)
			return
		}
	}()

	// Client side: dial TCP and run Noise_IK initiator.
	conn, err := net.DialTimeout("tcp4", ln.Addr().String(), 2*time.Second)
	if err != nil {
		return fmt.Errorf("client dial: %w", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	clientHS, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   cs,
		Random:        clientEphRng,
		Pattern:       noise.HandshakeIK,
		Initiator:     true,
		Prologue:      []byte(noisePrologue),
		StaticKeypair: clientStatic,
		PeerStatic:    hostStatic.Public,
	})
	if err != nil {
		return fmt.Errorf("client new handshake: %w", err)
	}

	// -> e, es, s, ss (empty payload)
	msg1, _, _, err := clientHS.WriteMessage(nil, nil)
	if err != nil {
		return fmt.Errorf("client WriteMessage(1): %w", err)
	}
	if err := writeFrame(conn, msg1); err != nil {
		return fmt.Errorf("client write msg1: %w", err)
	}

	// <- e, ee, se (empty payload); Split returns (cs1=c2h, cs2=h2c).
	msg2, err := readFrame(conn)
	if err != nil {
		return fmt.Errorf("client read msg2: %w", err)
	}
	payload2, csSend, csRecv, err := clientHS.ReadMessage(nil, msg2)
	if err != nil {
		return fmt.Errorf("client ReadMessage(2): %w", err)
	}
	if len(payload2) != 0 {
		return fmt.Errorf("client expected empty msg2 payload, got %d bytes", len(payload2))
	}
	clientHash := append([]byte(nil), clientHS.ChannelBinding()...)
	clientEph := clientHS.LocalEphemeral()

	// Send encrypted ClientHello.
	helloJSON, err := json.Marshal(clientHelloMsg{Version: 0, Device: "t06-spike-client"})
	if err != nil {
		return err
	}
	helloCT, err := csSend.Encrypt(nil, nil, append([]byte{ctrlMsgClientHello}, helloJSON...))
	if err != nil {
		return fmt.Errorf("client encrypt ClientHello: %w", err)
	}
	if err := writeFrame(conn, helloCT); err != nil {
		return fmt.Errorf("client write ClientHello: %w", err)
	}

	// Receive encrypted SlotAssigned.
	saCT, err := readFrame(conn)
	if err != nil {
		return fmt.Errorf("client read SlotAssigned: %w", err)
	}
	saPlain, err := csRecv.Decrypt(nil, nil, saCT)
	if err != nil {
		return fmt.Errorf("client decrypt SlotAssigned: %w", err)
	}
	if len(saPlain) < 1 || saPlain[0] != ctrlMsgSlotAssigned {
		return fmt.Errorf("client unexpected control msg type: %x", saPlain)
	}
	var sa slotAssignedMsg
	if err := json.Unmarshal(saPlain[1:], &sa); err != nil {
		return fmt.Errorf("client parse SlotAssigned: %w", err)
	}
	recvMasterSecret, err := hex.DecodeString(sa.UDPMasterSecret)
	if err != nil {
		return fmt.Errorf("client decode udp_master_secret: %w", err)
	}

	hRes := <-hostCh
	if hRes.err != nil {
		return hRes.err
	}

	// Verify Noise handshake invariants.
	if !bytes.Equal(hRes.peerStatic, clientStatic.Public) {
		return errors.New("host PeerStatic mismatch")
	}
	if !bytes.Equal(hRes.handshakeHash, clientHash) {
		return errors.New("handshake_hash mismatch between host and client")
	}

	clientKC2H, clientKH2C, err := deriveUDPKeys(recvMasterSecret, clientHash)
	if err != nil {
		return err
	}
	if clientKC2H != hRes.kC2H || clientKH2C != hRes.kH2C {
		return errors.New("derived UDP keys mismatch between host and client")
	}

	// Bidirectional loopback UDP ChaCha20-Poly1305 exchange.
	aeadC2H, err := chacha20poly1305.New(clientKC2H[:])
	if err != nil {
		return err
	}
	aeadH2C, err := chacha20poly1305.New(clientKH2C[:])
	if err != nil {
		return err
	}

	hostWin := &replayWindow{}
	clientWin := &replayWindow{}

	// 1) Client -> Host INPUT_STATE (16 bytes), counter = 0.
	inputPayload := []byte{
		0x01, 0x00, // seq = 1
		0x01, 0x00, 0x00, 0x00, // buttons = A
		0x00, 0x40, 0x00, 0xc0, // lx=16384, ly=-16384
		0x00, 0x00, 0x00, 0x00, // rx=0, ry=0
		0x80, 0xff, // lt=128, rt=255
	}
	c2hPkt := sealUDP(aeadC2H, udpTypeInputState, sa.SessionID, 0, inputPayload)
	if _, err := clientUDP.WriteToUDP(c2hPkt, &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: sa.UDPPort}); err != nil {
		return fmt.Errorf("client udp write: %w", err)
	}

	buf := make([]byte, 512)
	_ = hostUDP.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, clientAddr, err := hostUDP.ReadFromUDP(buf)
	if err != nil {
		return fmt.Errorf("host udp read: %w", err)
	}
	gotType, gotCounter, gotPT, err := openUDP(aeadC2H, sa.SessionID, len(inputPayload), hostWin, buf[:n])
	if err != nil {
		return fmt.Errorf("host openUDP(c2h): %w", err)
	}
	if gotType != udpTypeInputState || gotCounter != 0 || !bytes.Equal(gotPT, inputPayload) {
		return errors.New("host decoded c2h payload mismatch")
	}

	// 2) Host -> Client RUMBLE (13 bytes), counter = 0.
	rumblePayload := []byte{
		0x01, 0x00, // rumble_seq = 1
		0x07, 0x00, // effect_id = 7
		0x01,       // op = play
		0xff, 0xff, // strong = 65535
		0x00, 0x80, // weak = 32768
		0xf4, 0x01, // duration_ms = 500
		0x00, 0x00, // delay_ms = 0
	}
	h2cPkt := sealUDP(aeadH2C, udpTypeRumble, sa.SessionID, 0, rumblePayload)
	if _, err := hostUDP.WriteToUDP(h2cPkt, clientAddr); err != nil {
		return fmt.Errorf("host udp write: %w", err)
	}

	_ = clientUDP.SetReadDeadline(time.Now().Add(2 * time.Second))
	n, _, err = clientUDP.ReadFromUDP(buf)
	if err != nil {
		return fmt.Errorf("client udp read: %w", err)
	}
	gotType, gotCounter, gotPT, err = openUDP(aeadH2C, sa.SessionID, len(rumblePayload), clientWin, buf[:n])
	if err != nil {
		return fmt.Errorf("client openUDP(h2c): %w", err)
	}
	if gotType != udpTypeRumble || gotCounter != 0 || !bytes.Equal(gotPT, rumblePayload) {
		return errors.New("client decoded h2c payload mismatch")
	}

	// 3) Negative checks: tampered ciphertext, tampered AAD header, replay, wrong key.
	c2hCounter1 := sealUDP(aeadC2H, udpTypeInputState, sa.SessionID, 1, inputPayload)

	tamperedCT := append([]byte(nil), c2hCounter1...)
	tamperedCT[udpHdrLen] ^= 0x01
	if _, _, _, err := openUDP(aeadC2H, sa.SessionID, len(inputPayload), hostWin, tamperedCT); err == nil {
		return errors.New("tampered ciphertext unexpectedly accepted")
	}

	tamperedAAD := append([]byte(nil), c2hCounter1...)
	tamperedAAD[3] ^= 0x01 // flip msg_type in AAD header
	if _, _, _, err := openUDP(aeadC2H, sa.SessionID, len(inputPayload), hostWin, tamperedAAD); err == nil {
		return errors.New("tampered AAD header unexpectedly accepted")
	}

	// Verify counter=1 was NOT consumed by the failed tampered packets above.
	if _, _, _, err := openUDP(aeadC2H, sa.SessionID, len(inputPayload), hostWin, c2hCounter1); err != nil {
		return fmt.Errorf("valid counter=1 rejected after tampered attempts (window mutated early!): %w", err)
	}

	// Replay of counter=0 must be rejected.
	if _, _, _, err := openUDP(aeadC2H, sa.SessionID, len(inputPayload), hostWin, c2hPkt); err == nil {
		return errors.New("replayed counter=0 unexpectedly accepted")
	}

	// Wrong directional key (h2c key on c2h packet) must fail.
	c2hCounter2 := sealUDP(aeadC2H, udpTypeInputState, sa.SessionID, 2, inputPayload)
	if _, _, _, err := openUDP(aeadH2C, sa.SessionID, len(inputPayload), hostWin, c2hCounter2); err == nil {
		return errors.New("wrong directional key unexpectedly accepted")
	}

	// Print vectors for cross-language verification (Kotlin java-noise).
	fmt.Printf("=== T0.6 Spike Vectors (fixed=%v) ===\n", fixed)
	fmt.Printf("prologue          = %q\n", noisePrologue)
	fmt.Printf("host_static_priv  = %x\n", hostStatic.Private)
	fmt.Printf("host_static_pub   = %x\n", hostStatic.Public)
	fmt.Printf("client_static_priv= %x\n", clientStatic.Private)
	fmt.Printf("client_static_pub = %x\n", clientStatic.Public)
	fmt.Printf("client_eph_priv   = %x\n", clientEph.Private)
	fmt.Printf("client_eph_pub    = %x\n", clientEph.Public)
	fmt.Printf("host_eph_priv     = %x\n", hRes.hostEph.Private)
	fmt.Printf("host_eph_pub      = %x\n", hRes.hostEph.Public)
	fmt.Printf("noise_msg1 (%dB)  = %x\n", len(hRes.msg1Wire), hRes.msg1Wire)
	fmt.Printf("noise_msg2 (%dB)  = %x\n", len(hRes.msg2Wire), hRes.msg2Wire)
	fmt.Printf("handshake_hash    = %x\n", clientHash)
	fmt.Printf("session_id        = 0x%08x\n", sa.SessionID)
	fmt.Printf("udp_master_secret = %x\n", recvMasterSecret)
	fmt.Printf("k_c2h             = %x\n", clientKC2H)
	fmt.Printf("k_h2c             = %x\n", clientKH2C)
	fmt.Printf("udp_c2h_0 (%dB)   = %x\n", len(c2hPkt), c2hPkt)
	fmt.Printf("udp_h2c_0 (%dB)   = %x\n", len(h2cPkt), h2cPkt)
	fmt.Println("negative_checks   = tampered_ct:REJECTED, tampered_aad:REJECTED, window_preserved:OK, replay:REJECTED, wrong_key:REJECTED")
	return nil
}
