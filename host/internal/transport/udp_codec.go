package transport

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	ProtocolVersion uint8 = 0

	Magic0 byte = 'T' // 0x54
	Magic1 byte = 'W' // 0x57

	HeaderSize        = 16
	AEADTagSize       = 16
	MaxDatagramSize   = 512
	InputStateSize    = 16
	MotionSize        = 33
	TouchpadSize      = 10
	RumbleSize        = 13
	LightbarSize      = 4
	PingSize          = 12
	PongSize          = 20
	MaxMotionRotation = 3
	MaxTouchpadX      = 1919
	MaxTouchpadY      = 1079
	MaxTouchpadID     = 127
)

// UDP data channel message types (docs/PROTOCOL.md Section 3.2).
const (
	MsgInputState uint8 = 0x01
	MsgMotion     uint8 = 0x02
	MsgTouchpad   uint8 = 0x03
	MsgRumble     uint8 = 0x10
	MsgLightbar   uint8 = 0x11
	MsgTriggerFX  uint8 = 0x12
	MsgPing       uint8 = 0x20
	MsgPong       uint8 = 0x21
)

// Rumble operations (docs/PROTOCOL.md Section 3.5).
const (
	RumbleOpPlay    uint8 = 1
	RumbleOpStop    uint8 = 2
	RumbleOpStopAll uint8 = 3
)

var (
	ErrInvalidMagic       = errors.New("invalid datagram magic")
	ErrUnsupportedVersion = errors.New("unsupported protocol version")
	ErrZeroSessionID      = errors.New("zero session_id")
	ErrInvalidLength      = errors.New("invalid packet length")
	ErrNonFiniteFloat     = errors.New("non-finite float in motion payload")
	ErrInvalidRotation    = errors.New("invalid screen rotation")
	ErrInvalidRumbleOp    = errors.New("invalid rumble operation")
	ErrInvalidTouchpad    = errors.New("invalid touchpad contact")
)

type DatagramHeader struct {
	Version   uint8
	Type      uint8
	SessionID uint32
	Counter   uint64
}

type InputStatePacket struct {
	Seq     uint16
	Buttons uint32
	LX      int16
	LY      int16
	RX      int16
	RY      int16
	LT      uint8
	RT      uint8
}

type MotionPacket struct {
	TimestampUs uint64
	Accel       [3]float32
	Gyro        [3]float32
	Rotation    uint8
}

type TouchpadContact struct {
	Active     bool
	TrackingID uint8
	X          uint16
	Y          uint16
}

type TouchpadPacket struct {
	Contacts [2]TouchpadContact
}

type RumblePacket struct {
	RumbleSeq  uint16
	EffectID   uint16
	Op         uint8
	Strong     uint16
	Weak       uint16
	DurationMs uint16
	DelayMs    uint16
}

type LightbarPacket struct {
	R         uint8
	G         uint8
	B         uint8
	PlayerLED uint8
}

type PingPacket struct {
	Token       uint32
	TimestampUs uint64
}

type PongPacket struct {
	Token           uint32
	TimestampUs     uint64
	PeerTimestampUs uint64
}

// ExpectedPayloadLen returns the fixed plaintext payload size for known UDP message types.
func ExpectedPayloadLen(msgType uint8) (int, bool) {
	switch msgType {
	case MsgInputState:
		return InputStateSize, true
	case MsgMotion:
		return MotionSize, true
	case MsgTouchpad:
		return TouchpadSize, true
	case MsgRumble:
		return RumbleSize, true
	case MsgLightbar:
		return LightbarSize, true
	case MsgPing:
		return PingSize, true
	case MsgPong:
		return PongSize, true
	default:
		return 0, false
	}
}

// SeqAfter reports whether newSeq is strictly newer than lastSeq in wrapping 16-bit arithmetic.
func SeqAfter(newSeq, lastSeq uint16) bool {
	return int16(newSeq-lastSeq) > 0
}

func EncodeHeader(h DatagramHeader) ([HeaderSize]byte, error) {
	var buf [HeaderSize]byte
	if h.Version != ProtocolVersion {
		return buf, fmt.Errorf("encode header: %w: %d", ErrUnsupportedVersion, h.Version)
	}
	if h.SessionID == 0 {
		return buf, fmt.Errorf("encode header: %w", ErrZeroSessionID)
	}
	buf[0] = Magic0
	buf[1] = Magic1
	buf[2] = h.Version
	buf[3] = h.Type
	binary.LittleEndian.PutUint32(buf[4:8], h.SessionID)
	binary.LittleEndian.PutUint64(buf[8:16], h.Counter)
	return buf, nil
}

func DecodeHeader(b []byte) (DatagramHeader, error) {
	if len(b) < HeaderSize {
		return DatagramHeader{}, fmt.Errorf("decode header: %w: got %d, need >= %d", ErrInvalidLength, len(b), HeaderSize)
	}
	if b[0] != Magic0 || b[1] != Magic1 {
		return DatagramHeader{}, fmt.Errorf("decode header: %w", ErrInvalidMagic)
	}
	if b[2] != ProtocolVersion {
		return DatagramHeader{}, fmt.Errorf("decode header: %w: %d", ErrUnsupportedVersion, b[2])
	}
	sid := binary.LittleEndian.Uint32(b[4:8])
	if sid == 0 {
		return DatagramHeader{}, fmt.Errorf("decode header: %w", ErrZeroSessionID)
	}
	return DatagramHeader{
		Version:   b[2],
		Type:      b[3],
		SessionID: sid,
		Counter:   binary.LittleEndian.Uint64(b[8:16]),
	}, nil
}

func EncodeInputState(p InputStatePacket) [InputStateSize]byte {
	var buf [InputStateSize]byte
	binary.LittleEndian.PutUint16(buf[0:2], p.Seq)
	binary.LittleEndian.PutUint32(buf[2:6], p.Buttons)
	binary.LittleEndian.PutUint16(buf[6:8], uint16(p.LX))
	binary.LittleEndian.PutUint16(buf[8:10], uint16(p.LY))
	binary.LittleEndian.PutUint16(buf[10:12], uint16(p.RX))
	binary.LittleEndian.PutUint16(buf[12:14], uint16(p.RY))
	buf[14] = p.LT
	buf[15] = p.RT
	return buf
}

func DecodeInputState(b []byte) (InputStatePacket, error) {
	if len(b) != InputStateSize {
		return InputStatePacket{}, fmt.Errorf("decode input_state: %w: got %d, want %d", ErrInvalidLength, len(b), InputStateSize)
	}
	return InputStatePacket{
		Seq:     binary.LittleEndian.Uint16(b[0:2]),
		Buttons: binary.LittleEndian.Uint32(b[2:6]),
		LX:      int16(binary.LittleEndian.Uint16(b[6:8])),
		LY:      int16(binary.LittleEndian.Uint16(b[8:10])),
		RX:      int16(binary.LittleEndian.Uint16(b[10:12])),
		RY:      int16(binary.LittleEndian.Uint16(b[12:14])),
		LT:      b[14],
		RT:      b[15],
	}, nil
}

func validateMotion(p MotionPacket) error {
	for _, v := range p.Accel {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return ErrNonFiniteFloat
		}
	}
	for _, v := range p.Gyro {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return ErrNonFiniteFloat
		}
	}
	if p.Rotation > MaxMotionRotation {
		return fmt.Errorf("%w: %d", ErrInvalidRotation, p.Rotation)
	}
	return nil
}

func EncodeMotion(p MotionPacket) ([MotionSize]byte, error) {
	var buf [MotionSize]byte
	if err := validateMotion(p); err != nil {
		return buf, fmt.Errorf("encode motion: %w", err)
	}
	binary.LittleEndian.PutUint64(buf[0:8], p.TimestampUs)
	for i := 0; i < 3; i++ {
		binary.LittleEndian.PutUint32(buf[8+i*4:12+i*4], math.Float32bits(p.Accel[i]))
		binary.LittleEndian.PutUint32(buf[20+i*4:24+i*4], math.Float32bits(p.Gyro[i]))
	}
	buf[32] = p.Rotation
	return buf, nil
}

func DecodeMotion(b []byte) (MotionPacket, error) {
	if len(b) != MotionSize {
		return MotionPacket{}, fmt.Errorf("decode motion: %w: got %d, want %d", ErrInvalidLength, len(b), MotionSize)
	}
	p := MotionPacket{
		TimestampUs: binary.LittleEndian.Uint64(b[0:8]),
		Rotation:    b[32],
	}
	for i := 0; i < 3; i++ {
		p.Accel[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[8+i*4 : 12+i*4]))
		p.Gyro[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[20+i*4 : 24+i*4]))
	}
	if err := validateMotion(p); err != nil {
		return MotionPacket{}, fmt.Errorf("decode motion: %w", err)
	}
	return p, nil
}

func EncodeTouchpad(p TouchpadPacket) ([TouchpadSize]byte, error) {
	var buf [TouchpadSize]byte
	for i, c := range p.Contacts {
		off := i * 5
		if !c.Active {
			// Inactive slot MUST zero tracking_id, x, and y per docs/PROTOCOL.md.
			continue
		}
		if c.TrackingID > MaxTouchpadID || c.X > MaxTouchpadX || c.Y > MaxTouchpadY {
			return buf, fmt.Errorf("encode touchpad slot %d: %w", i, ErrInvalidTouchpad)
		}
		buf[off] = 0x80 | (c.TrackingID & 0x7f)
		binary.LittleEndian.PutUint16(buf[off+1:off+3], c.X)
		binary.LittleEndian.PutUint16(buf[off+3:off+5], c.Y)
	}
	return buf, nil
}

func DecodeTouchpad(b []byte) (TouchpadPacket, error) {
	if len(b) != TouchpadSize {
		return TouchpadPacket{}, fmt.Errorf("decode touchpad: %w: got %d, want %d", ErrInvalidLength, len(b), TouchpadSize)
	}
	var p TouchpadPacket
	for i := range 2 {
		off := i * 5
		flagsID := b[off]
		active := flagsID&0x80 != 0
		tid := flagsID & 0x7f
		x := binary.LittleEndian.Uint16(b[off+1 : off+3])
		y := binary.LittleEndian.Uint16(b[off+3 : off+5])
		if !active {
			if tid != 0 || x != 0 || y != 0 {
				return TouchpadPacket{}, fmt.Errorf("decode touchpad slot %d: %w: inactive slot not zero", i, ErrInvalidTouchpad)
			}
			continue
		}
		if x > MaxTouchpadX || y > MaxTouchpadY {
			return TouchpadPacket{}, fmt.Errorf("decode touchpad slot %d: %w: (%d,%d) out of range", i, ErrInvalidTouchpad, x, y)
		}
		p.Contacts[i] = TouchpadContact{
			Active:     true,
			TrackingID: tid,
			X:          x,
			Y:          y,
		}
	}
	return p, nil
}

func EncodeRumble(p RumblePacket) ([RumbleSize]byte, error) {
	var buf [RumbleSize]byte
	if p.Op < RumbleOpPlay || p.Op > RumbleOpStopAll {
		return buf, fmt.Errorf("encode rumble: %w: %d", ErrInvalidRumbleOp, p.Op)
	}
	binary.LittleEndian.PutUint16(buf[0:2], p.RumbleSeq)
	binary.LittleEndian.PutUint16(buf[2:4], p.EffectID)
	buf[4] = p.Op
	binary.LittleEndian.PutUint16(buf[5:7], p.Strong)
	binary.LittleEndian.PutUint16(buf[7:9], p.Weak)
	binary.LittleEndian.PutUint16(buf[9:11], p.DurationMs)
	binary.LittleEndian.PutUint16(buf[11:13], p.DelayMs)
	return buf, nil
}

func DecodeRumble(b []byte) (RumblePacket, error) {
	if len(b) != RumbleSize {
		return RumblePacket{}, fmt.Errorf("decode rumble: %w: got %d, want %d", ErrInvalidLength, len(b), RumbleSize)
	}
	op := b[4]
	if op < RumbleOpPlay || op > RumbleOpStopAll {
		return RumblePacket{}, fmt.Errorf("decode rumble: %w: %d", ErrInvalidRumbleOp, op)
	}
	return RumblePacket{
		RumbleSeq:  binary.LittleEndian.Uint16(b[0:2]),
		EffectID:   binary.LittleEndian.Uint16(b[2:4]),
		Op:         op,
		Strong:     binary.LittleEndian.Uint16(b[5:7]),
		Weak:       binary.LittleEndian.Uint16(b[7:9]),
		DurationMs: binary.LittleEndian.Uint16(b[9:11]),
		DelayMs:    binary.LittleEndian.Uint16(b[11:13]),
	}, nil
}

func EncodeLightbar(p LightbarPacket) [LightbarSize]byte {
	return [LightbarSize]byte{p.R, p.G, p.B, p.PlayerLED}
}

func DecodeLightbar(b []byte) (LightbarPacket, error) {
	if len(b) != LightbarSize {
		return LightbarPacket{}, fmt.Errorf("decode lightbar: %w: got %d, want %d", ErrInvalidLength, len(b), LightbarSize)
	}
	return LightbarPacket{R: b[0], G: b[1], B: b[2], PlayerLED: b[3]}, nil
}

func EncodePing(p PingPacket) [PingSize]byte {
	var buf [PingSize]byte
	binary.LittleEndian.PutUint32(buf[0:4], p.Token)
	binary.LittleEndian.PutUint64(buf[4:12], p.TimestampUs)
	return buf
}

func DecodePing(b []byte) (PingPacket, error) {
	if len(b) != PingSize {
		return PingPacket{}, fmt.Errorf("decode ping: %w: got %d, want %d", ErrInvalidLength, len(b), PingSize)
	}
	return PingPacket{
		Token:       binary.LittleEndian.Uint32(b[0:4]),
		TimestampUs: binary.LittleEndian.Uint64(b[4:12]),
	}, nil
}

func EncodePong(p PongPacket) [PongSize]byte {
	var buf [PongSize]byte
	binary.LittleEndian.PutUint32(buf[0:4], p.Token)
	binary.LittleEndian.PutUint64(buf[4:12], p.TimestampUs)
	binary.LittleEndian.PutUint64(buf[12:20], p.PeerTimestampUs)
	return buf
}

func DecodePong(b []byte) (PongPacket, error) {
	if len(b) != PongSize {
		return PongPacket{}, fmt.Errorf("decode pong: %w: got %d, want %d", ErrInvalidLength, len(b), PongSize)
	}
	return PongPacket{
		Token:           binary.LittleEndian.Uint32(b[0:4]),
		TimestampUs:     binary.LittleEndian.Uint64(b[4:12]),
		PeerTimestampUs: binary.LittleEndian.Uint64(b[12:20]),
	}, nil
}
