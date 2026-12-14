package dualsense

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

type fakeUHIDRW struct {
	mu      sync.Mutex
	closed  bool
	writes  [][]byte
	readCh  chan []byte
	onWrite func([]byte)
}

func newFakeUHIDRW() *fakeUHIDRW {
	return &fakeUHIDRW{
		readCh: make(chan []byte, 32),
	}
}

func (f *fakeUHIDRW) Read(p []byte) (int, error) {
	pkt, ok := <-f.readCh
	if !ok {
		return 0, os.ErrClosed
	}
	n := copy(p, pkt)
	return n, nil
}

func (f *fakeUHIDRW) Write(p []byte) (int, error) {
	cp := append([]byte(nil), p...)
	f.mu.Lock()
	if f.closed {
		f.mu.Unlock()
		return 0, os.ErrClosed
	}
	f.writes = append(f.writes, cp)
	cb := f.onWrite
	f.mu.Unlock()

	if cb != nil {
		cb(cp)
	}
	return len(p), nil
}

func (f *fakeUHIDRW) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.readCh)
	}
	return nil
}

func (f *fakeUHIDRW) pushEvent(ev []byte) {
	f.mu.Lock()
	closed := f.closed
	f.mu.Unlock()
	if !closed {
		f.readCh <- ev
	}
}

func (f *fakeUHIDRW) writtenCopies() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([][]byte, len(f.writes))
	copy(out, f.writes)
	return out
}

func makeGetReportEvent(id uint32, rnum uint8) []byte {
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidGetReport)
	binary.LittleEndian.PutUint32(raw[4:8], id)
	raw[8] = rnum
	raw[9] = uhidFeatureReport
	return raw[:]
}

func makeOutput02Event(valid0, valid1, valid2, left, right uint8) []byte {
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidOutput)
	raw[4] = 0x02
	raw[5] = valid0
	raw[6] = valid1
	raw[7] = right
	raw[8] = left
	raw[4+39] = valid2
	binary.LittleEndian.PutUint16(raw[4100:4102], 48)
	raw[4102] = uhidOutputReport
	return raw[:]
}

func waitForCondition(t *testing.T, timeout time.Duration, fn func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if fn() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting: %s", msg)
}

func TestBackendStateGuards(t *testing.T) {
	be := newWithOpener(func() (io.ReadWriteCloser, error) {
		return newFakeUHIDRW(), nil
	})
	if be.Name() != "dualsense" {
		t.Fatalf("Name() = %q, want dualsense", be.Name())
	}

	if err := be.ApplyInput(model.NeutralInputState(0)); !errors.Is(err, backend.ErrNotCreated) {
		t.Fatalf("ApplyInput before Create = %v, want ErrNotCreated", err)
	}
	if err := be.ApplyMotion(model.Motion{}); !errors.Is(err, backend.ErrNotCreated) {
		t.Fatalf("ApplyMotion before Create = %v, want ErrNotCreated", err)
	}
	if err := be.Create(-1, model.ClientCaps{}); !errors.Is(err, backend.ErrInvalidSlot) {
		t.Fatalf("Create(-1) = %v, want ErrInvalidSlot", err)
	}
	if err := be.Create(255, model.ClientCaps{}); !errors.Is(err, backend.ErrInvalidSlot) {
		t.Fatalf("Create(255) = %v, want ErrInvalidSlot", err)
	}

	if err := be.Create(0, model.ClientCaps{}); err != nil {
		t.Fatalf("Create(0): %v", err)
	}
	if err := be.Create(0, model.ClientCaps{}); !errors.Is(err, backend.ErrAlreadyCreated) {
		t.Fatalf("second Create = %v, want ErrAlreadyCreated", err)
	}

	if err := be.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := be.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := be.Create(0, model.ClientCaps{}); !errors.Is(err, backend.ErrClosed) {
		t.Fatalf("Create after Close = %v, want ErrClosed", err)
	}
	if err := be.ApplyInput(model.NeutralInputState(0)); !errors.Is(err, backend.ErrClosed) {
		t.Fatalf("ApplyInput after Close = %v, want ErrClosed", err)
	}
}

func TestBackendCreateHandlesSynchronousGetReportsAndApplyInput(t *testing.T) {
	rw := newFakeUHIDRW()
	replies := make(chan []byte, 4)
	rw.onWrite = func(b []byte) {
		typ := binary.LittleEndian.Uint32(b[0:4])
		if typ == uhidCreate2 {
			// Simulate hid-playstation probing 0x05, 0x09, 0x20, and unknown 0x99 during Create.
			rw.pushEvent(makeGetReportEvent(1, 0x05))
			rw.pushEvent(makeGetReportEvent(2, 0x09))
			rw.pushEvent(makeGetReportEvent(3, 0x20))
			rw.pushEvent(makeGetReportEvent(4, 0x99))
		}
		if typ == uhidGetReportReply {
			replies <- b
		}
	}

	be := newWithOpener(func() (io.ReadWriteCloser, error) { return rw, nil })
	if err := be.Create(2, model.ClientCaps{}); err != nil {
		t.Fatalf("Create(2): %v", err)
	}
	defer func() { _ = be.Close() }()

	gotByID := make(map[uint32]struct {
		err  uint16
		size uint16
		data []byte
	})
	for range 4 {
		select {
		case rep := <-replies:
			id := binary.LittleEndian.Uint32(rep[4:8])
			errCode := binary.LittleEndian.Uint16(rep[8:10])
			size := binary.LittleEndian.Uint16(rep[10:12])
			gotByID[id] = struct {
				err  uint16
				size uint16
				data []byte
			}{err: errCode, size: size, data: rep[12 : 12+size]}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for UHID_GET_REPORT_REPLY")
		}
	}

	if gotByID[1].err != 0 || gotByID[1].size != 41 || gotByID[1].data[0] != 0x05 {
		t.Fatalf("0x05 reply = %+v", gotByID[1])
	}
	// Slot 2 -> MAC 02:54:48:55:4d:03 -> reversed first byte is 0x03.
	if gotByID[2].err != 0 || gotByID[2].size != 20 || gotByID[2].data[1] != 0x03 {
		t.Fatalf("0x09 reply = %+v", gotByID[2])
	}
	if gotByID[3].err != 0 || gotByID[3].size != 64 || gotByID[3].data[0] != 0x20 {
		t.Fatalf("0x20 reply = %+v", gotByID[3])
	}
	if gotByID[4].err != uhidEIO {
		t.Fatalf("unknown report err = %d, want %d", gotByID[4].err, uhidEIO)
	}

	if err := be.ApplyMotion(model.Motion{}); err != nil {
		t.Fatalf("ApplyMotion: %v", err)
	}
	if err := be.ApplyInput(model.InputState{Buttons: 1 << 0}); err != nil {
		t.Fatalf("ApplyInput 1: %v", err)
	}
	if err := be.ApplyInput(model.InputState{Buttons: 1 << 1}); err != nil {
		t.Fatalf("ApplyInput 2: %v", err)
	}

	var inputWrites [][]byte
	for _, w := range rw.writtenCopies() {
		if binary.LittleEndian.Uint32(w[0:4]) == uhidInput2 {
			inputWrites = append(inputWrites, w)
		}
	}
	if len(inputWrites) != 3 {
		t.Fatalf("len(inputWrites) = %d, want 3", len(inputWrites))
	}
	if inputWrites[1][6+7] != 1 || inputWrites[2][6+7] != 2 {
		t.Fatalf("input report seq = [%d %d], want [1 2]", inputWrites[1][6+7], inputWrites[2][6+7])
	}
}

func TestBackendOutput02RumbleAndEdenSteamStopSemantics(t *testing.T) {
	rw := newFakeUHIDRW()
	be := newWithOpener(func() (io.ReadWriteCloser, error) { return rw, nil })
	if err := be.Create(0, model.ClientCaps{}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	// 1. DualSense v2 rumble start: valid0=0x02, valid2=0x04, L=192, R=64.
	rw.pushEvent(makeOutput02Event(0x02, 0x00, 0x04, 192, 64))
	var fb model.Feedback
	select {
	case fb = <-be.Feedback():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for RumblePlay")
	}
	if fb.Rumble == nil || fb.Rumble.Op != model.RumblePlay || fb.Rumble.ID != 0 {
		t.Fatalf("unexpected feedback: %+v", fb.Rumble)
	}
	if fb.Rumble.Strong != uint16(192)*257 || fb.Rumble.Weak != uint16(64)*257 {
		t.Fatalf("strong/weak = %d/%d, want %d/%d", fb.Rumble.Strong, fb.Rumble.Weak, uint16(192)*257, uint16(64)*257)
	}

	// 2. Lightbar/PlayerLED update (flags=(00,14,00), L=0, R=0) while active emits Lightbar/LED without stopping rumble.
	rw.pushEvent(makeOutput02Event(0x00, 0x14, 0x00, 0, 0))
	select {
	case lbFb := <-be.Feedback():
		if lbFb.Rumble != nil {
			t.Fatalf("lightbar-only packet should not emit rumble stop, got %+v", lbFb.Rumble)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for lightbar feedback")
	}

	// 3. Eden/Steam rumble stop: flags=(00,00,00), L=0, R=0 while active -> RumbleStop.
	rw.pushEvent(makeOutput02Event(0x00, 0x00, 0x00, 0, 0))
	select {
	case fb = <-be.Feedback():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Eden/Steam RumbleStop")
	}
	if fb.Rumble == nil || fb.Rumble.Op != model.RumbleStop || fb.Rumble.ID != 0 {
		t.Fatalf("expected RumbleStop(ID=0), got %+v", fb.Rumble)
	}

	// 4. Duplicate flags=(00,00,00) when already inactive must NOT spam RumbleStop.
	rw.pushEvent(makeOutput02Event(0x00, 0x00, 0x00, 0, 0))
	select {
	case unexpected := <-be.Feedback():
		t.Fatalf("duplicate zero-flag packet should not emit RumbleStop, got %+v", unexpected)
	case <-time.After(25 * time.Millisecond):
	}

	// 5. Explicit evdev FF_RUMBLE stop: play then stop with flags=(02,00,04) L=0 R=0.
	rw.pushEvent(makeOutput02Event(0x02, 0x00, 0x04, 127, 127))
	<-be.Feedback()
	rw.pushEvent(makeOutput02Event(0x02, 0x00, 0x04, 0, 0))
	select {
	case fb = <-be.Feedback():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for evdev RumbleStop")
	}
	if fb.Rumble == nil || fb.Rumble.Op != model.RumbleStop {
		t.Fatalf("expected RumbleStop, got %+v", fb.Rumble)
	}

	// 6. Close writes UHID_DESTROY and closes Feedback() channel.
	if err := be.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	waitForCondition(t, time.Second, func() bool {
		for _, w := range rw.writtenCopies() {
			if binary.LittleEndian.Uint32(w[0:4]) == uhidDestroy {
				return true
			}
		}
		return false
	}, "UHID_DESTROY write")

	select {
	case _, ok := <-be.Feedback():
		if ok {
			t.Fatal("expected Feedback channel to be closed after Close()")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Feedback channel close")
	}
}

func makeLightbarOutput02Event(valid1, playerLED, r, g, b uint8) []byte {
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidOutput)
	raw[4] = 0x02
	raw[6] = valid1
	raw[4+44] = playerLED
	raw[4+45] = r
	raw[4+46] = g
	raw[4+47] = b
	binary.LittleEndian.PutUint16(raw[4100:4102], 48)
	raw[4102] = uhidOutputReport
	return raw[:]
}

func TestBackendApplyMotionAndTouchpadAndLightbarFeedback(t *testing.T) {
	rw := newFakeUHIDRW()
	be := newWithOpener(func() (io.ReadWriteCloser, error) { return rw, nil })
	if err := be.Create(0, model.ClientCaps{}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer func() { _ = be.Close() }()

	// Verify TouchpadSink interface satisfaction.
	var tpSink backend.TouchpadSink = be

	// 1. ApplyMotion writes IMU into UHID_INPUT2; non-finite float is rejected.
	if err := be.ApplyMotion(model.Motion{
		TimestampUs: 100,
		Accel:       [3]float32{0, 0, 9.80665},
		Gyro:        [3]float32{9.424778, 0, 0},
	}); err != nil {
		t.Fatalf("ApplyMotion: %v", err)
	}
	if err := be.ApplyTouchpad(model.TouchpadState{
		Contacts: [2]model.TouchpadContact{
			{Active: true, TrackingID: 2, X: 500, Y: 300},
		},
	}); err != nil {
		t.Fatalf("ApplyTouchpad: %v", err)
	}
	if err := tpSink.ApplyTouchpad(model.NeutralTouchpadState()); err != nil {
		t.Fatalf("ApplyTouchpad neutral: %v", err)
	}

	var inputWrites [][]byte
	for _, w := range rw.writtenCopies() {
		if binary.LittleEndian.Uint32(w[0:4]) == uhidInput2 {
			inputWrites = append(inputWrites, w)
		}
	}
	if len(inputWrites) != 3 {
		t.Fatalf("len(inputWrites) = %d, want 3", len(inputWrites))
	}
	// 2nd write preserves motion from 1st write while setting touch0 active.
	if inputWrites[1][6+33] != 0x02 {
		t.Fatalf("2nd write touch0 flags = 0x%02x, want 0x02", inputWrites[1][6+33])
	}
	// 3rd write resets touch0 to inactive (0x80).
	if inputWrites[2][6+33] != 0x80 {
		t.Fatalf("3rd write touch0 flags = 0x%02x, want 0x80", inputWrites[2][6+33])
	}

	// 2. Lightbar + Player LED validity-gated & change-only feedback.
	// Without valid_flag1 bits, must NOT emit.
	rw.pushEvent(makeLightbarOutput02Event(0x00, 0x04, 10, 20, 30))
	select {
	case fb := <-be.Feedback():
		t.Fatalf("unexpected feedback without valid_flag1: %+v", fb)
	case <-time.After(20 * time.Millisecond):
	}

	// With valid_flag1 = 0x14 (0x04 lightbar | 0x10 player LED), emits once.
	rw.pushEvent(makeLightbarOutput02Event(0x14, 0x25, 10, 20, 30))
	var fb model.Feedback
	select {
	case fb = <-be.Feedback():
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Lightbar/PlayerLED feedback")
	}
	if fb.Lightbar == nil || *fb.Lightbar != ([3]uint8{10, 20, 30}) {
		t.Fatalf("Lightbar = %v, want [10 20 30]", fb.Lightbar)
	}
	if fb.PlayerLED == nil || *fb.PlayerLED != 0x05 { // masked to 5 bits (& 0x1f)
		t.Fatalf("PlayerLED = %v, want 0x05", fb.PlayerLED)
	}

	// Duplicate identical packet must NOT re-emit.
	rw.pushEvent(makeLightbarOutput02Event(0x14, 0x25, 10, 20, 30))
	select {
	case dup := <-be.Feedback():
		t.Fatalf("duplicate lightbar/led packet should not emit, got %+v", dup)
	case <-time.After(20 * time.Millisecond):
	}
}

func makeTriggerOutput02Event(valid0, rtMode, ltMode uint8) []byte {
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidOutput)
	raw[4] = 0x02
	raw[5] = valid0
	raw[4+11] = rtMode
	raw[4+22] = ltMode
	binary.LittleEndian.PutUint16(raw[4100:4102], 48)
	raw[4102] = uhidOutputReport
	return raw[:]
}

func TestBackendAdaptiveTriggerRumblePulses(t *testing.T) {
	rw := newFakeUHIDRW()
	be := newWithOpener(func() (io.ReadWriteCloser, error) { return rw, nil })
	if err := be.Create(0, model.ClientCaps{}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	defer func() { _ = be.Close() }()

	var syncCounter uint8 = 1
	syncReadLoop := func() {
		t.Helper()
		syncCounter++
		rw.pushEvent(makeLightbarOutput02Event(0x04, 0, 0, 0, syncCounter))
		select {
		case fb := <-be.Feedback():
			if fb.Lightbar == nil || fb.Lightbar[2] != syncCounter {
				t.Fatalf("expected lightbar sync %d, got %+v", syncCounter, fb)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out syncing readLoop")
		}
	}

	expectNoFeedback := func() {
		t.Helper()
		select {
		case fb := <-be.Feedback():
			t.Fatalf("unexpected feedback: %+v", fb)
		case <-time.After(15 * time.Millisecond):
		}
	}

	expectPulse := func(wantID uint16, prevSeq uint16) uint16 {
		t.Helper()
		select {
		case fb := <-be.Feedback():
			if fb.Rumble == nil {
				t.Fatalf("expected rumble feedback, got %+v", fb)
			}
			r := fb.Rumble
			if r.ID != wantID || r.Op != model.RumblePlay ||
				r.Strong != TriggerPulseStrong || r.Weak != TriggerPulseWeak ||
				r.Duration != TriggerPulseDuration {
				t.Fatalf("rumble = %+v, want ID=0x%04x Op=Play Strong=0x%04x Weak=0x%04x Dur=%v",
					r, wantID, TriggerPulseStrong, TriggerPulseWeak, TriggerPulseDuration)
			}
			if prevSeq != 0 && int16(r.Seq-prevSeq) <= 0 {
				t.Fatalf("seq %d not strictly newer than %d", r.Seq, prevSeq)
			}
			return r.Seq
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for trigger pulse 0x%04x", wantID)
			return 0
		}
	}

	// 1. No trigger effect configured -> pulling LT/RT emits nothing.
	for _, v := range []uint8{0, 200, 0} {
		if err := be.ApplyInput(model.InputState{LT: v, RT: v}); err != nil {
			t.Fatalf("ApplyInput: %v", err)
		}
	}
	expectNoFeedback()

	// 2. Mode 0x00 (Off) and 0x05 (No Resistance) -> no pulse.
	rw.pushEvent(makeTriggerOutput02Event(0x0c, 0x05, 0x00))
	syncReadLoop()
	if err := be.ApplyInput(model.InputState{LT: 200, RT: 200}); err != nil {
		t.Fatalf("ApplyInput: %v", err)
	}
	expectNoFeedback()
	if err := be.ApplyInput(model.InputState{LT: 0, RT: 0}); err != nil {
		t.Fatalf("ApplyInput reset: %v", err)
	}

	// 3. Activate LT (0x01) and RT (0x02).
	rw.pushEvent(makeTriggerOutput02Event(0x0c, 0x02, 0x01))
	syncReadLoop()

	// Gradual LT pull: 0 -> 15 -> 20 -> 32 fires once at 32.
	for _, lt := range []uint8{0, 15, 20} {
		if err := be.ApplyInput(model.InputState{LT: lt}); err != nil {
			t.Fatalf("ApplyInput LT=%d: %v", lt, err)
		}
	}
	expectNoFeedback()
	if err := be.ApplyInput(model.InputState{LT: 32}); err != nil {
		t.Fatalf("ApplyInput LT=32: %v", err)
	}
	seq := expectPulse(TriggerEffectIDLeft, 0)

	// Holding / bouncing >= 16 must NOT re-arm or fire again.
	for _, lt := range []uint8{200, 20, 100, 16, 50} {
		if err := be.ApplyInput(model.InputState{LT: lt}); err != nil {
			t.Fatalf("ApplyInput LT=%d: %v", lt, err)
		}
	}
	expectNoFeedback()

	// Releasing < 16 (15) re-arms; pulling >= 32 (40) fires again with newer Seq.
	if err := be.ApplyInput(model.InputState{LT: 15}); err != nil {
		t.Fatalf("ApplyInput LT=15: %v", err)
	}
	if err := be.ApplyInput(model.InputState{LT: 40}); err != nil {
		t.Fatalf("ApplyInput LT=40: %v", err)
	}
	seq = expectPulse(TriggerEffectIDLeft, seq)

	// RT fires independently on 0xFF02.
	if err := be.ApplyInput(model.InputState{LT: 40, RT: 32}); err != nil {
		t.Fatalf("ApplyInput RT=32: %v", err)
	}
	seq = expectPulse(TriggerEffectIDRight, seq)

	// Unrelated 0x02 report (lightbar only, valid0=0) preserves active trigger states.
	syncReadLoop()
	if err := be.ApplyInput(model.InputState{LT: 0, RT: 0}); err != nil {
		t.Fatalf("ApplyInput release both: %v", err)
	}
	if err := be.ApplyInput(model.InputState{LT: 32}); err != nil {
		t.Fatalf("ApplyInput LT after unrelated 0x02: %v", err)
	}
	seq = expectPulse(TriggerEffectIDLeft, seq)

	// Clear LT only via valid0=0x08, mode=0x05; RT remains active.
	rw.pushEvent(makeTriggerOutput02Event(0x08, 0x00, 0x05))
	syncReadLoop()
	if err := be.ApplyInput(model.InputState{LT: 0, RT: 0}); err != nil {
		t.Fatalf("ApplyInput release both: %v", err)
	}
	if err := be.ApplyInput(model.InputState{LT: 50, RT: 50}); err != nil {
		t.Fatalf("ApplyInput LT+RT after LT cleared: %v", err)
	}
	seq = expectPulse(TriggerEffectIDRight, seq)
	expectNoFeedback()

	// Coexistence with main rumble ID=0x0000: Seq stays strictly monotonic.
	rw.pushEvent(makeOutput02Event(0x03, 0x00, 0x00, 100, 50))
	select {
	case fb := <-be.Feedback():
		if fb.Rumble == nil || fb.Rumble.ID != 0 || int16(fb.Rumble.Seq-seq) <= 0 {
			t.Fatalf("main rumble = %+v, want ID=0 Seq > %d", fb.Rumble, seq)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for main rumble")
	}

	// Concurrent ApplyInput + Close must be race-free.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := range 20 {
			lt := uint8(0)
			if i%2 == 1 {
				lt = 40
			}
			_ = be.ApplyInput(model.InputState{LT: lt, RT: lt})
		}
	}()
	_ = be.Close()
	<-done
}
