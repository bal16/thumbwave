package dualsense

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

const (
	feedbackBufferSize = 32
	uhidEIO            = 5

	// Adaptive trigger rising-edge pulse constants (T3.4, tuned to 85ms in T3.6).
	TriggerEffectIDLeft  uint16 = 0xFF01
	TriggerEffectIDRight uint16 = 0xFF02
	TriggerPulseDuration        = 85 * time.Millisecond
	TriggerPulseStrong   uint16 = 0x5000
	TriggerPulseWeak     uint16 = 0x9000

	triggerRearmBelow uint8 = 16
	triggerFireAt     uint8 = 32
)

// Backend implements backend.Backend as a virtual Sony DualSense USB controller over /dev/uhid.
type Backend struct {
	openDevice func() (io.ReadWriteCloser, error)

	mu                 sync.Mutex
	writeMu            sync.Mutex
	created            bool
	closed             bool
	dev                io.ReadWriteCloser
	mac                [6]byte
	inputSeq           uint8
	touchSeq           uint8
	lastInput          model.InputState
	lastMotion         model.Motion
	lastTouchpad       model.TouchpadState
	rumbleSeq          uint16
	leftTriggerActive  bool
	rightTriggerActive bool
	ltArmed            bool
	rtArmed            bool

	feedback  chan model.Feedback
	done      chan struct{}
	wg        sync.WaitGroup
	closeOnce sync.Once
}

// New creates a new DualSense /dev/uhid backend.
func New() *Backend {
	return newWithOpener(openLinuxUHIDDevice)
}

func newWithOpener(opener func() (io.ReadWriteCloser, error)) *Backend {
	return &Backend{
		openDevice: opener,
		ltArmed:    true,
		rtArmed:    true,
		feedback:   make(chan model.Feedback, feedbackBufferSize),
		done:       make(chan struct{}),
	}
}

func (b *Backend) Name() string { return backend.ModeDualSense }

func (b *Backend) Create(slot int, _ model.ClientCaps) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return fmt.Errorf("dualsense backend create: %w", backend.ErrClosed)
	}
	if b.created {
		return fmt.Errorf("dualsense backend create: %w", backend.ErrAlreadyCreated)
	}
	if slot < 0 || slot > 254 {
		return fmt.Errorf("dualsense backend create: %w: %d", backend.ErrInvalidSlot, slot)
	}

	dev, err := b.openDevice()
	if err != nil {
		return fmt.Errorf("dualsense backend create: %w", err)
	}

	mac := SlotMAC(slot)
	uniq := fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", mac[0], mac[1], mac[2], mac[3], mac[4], mac[5])
	req, err := encodeCreate2(create2Config{
		Name:       "DualSense Wireless Controller",
		Phys:       fmt.Sprintf("thumbwave/uhid%d", slot),
		Uniq:       uniq,
		Bus:        busUSB,
		Vendor:     DualSenseVendorID,
		Product:    DualSenseProductID,
		Version:    0x0100,
		Country:    0,
		Descriptor: USBDescriptor,
	})
	if err != nil {
		_ = dev.Close()
		return fmt.Errorf("dualsense backend create: %w", err)
	}

	b.dev = dev
	b.mac = mac
	b.created = true

	// Start reader before UHID_CREATE2 so synchronous hid-playstation UHID_GET_REPORT
	// probes never deadlock Create().
	b.wg.Add(1)
	go b.readLoop(dev, mac)

	if err := b.writeEvent(dev, req[:]); err != nil {
		_ = dev.Close()
		b.wg.Wait()
		b.dev = nil
		b.created = false
		return fmt.Errorf("dualsense backend create: write UHID_CREATE2: %w", err)
	}
	return nil
}

func (b *Backend) ApplyInput(s model.InputState) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return fmt.Errorf("dualsense backend apply input: %w", backend.ErrClosed)
	}
	if !b.created {
		b.mu.Unlock()
		return fmt.Errorf("dualsense backend apply input: %w", backend.ErrNotCreated)
	}
	b.lastInput = s
	b.updateTriggerEdgeLocked(s.LT, &b.ltArmed, b.leftTriggerActive, TriggerEffectIDLeft)
	b.updateTriggerEdgeLocked(s.RT, &b.rtArmed, b.rightTriggerActive, TriggerEffectIDRight)
	return b.sendReport01Locked("apply input")
}

func (b *Backend) ApplyMotion(m model.Motion) error {
	if err := m.Validate(); err != nil {
		return fmt.Errorf("dualsense backend apply motion: %w", err)
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return fmt.Errorf("dualsense backend apply motion: %w", backend.ErrClosed)
	}
	if !b.created {
		b.mu.Unlock()
		return fmt.Errorf("dualsense backend apply motion: %w", backend.ErrNotCreated)
	}
	b.lastMotion = m
	return b.sendReport01Locked("apply motion")
}

// ApplyTouchpad implements backend.TouchpadSink.
func (b *Backend) ApplyTouchpad(t model.TouchpadState) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return fmt.Errorf("dualsense backend apply touchpad: %w", backend.ErrClosed)
	}
	if !b.created {
		b.mu.Unlock()
		return fmt.Errorf("dualsense backend apply touchpad: %w", backend.ErrNotCreated)
	}
	b.lastTouchpad = t
	b.touchSeq++
	return b.sendReport01Locked("apply touchpad")
}

func (b *Backend) sendReport01Locked(op string) error {
	dev := b.dev
	seq := b.inputSeq
	b.inputSeq++
	report := EncodeInputReport01Full(b.lastInput, b.lastMotion, b.lastTouchpad, seq, b.touchSeq)
	b.mu.Unlock()

	ev, err := encodeInput2(report)
	if err != nil {
		return fmt.Errorf("dualsense backend %s: %w", op, err)
	}
	if err := b.writeEvent(dev, ev[:]); err != nil {
		return fmt.Errorf("dualsense backend %s: %w", op, err)
	}
	return nil
}

func (b *Backend) Feedback() <-chan model.Feedback {
	return b.feedback
}

func (b *Backend) Close() error {
	var closeErr error
	b.closeOnce.Do(func() {
		close(b.done)

		b.mu.Lock()
		b.closed = true
		dev := b.dev
		b.dev = nil
		b.mu.Unlock()

		if dev != nil {
			destroy := encodeDestroy()
			_ = b.writeEvent(dev, destroy[:])
			closeErr = dev.Close()
		}
		b.wg.Wait()
		close(b.feedback)
	})
	return closeErr
}

func (b *Backend) writeEvent(dev io.ReadWriteCloser, ev []byte) error {
	b.writeMu.Lock()
	defer b.writeMu.Unlock()
	_, err := dev.Write(ev)
	return err
}

func (b *Backend) emitFeedbackLocked(fb model.Feedback) {
	if b.closed {
		return
	}
	select {
	case b.feedback <- fb:
	default:
	}
}

func (b *Backend) nextRumbleSeqLocked() uint16 {
	b.rumbleSeq++
	return b.rumbleSeq
}

func (b *Backend) updateTriggerEdgeLocked(val uint8, armed *bool, active bool, effectID uint16) {
	if val < triggerRearmBelow {
		*armed = true
		return
	}
	if *armed && val >= triggerFireAt {
		*armed = false
		if active {
			b.emitFeedbackLocked(model.Feedback{
				Rumble: &model.RumbleEffect{
					Seq:      b.nextRumbleSeqLocked(),
					ID:       effectID,
					Op:       model.RumblePlay,
					Strong:   TriggerPulseStrong,
					Weak:     TriggerPulseWeak,
					Duration: TriggerPulseDuration,
				},
			})
		}
	}
}

func (b *Backend) readLoop(dev io.ReadWriteCloser, mac [6]byte) {
	defer b.wg.Done()

	var (
		buf   [uhidEventSize]byte
		state output02State
	)

	for {
		n, err := dev.Read(buf[:])
		if err != nil {
			select {
			case <-b.done:
				return
			default:
			}
			if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
				return
			}
			return
		}
		if n == 0 {
			continue
		}
		ev, err := decodeEvent(buf[:n])
		if err != nil {
			continue
		}
		b.handleEvent(dev, mac, ev, &state)
	}
}

type output02State struct {
	rumbleActive bool
	hasLightbar  bool
	lightbar     [3]uint8
	hasPlayerLED bool
	playerLED    uint8
}

func (b *Backend) handleEvent(dev io.ReadWriteCloser, mac [6]byte, ev uhidEvent, st *output02State) {
	switch ev.Type {
	case uhidGetReport:
		var data []byte
		var errCode uint16
		switch ev.RNum {
		case 0x05:
			data = BuildFeatureCalibration05()
		case 0x09:
			data = BuildFeaturePairingInfo09(mac)
		case 0x20:
			data = BuildFeatureFirmwareInfo20()
		default:
			errCode = uhidEIO
		}
		if reply, err := encodeGetReportReply(ev.ID, errCode, data); err == nil {
			_ = b.writeEvent(dev, reply[:])
		}

	case uhidSetReport:
		reply := encodeSetReportReply(ev.ID, 0)
		_ = b.writeEvent(dev, reply[:])

	case uhidOutput:
		if ev.RType != uhidOutputReport || len(ev.Data) == 0 || ev.Data[0] != 0x02 {
			return
		}
		out, err := ParseOutputReport02(ev.Data)
		if err != nil {
			return
		}
		b.handleOutput02(out, st)
	}
}

func (b *Backend) handleOutput02(out OutputReport02, st *output02State) {
	var rumbleFB *model.Feedback
	if out.HasRumble {
		if out.MotorLeft == 0 && out.MotorRight == 0 {
			if st.rumbleActive {
				st.rumbleActive = false
				rumbleFB = &model.Feedback{
					Rumble: &model.RumbleEffect{
						ID: 0,
						Op: model.RumbleStop,
					},
				}
			}
		} else {
			st.rumbleActive = true
			rumbleFB = &model.Feedback{
				Rumble: &model.RumbleEffect{
					ID:     0,
					Op:     model.RumblePlay,
					Strong: uint16(out.MotorLeft) * 257,
					Weak:   uint16(out.MotorRight) * 257,
				},
			}
		}
	} else if st.rumbleActive && out.ValidFlag0 == 0 && out.ValidFlag1 == 0 && out.ValidFlag2 == 0 &&
		out.MotorLeft == 0 && out.MotorRight == 0 {
		// Eden and Steam stop rumble by sending 0x02 with all valid flags cleared and L=0, R=0.
		st.rumbleActive = false
		rumbleFB = &model.Feedback{
			Rumble: &model.RumbleEffect{
				ID: 0,
				Op: model.RumbleStop,
			},
		}
	}

	var (
		lbPtr  *[3]uint8
		ledPtr *uint8
	)
	if out.HasLightbar && (!st.hasLightbar || st.lightbar != out.Lightbar) {
		st.hasLightbar = true
		st.lightbar = out.Lightbar
		lb := out.Lightbar
		lbPtr = &lb
	}
	if out.HasPlayerLEDs {
		masked := out.PlayerLEDs & 0x1f
		if !st.hasPlayerLED || st.playerLED != masked {
			st.hasPlayerLED = true
			st.playerLED = masked
			ledPtr = &masked
		}
	}

	b.mu.Lock()
	if out.HasLeftTrigger {
		b.leftTriggerActive = IsActiveTriggerMode(out.LeftTriggerMode)
	}
	if out.HasRightTrigger {
		b.rightTriggerActive = IsActiveTriggerMode(out.RightTriggerMode)
	}
	if rumbleFB != nil {
		rumbleFB.Rumble.Seq = b.nextRumbleSeqLocked()
		b.emitFeedbackLocked(*rumbleFB)
	}
	if lbPtr != nil || ledPtr != nil {
		b.emitFeedbackLocked(model.Feedback{
			Lightbar:  lbPtr,
			PlayerLED: ledPtr,
		})
	}
	b.mu.Unlock()
}
