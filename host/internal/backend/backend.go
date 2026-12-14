package backend

import (
	"errors"

	"github.com/bal16/thumbwave/host/internal/model"
)

var (
	ErrInvalidSlot    = errors.New("invalid player slot")
	ErrNotCreated     = errors.New("backend device not created")
	ErrAlreadyCreated = errors.New("backend device already created")
	ErrClosed         = errors.New("backend closed")
)

// Backend is a pluggable virtual controller implementation (docs/ARCHITECTURE.md Section 6).
type Backend interface {
	Name() string
	// Create allocates a virtual device for the given player slot.
	// Returned errors must describe the root cause (e.g., permissions, missing module).
	Create(slot int, caps model.ClientCaps) error
	ApplyInput(s model.InputState) error
	ApplyMotion(m model.Motion) error
	// Feedback emits game-originated effects. Closed by the backend when Close() completes.
	Feedback() <-chan model.Feedback
	Close() error
}

// MotionSink is implemented by the DSU sidecar server (runs alongside Generic).
type MotionSink interface {
	ApplyMotion(slot int, m model.Motion) error
	ApplyInput(slot int, s model.InputState) error
}

// TouchpadSink is optionally implemented by backends with a 2-finger touchpad (e.g., DualSense).
type TouchpadSink interface {
	ApplyTouchpad(t model.TouchpadState) error
}
