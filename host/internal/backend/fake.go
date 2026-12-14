package backend

import (
	"fmt"
	"sync"

	"github.com/bal16/thumbwave/host/internal/model"
)

const defaultFakeFeedbackBuf = 16

// Fake is an in-memory Backend adapter for isolated unit tests.
type Fake struct {
	name      string
	CreateErr error

	mu        sync.Mutex
	created   bool
	closed    bool
	slot      int
	caps      model.ClientCaps
	inputs    []model.InputState
	motions   []model.Motion
	touchpads []model.TouchpadState
	feedback  chan model.Feedback
}

// NewFake returns a Fake Backend adapter with a buffered Feedback channel.
func NewFake(name string, feedbackBuf int) *Fake {
	if name == "" {
		name = "fake"
	}
	if feedbackBuf <= 0 {
		feedbackBuf = defaultFakeFeedbackBuf
	}
	return &Fake{
		name:     name,
		slot:     -1,
		feedback: make(chan model.Feedback, feedbackBuf),
	}
}

func (f *Fake) Name() string { return f.name }

func (f *Fake) Create(slot int, caps model.ClientCaps) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return fmt.Errorf("fake backend create: %w", ErrClosed)
	}
	if f.created {
		return fmt.Errorf("fake backend create: %w", ErrAlreadyCreated)
	}
	if slot < 0 {
		return fmt.Errorf("fake backend create: %w: %d", ErrInvalidSlot, slot)
	}
	if f.CreateErr != nil {
		return fmt.Errorf("fake backend create: %w", f.CreateErr)
	}
	f.created = true
	f.slot = slot
	f.caps = caps
	return nil
}

func (f *Fake) ApplyInput(s model.InputState) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return fmt.Errorf("fake backend apply input: %w", ErrClosed)
	}
	if !f.created {
		return fmt.Errorf("fake backend apply input: %w", ErrNotCreated)
	}
	f.inputs = append(f.inputs, s)
	return nil
}

func (f *Fake) ApplyMotion(m model.Motion) error {
	if err := m.Validate(); err != nil {
		return fmt.Errorf("fake backend apply motion: %w", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return fmt.Errorf("fake backend apply motion: %w", ErrClosed)
	}
	if !f.created {
		return fmt.Errorf("fake backend apply motion: %w", ErrNotCreated)
	}
	f.motions = append(f.motions, m)
	return nil
}

func (f *Fake) Feedback() <-chan model.Feedback { return f.feedback }

// EmitFeedback sends fb on Feedback() without blocking; returns false if closed or full.
func (f *Fake) EmitFeedback(fb model.Feedback) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return false
	}
	select {
	case f.feedback <- fb:
		return true
	default:
		return false
	}
}

func (f *Fake) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.closed {
		f.closed = true
		close(f.feedback)
	}
	return nil
}

func (f *Fake) Slot() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.slot
}

func (f *Fake) Caps() model.ClientCaps {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.caps
}

func (f *Fake) Closed() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.closed
}

func (f *Fake) Inputs() []model.InputState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.InputState(nil), f.inputs...)
}

func (f *Fake) Motions() []model.Motion {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.Motion(nil), f.motions...)
}

func (f *Fake) ApplyTouchpad(t model.TouchpadState) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.closed {
		return fmt.Errorf("fake backend apply touchpad: %w", ErrClosed)
	}
	if !f.created {
		return fmt.Errorf("fake backend apply touchpad: %w", ErrNotCreated)
	}
	f.touchpads = append(f.touchpads, t)
	return nil
}

func (f *Fake) Touchpads() []model.TouchpadState {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]model.TouchpadState(nil), f.touchpads...)
}
