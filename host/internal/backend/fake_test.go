package backend_test

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

var _ backend.Backend = (*backend.Fake)(nil)

func TestFakeBackendLifecycleAndRecording(t *testing.T) {
	f := backend.NewFake("", 4)
	if f.Name() != "fake" {
		t.Fatalf("default Name() = %q, want %q", f.Name(), "fake")
	}

	// Operations before Create must fail.
	if err := f.ApplyInput(model.NeutralInputState(1)); !errors.Is(err, backend.ErrNotCreated) {
		t.Fatalf("ApplyInput before Create: got %v, want ErrNotCreated", err)
	}
	if err := f.ApplyMotion(model.Motion{}); !errors.Is(err, backend.ErrNotCreated) {
		t.Fatalf("ApplyMotion before Create: got %v, want ErrNotCreated", err)
	}

	// Negative slot must fail.
	if err := f.Create(-1, model.ClientCaps{}); !errors.Is(err, backend.ErrInvalidSlot) {
		t.Fatalf("Create(-1): got %v, want ErrInvalidSlot", err)
	}

	caps := model.ClientCaps{HasVibrator: true, HasAmplitudeControl: true, AndroidSDK: 34}
	if err := f.Create(0, caps); err != nil {
		t.Fatalf("Create(0): %v", err)
	}
	if f.Slot() != 0 || f.Caps() != caps {
		t.Fatalf("Slot/Caps mismatch: got slot=%d caps=%+v", f.Slot(), f.Caps())
	}

	// Second Create must fail.
	if err := f.Create(0, caps); !errors.Is(err, backend.ErrAlreadyCreated) {
		t.Fatalf("second Create: got %v, want ErrAlreadyCreated", err)
	}

	// Record inputs and motions.
	in1 := model.InputState{Seq: 1, Buttons: 0x01, LX: 1000}
	in2 := model.NeutralInputState(2)
	if err := f.ApplyInput(in1); err != nil {
		t.Fatalf("ApplyInput(1): %v", err)
	}
	if err := f.ApplyInput(in2); err != nil {
		t.Fatalf("ApplyInput(2): %v", err)
	}
	gotInputs := f.Inputs()
	if len(gotInputs) != 2 || gotInputs[0] != in1 || gotInputs[1] != in2 {
		t.Fatalf("Inputs() = %+v, want [%+v %+v]", gotInputs, in1, in2)
	}

	m1 := model.Motion{TimestampUs: 500, Accel: [3]float32{0, 9.5, 0}, Rotation: 1}
	if err := f.ApplyMotion(m1); err != nil {
		t.Fatalf("ApplyMotion(valid): %v", err)
	}
	if err := f.ApplyMotion(model.Motion{Accel: [3]float32{float32(math.NaN()), 0, 0}}); err == nil {
		t.Fatal("ApplyMotion(NaN): expected error")
	}
	gotMotions := f.Motions()
	if len(gotMotions) != 1 || gotMotions[0] != m1 {
		t.Fatalf("Motions() = %+v, want [%+v]", gotMotions, m1)
	}

	// Close is idempotent and rejects subsequent Apply calls.
	if err := f.Close(); err != nil {
		t.Fatalf("Close(): %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("second Close(): %v", err)
	}
	if !f.Closed() {
		t.Fatal("Closed() = false after Close()")
	}
	if err := f.ApplyInput(in1); !errors.Is(err, backend.ErrClosed) {
		t.Fatalf("ApplyInput after Close: got %v, want ErrClosed", err)
	}
	if err := f.ApplyMotion(m1); !errors.Is(err, backend.ErrClosed) {
		t.Fatalf("ApplyMotion after Close: got %v, want ErrClosed", err)
	}
}

func TestFakeBackendCreateErrorInjection(t *testing.T) {
	wantErr := errors.New("uinput permission denied")
	f := backend.NewFake("dualsense", 2)
	f.CreateErr = wantErr

	if err := f.Create(0, model.ClientCaps{}); !errors.Is(err, wantErr) {
		t.Fatalf("Create with CreateErr: got %v, want %v", err, wantErr)
	}
	if err := f.ApplyInput(model.NeutralInputState(1)); !errors.Is(err, backend.ErrNotCreated) {
		t.Fatalf("ApplyInput after failed Create: got %v, want ErrNotCreated", err)
	}
}

func TestFakeBackendFeedbackEmissionAndConcurrentClose(t *testing.T) {
	f := backend.NewFake("generic", 8)
	if err := f.Create(0, model.ClientCaps{HasVibrator: true}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	r := &model.RumbleEffect{Seq: 1, ID: 0, Op: model.RumblePlay, Strong: 0xffff, Duration: 200 * time.Millisecond}
	if !f.EmitFeedback(model.Feedback{Rumble: r}) {
		t.Fatal("EmitFeedback returned false on open buffered channel")
	}

	select {
	case got := <-f.Feedback():
		if got.Rumble == nil || *got.Rumble != *r {
			t.Fatalf("received feedback %+v, want %+v", got.Rumble, r)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Feedback")
	}

	// Concurrent EmitFeedback and Close must not race or panic.
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			f.EmitFeedback(model.Feedback{Rumble: r})
		}
	}()
	go func() {
		defer wg.Done()
		_ = f.Close()
	}()
	wg.Wait()

	// Feedback channel must drain and close cleanly.
	for range f.Feedback() {
	}
	if f.EmitFeedback(model.Feedback{Rumble: r}) {
		t.Fatal("EmitFeedback returned true after Close")
	}
}
