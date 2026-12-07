//go:build linux

package generic

import (
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

var _ backend.Backend = (*Backend)(nil)

type fakeDevice struct {
	mu       sync.Mutex
	written  [][]inputEvent
	events   chan inputEvent
	uploads  map[uint32]ffEffect
	erases   map[uint32]uint32
	closed   bool
	closeErr error
	writeErr error
}

func newFakeDevice() *fakeDevice {
	return &fakeDevice{
		events:  make(chan inputEvent, 32),
		uploads: make(map[uint32]ffEffect),
		erases:  make(map[uint32]uint32),
	}
}

func (d *fakeDevice) writeEvents(evs []inputEvent) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return io.ErrClosedPipe
	}
	if d.writeErr != nil {
		return d.writeErr
	}
	cp := append([]inputEvent(nil), evs...)
	d.written = append(d.written, cp)
	return nil
}

func (d *fakeDevice) readEvent() (inputEvent, error) {
	ev, ok := <-d.events
	if !ok {
		return inputEvent{}, io.EOF
	}
	return ev, nil
}

func (d *fakeDevice) beginFFUpload(up *uinputFFUpload) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	eff, ok := d.uploads[up.RequestID]
	if !ok {
		return errors.New("unknown upload request")
	}
	up.Effect = eff
	return nil
}

func (d *fakeDevice) endFFUpload(up *uinputFFUpload) error {
	return nil
}

func (d *fakeDevice) beginFFErase(er *uinputFFErase) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	id, ok := d.erases[er.RequestID]
	if !ok {
		return errors.New("unknown erase request")
	}
	er.EffectID = id
	return nil
}

func (d *fakeDevice) endFFErase(er *uinputFFErase) error {
	return nil
}

func (d *fakeDevice) close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.closed {
		d.closed = true
		close(d.events)
	}
	return d.closeErr
}

func (d *fakeDevice) queueUpload(reqID uint32, id int16, strong, weak, lengthMs, delayMs uint16) {
	var eff ffEffect
	eff.Type = ffRumble
	eff.ID = id
	eff.Replay = ffReplay{Length: lengthMs, Delay: delayMs}
	eff.SetRumble(strong, weak)

	d.mu.Lock()
	d.uploads[reqID] = eff
	d.mu.Unlock()

	d.events <- inputEvent{Type: evUinput, Code: uiFFUpload, Value: int32(reqID)}
}

func (d *fakeDevice) queueErase(reqID uint32, id uint32) {
	d.mu.Lock()
	d.erases[reqID] = id
	d.mu.Unlock()

	d.events <- inputEvent{Type: evUinput, Code: uiFFErase, Value: int32(reqID)}
}

func (d *fakeDevice) queueFF(code uint16, value int32) {
	d.events <- inputEvent{Type: evFF, Code: code, Value: value}
}

func (d *fakeDevice) lastBatch() []inputEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.written) == 0 {
		return nil
	}
	return d.written[len(d.written)-1]
}

func waitFeedback(t *testing.T, ch <-chan model.Feedback) model.Feedback {
	t.Helper()
	select {
	case fb, ok := <-ch:
		if !ok {
			t.Fatal("feedback channel closed unexpectedly")
		}
		return fb
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for feedback")
		return model.Feedback{}
	}
}

func assertNoFeedback(t *testing.T, ch <-chan model.Feedback) {
	t.Helper()
	select {
	case fb, ok := <-ch:
		if ok {
			t.Fatalf("unexpected feedback received: %+v", fb.Rumble)
		}
	case <-time.After(40 * time.Millisecond):
	}
}

func TestBackendLifecycle(t *testing.T) {
	dev := newFakeDevice()
	b := newWithOpener(func() (uinputDevice, error) { return dev, nil })

	if b.Name() != "generic" {
		t.Fatalf("Name() = %q, want %q", b.Name(), "generic")
	}

	if err := b.ApplyInput(model.NeutralInputState(1)); !errors.Is(err, backend.ErrNotCreated) {
		t.Fatalf("ApplyInput before Create = %v, want ErrNotCreated", err)
	}
	if err := b.ApplyMotion(model.Motion{}); !errors.Is(err, backend.ErrNotCreated) {
		t.Fatalf("ApplyMotion before Create = %v, want ErrNotCreated", err)
	}
	if err := b.Create(-1, model.ClientCaps{}); !errors.Is(err, backend.ErrInvalidSlot) {
		t.Fatalf("Create(-1) = %v, want ErrInvalidSlot", err)
	}

	if err := b.Create(0, model.ClientCaps{HasVibrator: true}); err != nil {
		t.Fatalf("Create(0): %v", err)
	}
	if err := b.Create(0, model.ClientCaps{}); !errors.Is(err, backend.ErrAlreadyCreated) {
		t.Fatalf("second Create = %v, want ErrAlreadyCreated", err)
	}

	// ApplyMotion is a no-op returning nil when created.
	if err := b.ApplyMotion(model.Motion{TimestampUs: 100}); err != nil {
		t.Fatalf("ApplyMotion when created = %v, want nil", err)
	}

	// Close is idempotent and closes Feedback().
	if err := b.Close(); err != nil {
		t.Fatalf("Close(): %v", err)
	}
	if err := b.Close(); err != nil {
		t.Fatalf("second Close(): %v", err)
	}
	if _, ok := <-b.Feedback(); ok {
		t.Fatal("Feedback() still open after Close()")
	}

	if err := b.Create(0, model.ClientCaps{}); !errors.Is(err, backend.ErrClosed) {
		t.Fatalf("Create after Close = %v, want ErrClosed", err)
	}
	if err := b.ApplyInput(model.NeutralInputState(2)); !errors.Is(err, backend.ErrClosed) {
		t.Fatalf("ApplyInput after Close = %v, want ErrClosed", err)
	}
	if err := b.ApplyMotion(model.Motion{}); !errors.Is(err, backend.ErrClosed) {
		t.Fatalf("ApplyMotion after Close = %v, want ErrClosed", err)
	}
}

func TestInputMappingButtonsAxesAndDpad(t *testing.T) {
	dev := newFakeDevice()
	b := newWithOpener(func() (uinputDevice, error) { return dev, nil })
	if err := b.Create(0, model.ClientCaps{}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer b.Close()

	// Press A (bit 0), X (bit 2), RB (bit 5), Start (bit 7), R3 (bit 10), D-pad Up (bit 11), D-pad Right (bit 14).
	in := model.InputState{
		Seq:     1,
		Buttons: (1 << 0) | (1 << 2) | (1 << 5) | (1 << 7) | (1 << 10) | (1 << 11) | (1 << 14),
		LX:      -32768,
		LY:      32767,
		RX:      1000,
		RY:      -2000,
		LT:      128,
		RT:      255,
	}
	if err := b.ApplyInput(in); err != nil {
		t.Fatalf("ApplyInput: %v", err)
	}

	batch := dev.lastBatch()
	if len(batch) == 0 {
		t.Fatal("expected events written")
	}
	last := batch[len(batch)-1]
	if last.Type != evSyn || last.Code != synReport || last.Value != 0 {
		t.Fatalf("last event = %+v, want SYN_REPORT", last)
	}

	gotKey := map[uint16]int32{}
	gotAbs := map[uint16]int32{}
	for _, ev := range batch {
		switch ev.Type {
		case evKey:
			gotKey[ev.Code] = ev.Value
		case evAbs:
			gotAbs[ev.Code] = ev.Value
		}
	}

	wantKeys := map[uint16]int32{
		btnSouth:  1,
		btnEast:   0,
		btnNorth:  1, // X
		btnWest:   0, // Y
		btnTL:     0,
		btnTR:     1,
		btnSelect: 0,
		btnStart:  1,
		btnMode:   0,
		btnThumbL: 0,
		btnThumbR: 1,
	}
	for code, want := range wantKeys {
		if gotKey[code] != want {
			t.Errorf("key 0x%x = %d, want %d", code, gotKey[code], want)
		}
	}

	wantAbs := map[uint16]int32{
		absX:     -32768,
		absY:     32767,
		absRX:    1000,
		absRY:    -2000,
		absZ:     128,
		absRZ:    255,
		absHat0X: 1,  // right
		absHat0Y: -1, // up
	}
	for code, want := range wantAbs {
		if gotAbs[code] != want {
			t.Errorf("abs 0x%x = %d, want %d", code, gotAbs[code], want)
		}
	}

	// Opposite D-pad directions cancel to 0.
	if err := b.ApplyInput(model.InputState{
		Seq:     2,
		Buttons: (1 << 11) | (1 << 12) | (1 << 13) | (1 << 14),
	}); err != nil {
		t.Fatalf("ApplyInput(opposite dpad): %v", err)
	}
	gotAbs = map[uint16]int32{}
	for _, ev := range dev.lastBatch() {
		if ev.Type == evAbs {
			gotAbs[ev.Code] = ev.Value
		}
	}
	if gotAbs[absHat0X] != 0 || gotAbs[absHat0Y] != 0 {
		t.Fatalf("opposite dpad hat = (%d, %d), want (0, 0)", gotAbs[absHat0X], gotAbs[absHat0Y])
	}
}

func TestForceFeedbackUploadPlayGainStopEraseAndEdgeCases(t *testing.T) {
	dev := newFakeDevice()
	b := newWithOpener(func() (uinputDevice, error) { return dev, nil })
	if err := b.Create(0, model.ClientCaps{HasVibrator: true}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer b.Close()

	// 1. Upload + Play at default 100% gain.
	dev.queueUpload(1, 0, 0xC000, 0x4000, 500, 10)
	dev.queueFF(0, 1)

	fb := waitFeedback(t, b.Feedback())
	if fb.Rumble == nil {
		t.Fatal("expected Rumble feedback")
	}
	if fb.Rumble.Op != model.RumblePlay || fb.Rumble.ID != 0 ||
		fb.Rumble.Strong != 0xC000 || fb.Rumble.Weak != 0x4000 ||
		fb.Rumble.Duration != 500*time.Millisecond || fb.Rumble.Delay != 10*time.Millisecond {
		t.Fatalf("unexpected play rumble: %+v", fb.Rumble)
	}
	seq1 := fb.Rumble.Seq

	// 2. FF_GAIN 50% while playing re-emits scaled rumble (or next play uses scaled gain).
	// Stop first, set gain to ~50% (0x8000), then play again to verify gain scaling.
	dev.queueFF(0, 0)
	fbStop := waitFeedback(t, b.Feedback())
	if fbStop.Rumble == nil || fbStop.Rumble.Op != model.RumbleStop || fbStop.Rumble.ID != 0 {
		t.Fatalf("unexpected stop rumble: %+v", fbStop.Rumble)
	}
	if fbStop.Rumble.Seq <= seq1 {
		t.Fatalf("expected monotonic seq > %d, got %d", seq1, fbStop.Rumble.Seq)
	}

	// 3. Idempotent stop: a second EV_FF stop (e.g., kernel ff-core pre-erase stop) while already idle emits nothing.
	dev.queueFF(0, 0)
	assertNoFeedback(t, b.Feedback())

	// 4. Gain scaling on subsequent play.
	dev.queueFF(ffGain, 0x8000)
	dev.queueFF(0, 1)
	fbScaled := waitFeedback(t, b.Feedback())
	wantStrong := uint16(uint32(0xC000) * 0x8000 / 0xffff)
	wantWeak := uint16(uint32(0x4000) * 0x8000 / 0xffff)
	if fbScaled.Rumble == nil || fbScaled.Rumble.Op != model.RumblePlay ||
		fbScaled.Rumble.Strong != wantStrong || fbScaled.Rumble.Weak != wantWeak {
		t.Fatalf("scaled rumble = %+v, want strong=0x%04x weak=0x%04x", fbScaled.Rumble, wantStrong, wantWeak)
	}

	// 5. Erase while playing stops and deletes effect; subsequent play on erased ID is ignored.
	dev.queueFF(0, 0)
	_ = waitFeedback(t, b.Feedback())
	dev.queueErase(2, 0)
	dev.queueFF(0, 1)
	assertNoFeedback(t, b.Feedback())

	// 6. SDL2/Eden/Steam zero-magnitude FF_PLAY emits RumbleStop.
	dev.queueUpload(3, 1, 0, 0, 200, 0)
	dev.queueFF(1, 1)
	fbZero := waitFeedback(t, b.Feedback())
	if fbZero.Rumble == nil || fbZero.Rumble.Op != model.RumbleStop || fbZero.Rumble.ID != 1 {
		t.Fatalf("zero-magnitude play = %+v, want RumbleStop for ID 1", fbZero.Rumble)
	}
}

func TestFeedbackNonBlockingWhenBufferFullAndConcurrentClose(t *testing.T) {
	dev := newFakeDevice()
	b := newWithOpener(func() (uinputDevice, error) { return dev, nil })
	if err := b.Create(0, model.ClientCaps{HasVibrator: true}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	dev.queueUpload(1, 0, 0xffff, 0xffff, 100, 0)
	// Flood more FF play events than Feedback() buffer capacity without draining.
	for i := 0; i < feedbackBufferSize*3; i++ {
		dev.queueFF(0, 1)
	}

	// Concurrent ApplyInput and Close must not deadlock, race, or panic.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_ = b.ApplyInput(model.NeutralInputState(uint16(i)))
		}
	}()
	go func() {
		defer wg.Done()
		_ = b.Close()
	}()
	wg.Wait()

	// Drain Feedback() and ensure it closes cleanly.
	for range b.Feedback() {
	}
}
