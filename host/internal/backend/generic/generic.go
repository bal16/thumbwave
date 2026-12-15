//go:build linux

package generic

import (
	"fmt"
	"sync"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

const feedbackBufferSize = 32

// uinputDevice abstracts the /dev/uinput character device for deterministic unit tests.
type uinputDevice interface {
	writeEvents(evs []inputEvent) error
	readEvent() (inputEvent, error)
	beginFFUpload(up *uinputFFUpload) error
	endFFUpload(up *uinputFFUpload) error
	beginFFErase(er *uinputFFErase) error
	endFFErase(er *uinputFFErase) error
	close() error
}

// buttonBit maps a protocol button bit (docs/PROTOCOL.md Section 3.7) to its Linux evdev key code.
type buttonBit struct {
	bit  uint32
	code uint16
}

var buttonMap = [11]buttonBit{
	{1 << 0, btnSouth},  // A / Cross
	{1 << 1, btnEast},   // B / Circle
	{1 << 2, btnNorth},  // X / Square (xpad BTN_X)
	{1 << 3, btnWest},   // Y / Triangle (xpad BTN_Y)
	{1 << 4, btnTL},     // LB / L1
	{1 << 5, btnTR},     // RB / R1
	{1 << 6, btnSelect}, // Back / Select
	{1 << 7, btnStart},  // Start
	{1 << 8, btnMode},   // Guide / Home
	{1 << 9, btnThumbL}, // L3
	{1 << 10, btnThumbR},
}

const (
	bitDpadUp    uint32 = 1 << 11
	bitDpadDown  uint32 = 1 << 12
	bitDpadLeft  uint32 = 1 << 13
	bitDpadRight uint32 = 1 << 14
)

type storedEffect struct {
	id       int16
	strong   uint16
	weak     uint16
	lengthMs uint16
	delayMs  uint16
	playing  bool
}

// Backend implements backend.Backend using Linux /dev/uinput with Force Feedback.
type Backend struct {
	openDevice func() (uinputDevice, error)

	mu        sync.Mutex
	created   bool
	closed    bool
	dev       uinputDevice
	feedback  chan model.Feedback
	wg        sync.WaitGroup
	closeOnce sync.Once
}

// New creates a new generic Linux uinput backend.
func New() *Backend {
	return newWithOpener(openLinuxUinputDevice)
}

func newWithOpener(opener func() (uinputDevice, error)) *Backend {
	return &Backend{
		openDevice: opener,
		feedback:   make(chan model.Feedback, feedbackBufferSize),
	}
}

func (b *Backend) Name() string { return backend.ModeGeneric }

func (b *Backend) Create(slot int, caps model.ClientCaps) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return fmt.Errorf("generic backend create: %w", backend.ErrClosed)
	}
	if b.created {
		return fmt.Errorf("generic backend create: %w", backend.ErrAlreadyCreated)
	}
	if slot < 0 {
		return fmt.Errorf("generic backend create: %w: %d", backend.ErrInvalidSlot, slot)
	}

	dev, err := b.openDevice()
	if err != nil {
		return fmt.Errorf("generic backend create: %w", err)
	}

	b.dev = dev
	b.created = true
	b.wg.Add(1)
	go b.ffLoop(dev)
	return nil
}

func (b *Backend) ApplyInput(s model.InputState) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return fmt.Errorf("generic backend apply input: %w", backend.ErrClosed)
	}
	if !b.created {
		return fmt.Errorf("generic backend apply input: %w", backend.ErrNotCreated)
	}

	var evs [20]inputEvent
	idx := 0
	for _, bm := range buttonMap {
		val := int32(0)
		if s.Buttons&bm.bit != 0 {
			val = 1
		}
		evs[idx] = inputEvent{Type: evKey, Code: bm.code, Value: val}
		idx++
	}

	hatX := int32(0)
	if s.Buttons&bitDpadLeft != 0 {
		hatX--
	}
	if s.Buttons&bitDpadRight != 0 {
		hatX++
	}
	hatY := int32(0)
	if s.Buttons&bitDpadUp != 0 {
		hatY--
	}
	if s.Buttons&bitDpadDown != 0 {
		hatY++
	}

	evs[idx] = inputEvent{Type: evAbs, Code: absX, Value: int32(s.LX)}
	evs[idx+1] = inputEvent{Type: evAbs, Code: absY, Value: int32(s.LY)}
	evs[idx+2] = inputEvent{Type: evAbs, Code: absRX, Value: int32(s.RX)}
	evs[idx+3] = inputEvent{Type: evAbs, Code: absRY, Value: int32(s.RY)}
	evs[idx+4] = inputEvent{Type: evAbs, Code: absZ, Value: int32(s.LT)}
	evs[idx+5] = inputEvent{Type: evAbs, Code: absRZ, Value: int32(s.RT)}
	evs[idx+6] = inputEvent{Type: evAbs, Code: absHat0X, Value: hatX}
	evs[idx+7] = inputEvent{Type: evAbs, Code: absHat0Y, Value: hatY}
	evs[idx+8] = inputEvent{Type: evSyn, Code: synReport, Value: 0}

	if err := b.dev.writeEvents(evs[:]); err != nil {
		return fmt.Errorf("generic backend apply input: %w", err)
	}
	return nil
}

func (b *Backend) ApplyMotion(m model.Motion) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return fmt.Errorf("generic backend apply motion: %w", backend.ErrClosed)
	}
	if !b.created {
		return fmt.Errorf("generic backend apply motion: %w", backend.ErrNotCreated)
	}
	return nil
}

func (b *Backend) Feedback() <-chan model.Feedback {
	return b.feedback
}

func (b *Backend) Close() error {
	var closeErr error
	b.closeOnce.Do(func() {
		b.mu.Lock()
		b.closed = true
		dev := b.dev
		b.dev = nil
		b.mu.Unlock()

		if dev != nil {
			closeErr = dev.close()
		}
		b.wg.Wait()
		close(b.feedback)
	})
	return closeErr
}

func (b *Backend) emitFeedback(fb model.Feedback) {
	select {
	case b.feedback <- fb:
	default:
	}
}

func scaleGain(val, gain uint16) uint16 {
	return uint16(uint32(val) * uint32(gain) / 0xffff)
}

func (b *Backend) ffLoop(dev uinputDevice) {
	defer b.wg.Done()

	effects := make(map[int16]*storedEffect, ffEffectsMax)
	gain := uint16(0xffff)
	var rumbleSeq uint16

	nextSeq := func() uint16 {
		rumbleSeq++
		return rumbleSeq
	}

	for {
		ev, err := dev.readEvent()
		if err != nil {
			return
		}

		switch ev.Type {
		case evUinput:
			switch ev.Code {
			case uiFFUpload:
				var up uinputFFUpload
				up.RequestID = uint32(ev.Value)
				if err := dev.beginFFUpload(&up); err != nil {
					continue
				}
				strong, weak := up.Effect.Rumble()
				prevPlaying := false
				if existing, ok := effects[up.Effect.ID]; ok {
					prevPlaying = existing.playing
				}
				effects[up.Effect.ID] = &storedEffect{
					id:       up.Effect.ID,
					strong:   strong,
					weak:     weak,
					lengthMs: up.Effect.Replay.Length,
					delayMs:  up.Effect.Replay.Delay,
					playing:  prevPlaying,
				}
				up.Retval = 0
				_ = dev.endFFUpload(&up)

			case uiFFErase:
				var er uinputFFErase
				er.RequestID = uint32(ev.Value)
				if err := dev.beginFFErase(&er); err != nil {
					continue
				}
				id := int16(er.EffectID)
				if ef, ok := effects[id]; ok {
					if ef.playing {
						ef.playing = false
						b.emitFeedback(model.Feedback{
							Rumble: &model.RumbleEffect{
								Seq: nextSeq(),
								ID:  uint16(id),
								Op:  model.RumbleStop,
							},
						})
					}
					delete(effects, id)
				}
				er.Retval = 0
				_ = dev.endFFErase(&er)
			}

		case evFF:
			if ev.Code == ffGain {
				gain = uint16(ev.Value)
				for _, ef := range effects {
					if !ef.playing {
						continue
					}
					strong := scaleGain(ef.strong, gain)
					weak := scaleGain(ef.weak, gain)
					if strong == 0 && weak == 0 {
						ef.playing = false
						b.emitFeedback(model.Feedback{
							Rumble: &model.RumbleEffect{
								Seq: nextSeq(),
								ID:  uint16(ef.id),
								Op:  model.RumbleStop,
							},
						})
						continue
					}
					b.emitFeedback(model.Feedback{
						Rumble: &model.RumbleEffect{
							Seq:      nextSeq(),
							ID:       uint16(ef.id),
							Op:       model.RumblePlay,
							Strong:   strong,
							Weak:     weak,
							Duration: time.Duration(ef.lengthMs) * time.Millisecond,
							Delay:    time.Duration(ef.delayMs) * time.Millisecond,
						},
					})
				}
				continue
			}

			ef, ok := effects[int16(ev.Code)]
			if !ok {
				continue
			}
			if ev.Value > 0 {
				strong := scaleGain(ef.strong, gain)
				weak := scaleGain(ef.weak, gain)
				if strong == 0 && weak == 0 {
					ef.playing = false
					b.emitFeedback(model.Feedback{
						Rumble: &model.RumbleEffect{
							Seq: nextSeq(),
							ID:  uint16(ef.id),
							Op:  model.RumbleStop,
						},
					})
					continue
				}
				ef.playing = true
				b.emitFeedback(model.Feedback{
					Rumble: &model.RumbleEffect{
						Seq:      nextSeq(),
						ID:       uint16(ef.id),
						Op:       model.RumblePlay,
						Strong:   strong,
						Weak:     weak,
						Duration: time.Duration(ef.lengthMs) * time.Millisecond,
						Delay:    time.Duration(ef.delayMs) * time.Millisecond,
					},
				})
			} else if ef.playing {
				ef.playing = false
				b.emitFeedback(model.Feedback{
					Rumble: &model.RumbleEffect{
						Seq: nextSeq(),
						ID:  uint16(ef.id),
						Op:  model.RumbleStop,
					},
				})
			}
		}
	}
}
