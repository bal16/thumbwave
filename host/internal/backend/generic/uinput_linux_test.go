//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package generic

import (
	"errors"
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/bal16/thumbwave/host/internal/model"
)

func TestLinuxKernelABISizesAndIoctls(t *testing.T) {
	sizes := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"input_event", unsafe.Sizeof(inputEvent{}), 24},
		{"input_id", unsafe.Sizeof(inputID{}), 8},
		{"uinput_setup", unsafe.Sizeof(uinputSetup{}), 92},
		{"uinput_abs_setup", unsafe.Sizeof(uinputAbsSetup{}), 28},
		{"ff_effect", unsafe.Sizeof(ffEffect{}), 48},
		{"uinput_ff_upload", unsafe.Sizeof(uinputFFUpload{}), 104},
		{"uinput_ff_erase", unsafe.Sizeof(uinputFFErase{}), 12},
	}
	for _, tc := range sizes {
		if tc.got != tc.want {
			t.Errorf("sizeof(%s) = %d, want %d", tc.name, tc.got, tc.want)
		}
	}

	ioctls := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"UI_DEV_CREATE", uiDevCreate, 0x5501},
		{"UI_DEV_DESTROY", uiDevDestroy, 0x5502},
		{"UI_DEV_SETUP", uiDevSetup, 0x405c5503},
		{"UI_ABS_SETUP", uiAbsSetup, 0x401c5504},
		{"UI_SET_EVBIT", uiSetEvBit, 0x40045564},
		{"UI_SET_KEYBIT", uiSetKeyBit, 0x40045565},
		{"UI_SET_ABSBIT", uiSetAbsBit, 0x40045567},
		{"UI_SET_FFBIT", uiSetFFBit, 0x4004556b},
		{"UI_BEGIN_FF_UPLOAD", uiBeginFFUpload, 0xc06855c8},
		{"UI_END_FF_UPLOAD", uiEndFFUpload, 0x406855c9},
		{"UI_BEGIN_FF_ERASE", uiBeginFFErase, 0xc00c55ca},
		{"UI_END_FF_ERASE", uiEndFFErase, 0x400c55cb},
	}
	for _, tc := range ioctls {
		if tc.got != tc.want {
			t.Errorf("%s = 0x%x, want 0x%x", tc.name, tc.got, tc.want)
		}
	}
}

func TestLiveUinputSmoke(t *testing.T) {
	b := New()
	err := b.Create(0, model.ClientCaps{HasVibrator: true})
	if err != nil {
		if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) ||
			errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EPERM) {
			t.Skipf("skipping live /dev/uinput smoke test: %v", err)
		}
		t.Fatalf("Create failed unexpectedly: %v", err)
	}
	defer func() {
		if cerr := b.Close(); cerr != nil {
			t.Errorf("Close failed: %v", cerr)
		}
	}()

	if err := b.ApplyInput(model.InputState{
		Seq:     1,
		Buttons: 1 << 0, // A
		LX:      12345,
		LY:      -12345,
		LT:      200,
	}); err != nil {
		t.Fatalf("ApplyInput(pressed): %v", err)
	}
	if err := b.ApplyInput(model.NeutralInputState(2)); err != nil {
		t.Fatalf("ApplyInput(neutral): %v", err)
	}
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	select {
	case _, ok := <-b.Feedback():
		if ok {
			t.Fatal("expected Feedback channel to be closed after Close()")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for Feedback channel to close")
	}
}
