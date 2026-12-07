package transport

import (
	"encoding/json"
	"errors"
	"fmt"
)

const MaxControlPayloadSize = 65000

// TCP control channel message types (docs/PROTOCOL.md Section 4.3).
const (
	CtrlClientHello     uint8 = 0x01
	CtrlServerHello     uint8 = 0x02
	CtrlPairRequest     uint8 = 0x03
	CtrlPairResult      uint8 = 0x04
	CtrlSlotAssigned    uint8 = 0x05
	CtrlSetMode         uint8 = 0x06
	CtrlModeChanged     uint8 = 0x07
	CtrlProfileSync     uint8 = 0x08
	CtrlStopAll         uint8 = 0x09
	CtrlDisconnect      uint8 = 0x0A
	CtrlError           uint8 = 0x0B
	CtrlSetMotionConfig uint8 = 0x0C
)

// Control error codes (docs/PROTOCOL.md Section 4.5).
const (
	ErrCodeUnsupportedVersion uint16 = 1
	ErrCodeNotPaired          uint16 = 2
	ErrCodeTokenInvalid       uint16 = 3
	ErrCodeSlotUnavailable    uint16 = 4
	ErrCodeBackendUnavailable uint16 = 5
	ErrCodeInternal           uint16 = 6
)

var (
	ErrEmptyControlFrame      = errors.New("empty control frame")
	ErrControlPayloadTooLarge = errors.New("control payload exceeds max size")
	ErrUnknownControlType     = errors.New("unknown control message type")
)

type ControlMessage interface {
	ControlType() uint8
}

type ClientCapsPayload struct {
	HasVibrator         bool   `json:"has_vibrator"`
	HasAmplitudeControl bool   `json:"has_amplitude_control"`
	Primitives          uint32 `json:"primitives"`
	Sensors             uint32 `json:"sensors"`
	MaxSensorHz         uint16 `json:"max_sensor_hz"`
	AndroidSDK          uint16 `json:"android_sdk"`
	BatteryPercent      uint8  `json:"battery_percent"`
}

type ClientHello struct {
	ProtocolVersion uint8             `json:"protocol_version"`
	DeviceName      string            `json:"device_name"`
	Platform        string            `json:"platform"`
	Caps            ClientCapsPayload `json:"caps"`
}

func (ClientHello) ControlType() uint8 { return CtrlClientHello }

type ServerHello struct {
	ProtocolVersion uint8    `json:"protocol_version"`
	HostName        string   `json:"host_name"`
	SupportedModes  []string `json:"supported_modes"`
	UDPPort         uint16   `json:"udp_port"`
}

func (ServerHello) ControlType() uint8 { return CtrlServerHello }

type PairRequest struct {
	ProtocolVersion uint8  `json:"protocol_version"`
	Token           string `json:"tok"`
}

func (PairRequest) ControlType() uint8 { return CtrlPairRequest }

type PairResult struct {
	OK     bool   `json:"ok"`
	Reason string `json:"reason,omitempty"`
}

func (PairResult) ControlType() uint8 { return CtrlPairResult }

type SlotAssigned struct {
	SlotIndex       uint8  `json:"slot_index"`
	ActiveMode      string `json:"active_mode"`
	SessionID       uint32 `json:"session_id"`
	UDPMasterSecret string `json:"udp_master_secret,omitempty"`
}

func (SlotAssigned) ControlType() uint8 { return CtrlSlotAssigned }

type SetMode struct {
	Mode string `json:"mode"`
}

func (SetMode) ControlType() uint8 { return CtrlSetMode }

type ModeChanged struct {
	ActiveMode     string `json:"active_mode"`
	Switching      bool   `json:"switching"`
	FallbackReason string `json:"fallback_reason,omitempty"`
}

func (ModeChanged) ControlType() uint8 { return CtrlModeChanged }

type ProfileSync struct {
	Profile json.RawMessage `json:"profile"`
}

func (ProfileSync) ControlType() uint8 { return CtrlProfileSync }

type StopAll struct {
	RumbleSeq uint16 `json:"rumble_seq"`
}

func (StopAll) ControlType() uint8 { return CtrlStopAll }

type Disconnect struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message,omitempty"`
}

func (Disconnect) ControlType() uint8 { return CtrlDisconnect }

type ControlError struct {
	Code    uint16 `json:"code"`
	Name    string `json:"name"`
	Message string `json:"message,omitempty"`
}

func (ControlError) ControlType() uint8 { return CtrlError }

type SetMotionConfig struct {
	Enabled  bool   `json:"enabled"`
	TargetHz uint16 `json:"target_hz"`
}

func (SetMotionConfig) ControlType() uint8 { return CtrlSetMotionConfig }

// EncodeControl encodes msg as a 1-byte msg_type prefix followed by UTF-8 JSON.
func EncodeControl(msg ControlMessage) ([]byte, error) {
	if msg == nil {
		return nil, fmt.Errorf("encode control: %w", ErrEmptyControlFrame)
	}
	payload, err := json.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("encode control 0x%02x: %w", msg.ControlType(), err)
	}
	if len(payload) > MaxControlPayloadSize {
		return nil, fmt.Errorf("encode control 0x%02x: %w: %d > %d", msg.ControlType(), ErrControlPayloadTooLarge, len(payload), MaxControlPayloadSize)
	}
	frame := make([]byte, 1+len(payload))
	frame[0] = msg.ControlType()
	copy(frame[1:], payload)
	return frame, nil
}

// DecodeControl decodes a control frame (u8 msg_type + UTF-8 JSON).
// Unknown JSON fields are ignored; unknown msg_type returns ErrUnknownControlType.
func DecodeControl(frame []byte) (uint8, ControlMessage, error) {
	if len(frame) < 2 {
		return 0, nil, fmt.Errorf("decode control: %w", ErrEmptyControlFrame)
	}
	msgType := frame[0]
	payload := frame[1:]
	if len(payload) > MaxControlPayloadSize {
		return msgType, nil, fmt.Errorf("decode control 0x%02x: %w: %d > %d", msgType, ErrControlPayloadTooLarge, len(payload), MaxControlPayloadSize)
	}

	switch msgType {
	case CtrlClientHello:
		var m ClientHello
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlServerHello:
		var m ServerHello
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlPairRequest:
		var m PairRequest
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlPairResult:
		var m PairResult
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlSlotAssigned:
		var m SlotAssigned
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlSetMode:
		var m SetMode
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlModeChanged:
		var m ModeChanged
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlProfileSync:
		var m ProfileSync
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlStopAll:
		var m StopAll
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlDisconnect:
		var m Disconnect
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlError:
		var m ControlError
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	case CtrlSetMotionConfig:
		var m SetMotionConfig
		return decodeJSON(msgType, payload, &m, func() ControlMessage { return m })
	default:
		return msgType, nil, fmt.Errorf("decode control 0x%02x: %w", msgType, ErrUnknownControlType)
	}
}

func decodeJSON[T ControlMessage](msgType uint8, payload []byte, dst *T, val func() ControlMessage) (uint8, ControlMessage, error) {
	if err := json.Unmarshal(payload, dst); err != nil {
		return msgType, nil, fmt.Errorf("decode control 0x%02x: %w", msgType, err)
	}
	return msgType, val(), nil
}
