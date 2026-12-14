package dualsense

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

const (
	feedbackBufferSize = 32
	uhidEIO            = 5
)

// Backend implements backend.Backend as a virtual Sony DualSense USB controller over /dev/uhid.
type Backend struct {
	openDevice func() (io.ReadWriteCloser, error)

	mu       sync.Mutex
	writeMu  sync.Mutex
	created  bool
	closed   bool
	dev      io.ReadWriteCloser
	mac      [6]byte
	inputSeq uint8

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
		feedback:   make(chan model.Feedback, feedbackBufferSize),
		done:       make(chan struct{}),
	}
}

func (b *Backend) Name() string { return "dualsense" }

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
	dev := b.dev
	seq := b.inputSeq
	b.inputSeq++
	b.mu.Unlock()

	report := EncodeInputReport01(s, seq)
	ev, err := encodeInput2(report)
	if err != nil {
		return fmt.Errorf("dualsense backend apply input: %w", err)
	}
	if err := b.writeEvent(dev, ev[:]); err != nil {
		return fmt.Errorf("dualsense backend apply input: %w", err)
	}
	return nil
}

func (b *Backend) ApplyMotion(_ model.Motion) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return fmt.Errorf("dualsense backend apply motion: %w", backend.ErrClosed)
	}
	if !b.created {
		return fmt.Errorf("dualsense backend apply motion: %w", backend.ErrNotCreated)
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

func (b *Backend) emitFeedback(fb model.Feedback) {
	select {
	case b.feedback <- fb:
	default:
	}
}

func (b *Backend) readLoop(dev io.ReadWriteCloser, mac [6]byte) {
	defer b.wg.Done()

	var (
		buf          [uhidEventSize]byte
		rumbleActive bool
		rumbleSeq    uint16
	)
	nextSeq := func() uint16 {
		rumbleSeq++
		return rumbleSeq
	}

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
		b.handleEvent(dev, mac, ev, &rumbleActive, nextSeq)
	}
}

func (b *Backend) handleEvent(dev io.ReadWriteCloser, mac [6]byte, ev uhidEvent, rumbleActive *bool, nextSeq func() uint16) {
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
		b.handleOutput02(out, rumbleActive, nextSeq)
	}
}

func (b *Backend) handleOutput02(out OutputReport02, rumbleActive *bool, nextSeq func() uint16) {
	if out.HasRumble {
		if out.MotorLeft == 0 && out.MotorRight == 0 {
			if *rumbleActive {
				*rumbleActive = false
				b.emitFeedback(model.Feedback{
					Rumble: &model.RumbleEffect{
						Seq: nextSeq(),
						ID:  0,
						Op:  model.RumbleStop,
					},
				})
			}
			return
		}
		*rumbleActive = true
		b.emitFeedback(model.Feedback{
			Rumble: &model.RumbleEffect{
				Seq:    nextSeq(),
				ID:     0,
				Op:     model.RumblePlay,
				Strong: uint16(out.MotorLeft) * 257,
				Weak:   uint16(out.MotorRight) * 257,
			},
		})
		return
	}

	// Eden and Steam stop rumble by sending 0x02 with all valid flags cleared and L=0, R=0.
	if *rumbleActive && out.ValidFlag0 == 0 && out.ValidFlag1 == 0 && out.ValidFlag2 == 0 &&
		out.MotorLeft == 0 && out.MotorRight == 0 {
		*rumbleActive = false
		b.emitFeedback(model.Feedback{
			Rumble: &model.RumbleEffect{
				Seq: nextSeq(),
				ID:  0,
				Op:  model.RumbleStop,
			},
		})
	}
}
