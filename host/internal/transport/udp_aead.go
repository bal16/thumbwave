package transport

import (
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"sync"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
)

const (
	HKDFInfoC2H = "thumbwave-udp-c2h-v0"
	HKDFInfoH2C = "thumbwave-udp-h2c-v0"
	UDPKeySize  = 32
)

var (
	ErrInvalidKeyMaterial = errors.New("invalid key material length")
	ErrSessionMismatch    = errors.New("session_id mismatch")
	ErrReplayedPacket     = errors.New("replayed or stale UDP counter")
	ErrCounterExhausted   = errors.New("UDP packet counter exhausted")
	ErrDatagramTooLarge   = errors.New("UDP datagram exceeds 512-byte MTU limit")
	ErrAEADOpenFailed     = errors.New("UDP AEAD authentication failed")
)

// NewUDPMasterSecret generates a fresh 32-byte CSPRNG udp_master_secret.
func NewUDPMasterSecret(rng io.Reader) ([UDPKeySize]byte, error) {
	if rng == nil {
		rng = rand.Reader
	}
	var secret [UDPKeySize]byte
	if _, err := io.ReadFull(rng, secret[:]); err != nil {
		return secret, fmt.Errorf("generate udp_master_secret: %w", err)
	}
	return secret, nil
}

// NewUDPSessionID generates a fresh non-zero 32-bit CSPRNG session_id.
func NewUDPSessionID(rng io.Reader) (uint32, error) {
	if rng == nil {
		rng = rand.Reader
	}
	var buf [4]byte
	for {
		if _, err := io.ReadFull(rng, buf[:]); err != nil {
			return 0, fmt.Errorf("generate session_id: %w", err)
		}
		if sid := binary.LittleEndian.Uint32(buf[:]); sid != 0 {
			return sid, nil
		}
	}
}

// DeriveUDPKeys derives distinct directional 32-byte UDP AEAD keys via HKDF-SHA256.
func DeriveUDPKeys(masterSecret, handshakeHash []byte) (kC2H, kH2C [UDPKeySize]byte, err error) {
	if len(masterSecret) != UDPKeySize || len(handshakeHash) != sha256.Size {
		return kC2H, kH2C, fmt.Errorf("derive udp keys: %w", ErrInvalidKeyMaterial)
	}
	rC2H := hkdf.New(sha256.New, masterSecret, handshakeHash, []byte(HKDFInfoC2H))
	if _, err = io.ReadFull(rC2H, kC2H[:]); err != nil {
		return kC2H, kH2C, fmt.Errorf("derive k_c2h: %w", err)
	}
	rH2C := hkdf.New(sha256.New, masterSecret, handshakeHash, []byte(HKDFInfoH2C))
	if _, err = io.ReadFull(rH2C, kH2C[:]); err != nil {
		return kC2H, kH2C, fmt.Errorf("derive k_h2c: %w", err)
	}
	return kC2H, kH2C, nil
}

// UDPCipher encrypts outgoing datagrams and runs the 4-step receive pipeline on incoming datagrams.
type UDPCipher struct {
	sessionID uint32
	sendAEAD  cipher.AEAD
	recvAEAD  cipher.AEAD

	sendMu      sync.Mutex
	sendCounter uint64

	recvMu     sync.Mutex
	replay     ReplayWindow
	remoteAddr net.Addr
}

// NewUDPCipher constructs a directional ChaCha20-Poly1305 UDP cipher starting at counter 0.
func NewUDPCipher(sessionID uint32, sendKey, recvKey [UDPKeySize]byte) (*UDPCipher, error) {
	if sessionID == 0 {
		return nil, fmt.Errorf("new udp cipher: %w", ErrZeroSessionID)
	}
	sendAEAD, err := chacha20poly1305.New(sendKey[:])
	if err != nil {
		return nil, fmt.Errorf("init send aead: %w", err)
	}
	recvAEAD, err := chacha20poly1305.New(recvKey[:])
	if err != nil {
		return nil, fmt.Errorf("init recv aead: %w", err)
	}
	return &UDPCipher{
		sessionID: sessionID,
		sendAEAD:  sendAEAD,
		recvAEAD:  recvAEAD,
	}, nil
}

// Seal encrypts plaintext into a UDP datagram (16B header AAD || ciphertext || 16B Poly1305 tag).
func (c *UDPCipher) Seal(msgType uint8, plaintext []byte) ([]byte, error) {
	totalLen := HeaderSize + len(plaintext) + AEADTagSize
	if totalLen > MaxDatagramSize {
		return nil, fmt.Errorf("seal udp: %w: %d > %d", ErrDatagramTooLarge, totalLen, MaxDatagramSize)
	}

	c.sendMu.Lock()
	if c.sendCounter == math.MaxUint64 {
		c.sendMu.Unlock()
		return nil, fmt.Errorf("seal udp: %w", ErrCounterExhausted)
	}
	counter := c.sendCounter
	c.sendCounter++
	c.sendMu.Unlock()

	hdrBytes, err := EncodeHeader(DatagramHeader{
		Version:   ProtocolVersion,
		Type:      msgType,
		SessionID: c.sessionID,
		Counter:   counter,
	})
	if err != nil {
		return nil, err
	}

	var nonce [chacha20poly1305.NonceSize]byte
	binary.LittleEndian.PutUint64(nonce[4:12], counter)

	out := make([]byte, HeaderSize, totalLen)
	copy(out, hdrBytes[:])
	return c.sendAEAD.Seal(out, nonce[:], plaintext, out[:HeaderSize]), nil
}

// Open executes the mandatory 4-step UDP receive pipeline (docs/PROTOCOL.md Section 3.1).
func (c *UDPCipher) Open(pkt []byte, from net.Addr) (DatagramHeader, []byte, error) {
	if len(pkt) < HeaderSize+AEADTagSize {
		return DatagramHeader{}, nil, fmt.Errorf("open udp: %w: %d", ErrInvalidLength, len(pkt))
	}
	if len(pkt) > MaxDatagramSize {
		return DatagramHeader{}, nil, fmt.Errorf("open udp: %w: %d", ErrDatagramTooLarge, len(pkt))
	}

	hdr, err := DecodeHeader(pkt[:HeaderSize])
	if err != nil {
		return DatagramHeader{}, nil, err
	}

	// Step 1: validate session_id and check anti-replay window read-only.
	if hdr.SessionID != c.sessionID {
		return DatagramHeader{}, nil, fmt.Errorf("open udp: %w: 0x%08x", ErrSessionMismatch, hdr.SessionID)
	}

	c.recvMu.Lock()
	defer c.recvMu.Unlock()

	if !c.replay.Check(hdr.Counter) {
		return DatagramHeader{}, nil, fmt.Errorf("open udp: %w: %d", ErrReplayedPacket, hdr.Counter)
	}

	// Step 2: AEAD decrypt & authenticate (AAD = 16-byte plaintext header).
	var nonce [chacha20poly1305.NonceSize]byte
	binary.LittleEndian.PutUint64(nonce[4:12], hdr.Counter)
	pt, err := c.recvAEAD.Open(nil, nonce[:], pkt[HeaderSize:], pkt[:HeaderSize])
	if err != nil {
		return DatagramHeader{}, nil, fmt.Errorf("open udp: %w", ErrAEADOpenFailed)
	}

	// Step 3: advance anti-replay window only after authentication succeeds.
	c.replay.Accept(hdr.Counter)

	// Step 4: validate decrypted payload length for known types, then update return address.
	if wantLen, known := ExpectedPayloadLen(hdr.Type); known && len(pt) != wantLen {
		return DatagramHeader{}, nil, fmt.Errorf("open udp type 0x%02x: %w: got %d, want %d", hdr.Type, ErrInvalidLength, len(pt), wantLen)
	}
	if from != nil {
		c.remoteAddr = from
	}
	return hdr, pt, nil
}

// RemoteAddr returns the last authenticated peer UDP address (or nil if none seen yet).
func (c *UDPCipher) RemoteAddr() net.Addr {
	c.recvMu.Lock()
	defer c.recvMu.Unlock()
	return c.remoteAddr
}
