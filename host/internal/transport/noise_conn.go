package transport

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/flynn/noise"
)

const (
	NoisePrologue       = "thumbwave-v0"
	UnpairedIdleTimeout = 5 * time.Second
)

var (
	ErrNonEmptyHandshakePayload = errors.New("non-empty Noise handshake payload")
	ErrNoiseFrameTooLarge       = errors.New("noise frame exceeds 65535 bytes")
	ErrUnexpectedUnpairedMsg    = errors.New("unexpected control message on unpaired connection")

	noiseSuite = noise.NewCipherSuite(noise.DH25519, noise.CipherChaChaPoly, noise.HashSHA256)
)

// GenerateStaticKeypair creates a Curve25519 static keypair for Noise_IK.
func GenerateStaticKeypair(rng io.Reader) (noise.DHKey, error) {
	if rng == nil {
		rng = rand.Reader
	}
	kp, err := noiseSuite.GenerateKeypair(rng)
	if err != nil {
		return noise.DHKey{}, fmt.Errorf("generate static keypair: %w", err)
	}
	return kp, nil
}

// NoiseConn wraps a TCP connection authenticated and encrypted with Noise_IK_25519_ChaChaPoly_SHA256.
type NoiseConn struct {
	conn          net.Conn
	sendCS        *noise.CipherState
	recvCS        *noise.CipherState
	peerStatic    []byte
	handshakeHash []byte
	idleTimeout   time.Duration

	stateMu sync.Mutex
	paired  bool

	readMu  sync.Mutex
	writeMu sync.Mutex
}

// AcceptNoise performs the responder side of Noise_IK over conn.
// The returned NoiseConn starts in unpaired state with idleTimeout (default 5s).
func AcceptNoise(conn net.Conn, hostStatic noise.DHKey, idleTimeout time.Duration, rng io.Reader) (nc *NoiseConn, retErr error) {
	if idleTimeout <= 0 {
		idleTimeout = UnpairedIdleTimeout
	}
	if rng == nil {
		rng = rand.Reader
	}
	defer func() {
		if retErr != nil {
			_ = conn.Close()
		}
	}()

	if err := conn.SetDeadline(time.Now().Add(idleTimeout)); err != nil {
		return nil, fmt.Errorf("set handshake deadline: %w", err)
	}

	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   noiseSuite,
		Random:        rng,
		Pattern:       noise.HandshakeIK,
		Initiator:     false,
		Prologue:      []byte(NoisePrologue),
		StaticKeypair: hostStatic,
	})
	if err != nil {
		return nil, fmt.Errorf("init responder handshake: %w", err)
	}

	msg1, err := readNoiseFrame(conn)
	if err != nil {
		return nil, fmt.Errorf("read handshake msg1: %w", err)
	}
	payload1, _, _, err := hs.ReadMessage(nil, msg1)
	if err != nil {
		return nil, fmt.Errorf("process handshake msg1: %w", err)
	}
	if len(payload1) != 0 {
		return nil, fmt.Errorf("handshake msg1: %w", ErrNonEmptyHandshakePayload)
	}

	msg2, csRecv, csSend, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("build handshake msg2: %w", err)
	}
	if err := writeNoiseFrame(conn, msg2); err != nil {
		return nil, fmt.Errorf("write handshake msg2: %w", err)
	}
	_ = conn.SetWriteDeadline(time.Time{})

	return &NoiseConn{
		conn:          conn,
		sendCS:        csSend,
		recvCS:        csRecv,
		peerStatic:    append([]byte(nil), hs.PeerStatic()...),
		handshakeHash: append([]byte(nil), hs.ChannelBinding()...),
		idleTimeout:   idleTimeout,
	}, nil
}

// DialNoise performs the initiator side of Noise_IK over conn.
func DialNoise(conn net.Conn, clientStatic noise.DHKey, hostStaticPub []byte, rng io.Reader) (*NoiseConn, error) {
	if rng == nil {
		rng = rand.Reader
	}
	hs, err := noise.NewHandshakeState(noise.Config{
		CipherSuite:   noiseSuite,
		Random:        rng,
		Pattern:       noise.HandshakeIK,
		Initiator:     true,
		Prologue:      []byte(NoisePrologue),
		StaticKeypair: clientStatic,
		PeerStatic:    hostStaticPub,
	})
	if err != nil {
		return nil, fmt.Errorf("init initiator handshake: %w", err)
	}

	msg1, _, _, err := hs.WriteMessage(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("build handshake msg1: %w", err)
	}
	if err := writeNoiseFrame(conn, msg1); err != nil {
		return nil, fmt.Errorf("write handshake msg1: %w", err)
	}

	msg2, err := readNoiseFrame(conn)
	if err != nil {
		return nil, fmt.Errorf("read handshake msg2: %w", err)
	}
	payload2, csSend, csRecv, err := hs.ReadMessage(nil, msg2)
	if err != nil {
		return nil, fmt.Errorf("process handshake msg2: %w", err)
	}
	if len(payload2) != 0 {
		return nil, fmt.Errorf("handshake msg2: %w", ErrNonEmptyHandshakePayload)
	}

	return &NoiseConn{
		conn:          conn,
		sendCS:        csSend,
		recvCS:        csRecv,
		peerStatic:    append([]byte(nil), hs.PeerStatic()...),
		handshakeHash: append([]byte(nil), hs.ChannelBinding()...),
		idleTimeout:   UnpairedIdleTimeout,
		paired:        true,
	}, nil
}

func (c *NoiseConn) PeerStatic() []byte {
	return append([]byte(nil), c.peerStatic...)
}

func (c *NoiseConn) HandshakeHash() []byte {
	return append([]byte(nil), c.handshakeHash...)
}

// SetPaired marks whether the connection is paired. Paired connections clear the unpaired idle deadline.
func (c *NoiseConn) SetPaired(paired bool) {
	c.stateMu.Lock()
	c.paired = paired
	if paired {
		_ = c.conn.SetReadDeadline(time.Time{})
	}
	c.stateMu.Unlock()
}

// WriteRaw encrypts plaintext as a Noise transport message with a 2-byte BE length prefix.
func (c *NoiseConn) WriteRaw(plaintext []byte) error {
	if len(plaintext)+AEADTagSize > noise.MaxMsgLen {
		return fmt.Errorf("write noise frame: %w", ErrNoiseFrameTooLarge)
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()

	ct, err := c.sendCS.Encrypt(nil, nil, plaintext)
	if err != nil {
		return fmt.Errorf("noise encrypt: %w", err)
	}
	if err := writeNoiseFrame(c.conn, ct); err != nil {
		return fmt.Errorf("write noise frame: %w", err)
	}
	return nil
}

func (c *NoiseConn) WriteControl(msg ControlMessage) error {
	frame, err := EncodeControl(msg)
	if err != nil {
		return err
	}
	return c.WriteRaw(frame)
}

// ReadControl reads, decrypts, and decodes the next control message.
// Unpaired connections enforce the idle timeout, reject non-PairRequest messages,
// and close TCP immediately on any error.
func (c *NoiseConn) ReadControl() (msgType uint8, msg ControlMessage, retErr error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	c.stateMu.Lock()
	unpaired := !c.paired
	if unpaired {
		if err := c.conn.SetReadDeadline(time.Now().Add(c.idleTimeout)); err != nil {
			c.stateMu.Unlock()
			_ = c.conn.Close()
			return 0, nil, fmt.Errorf("set unpaired read deadline: %w", err)
		}
	}
	c.stateMu.Unlock()

	defer func() {
		if retErr != nil && unpaired {
			_ = c.conn.Close()
		}
	}()

	ct, err := readNoiseFrame(c.conn)
	if err != nil {
		return 0, nil, fmt.Errorf("read noise frame: %w", err)
	}
	pt, err := c.recvCS.Decrypt(nil, nil, ct)
	if err != nil {
		return 0, nil, fmt.Errorf("noise decrypt: %w", err)
	}
	msgType, msg, err = DecodeControl(pt)
	if err != nil {
		return msgType, nil, err
	}
	if unpaired && msgType != CtrlPairRequest {
		writeTimeout := min(c.idleTimeout, 500*time.Millisecond)
		_ = c.conn.SetWriteDeadline(time.Now().Add(writeTimeout))
		_ = c.WriteControl(ControlError{
			Code:    ErrCodeNotPaired,
			Name:    "not_paired",
			Message: "client is not paired",
		})
		return msgType, nil, fmt.Errorf("unpaired read 0x%02x: %w", msgType, ErrUnexpectedUnpairedMsg)
	}
	return msgType, msg, nil
}

func (c *NoiseConn) Close() error {
	return c.conn.Close()
}

func writeNoiseFrame(w io.Writer, payload []byte) error {
	if len(payload) > noise.MaxMsgLen {
		return fmt.Errorf("write noise frame: %w: %d", ErrNoiseFrameTooLarge, len(payload))
	}
	var hdr [2]byte
	binary.BigEndian.PutUint16(hdr[:], uint16(len(payload)))
	if _, err := w.Write(hdr[:]); err != nil {
		return err
	}
	_, err := w.Write(payload)
	return err
}

func readNoiseFrame(r io.Reader) ([]byte, error) {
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
