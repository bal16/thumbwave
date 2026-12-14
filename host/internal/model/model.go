package model

import (
	"errors"
	"fmt"
	"math"
	"time"
)

const MaxScreenRotation uint8 = 3

var (
	ErrNonFiniteMotion = errors.New("non-finite float in motion")
	ErrInvalidRotation = errors.New("invalid screen rotation")
	ErrInvalidRumbleOp = errors.New("invalid rumble op")
	ErrNegativeTiming  = errors.New("negative rumble duration or delay")
	ErrEmptyFeedback   = errors.New("empty feedback")
)

type ClientCaps struct {
	HasVibrator         bool
	HasAmplitudeControl bool
	Primitives          uint32
	Sensors             uint32 // bit 0 = gyro, bit 1 = accel
	MaxSensorHz         uint16
	AndroidSDK          uint16
}

type InputState struct {
	Seq            uint16
	Buttons        uint32 // bitmask, see docs/PROTOCOL.md Section 3.7
	LX, LY, RX, RY int16  // -32768..32767 (Y: negative = up, positive = down)
	LT, RT         uint8
}

// NeutralInputState returns a centered, all-released InputState with the given sequence number.
func NeutralInputState(seq uint16) InputState {
	return InputState{Seq: seq}
}

// IsNeutral reports whether all buttons, sticks, and triggers are in their resting neutral position.
func (s InputState) IsNeutral() bool {
	return s.Buttons == 0 && s.LX == 0 && s.LY == 0 && s.RX == 0 && s.RY == 0 && s.LT == 0 && s.RT == 0
}

type Motion struct {
	TimestampUs uint64
	Accel       [3]float32 // m/s^2
	Gyro        [3]float32 // rad/s
	Rotation    uint8      // screen rotation 0..3
}

type TouchpadContact struct {
	Active     bool
	TrackingID uint8
	X          uint16
	Y          uint16
}

type TouchpadState struct {
	Contacts [2]TouchpadContact
}

func NeutralTouchpadState() TouchpadState {
	return TouchpadState{}
}

func (m Motion) Validate() error {
	for _, v := range m.Accel {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return fmt.Errorf("validate motion: %w", ErrNonFiniteMotion)
		}
	}
	for _, v := range m.Gyro {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return fmt.Errorf("validate motion: %w", ErrNonFiniteMotion)
		}
	}
	if m.Rotation > MaxScreenRotation {
		return fmt.Errorf("validate motion: %w: %d", ErrInvalidRotation, m.Rotation)
	}
	return nil
}

type RumbleOp uint8

const (
	RumblePlay    RumbleOp = 1
	RumbleStop    RumbleOp = 2
	RumbleStopAll RumbleOp = 3
)

func (op RumbleOp) Valid() bool {
	return op >= RumblePlay && op <= RumbleStopAll
}

type RumbleEffect struct {
	Seq      uint16
	ID       uint16
	Op       RumbleOp
	Strong   uint16
	Weak     uint16
	Duration time.Duration
	Delay    time.Duration
}

func (r RumbleEffect) Validate() error {
	if !r.Op.Valid() {
		return fmt.Errorf("validate rumble: %w: %d", ErrInvalidRumbleOp, r.Op)
	}
	if r.Duration < 0 || r.Delay < 0 {
		return fmt.Errorf("validate rumble: %w", ErrNegativeTiming)
	}
	return nil
}

type Feedback struct {
	Rumble    *RumbleEffect
	Lightbar  *[3]uint8
	PlayerLED *uint8
}

func (f Feedback) Validate() error {
	if f.Rumble == nil && f.Lightbar == nil && f.PlayerLED == nil {
		return fmt.Errorf("validate feedback: %w", ErrEmptyFeedback)
	}
	if f.Rumble != nil {
		if err := f.Rumble.Validate(); err != nil {
			return err
		}
	}
	return nil
}
