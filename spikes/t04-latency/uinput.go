// PROTOTYPE (Phase 0 / T0.4): Throwaway minimal uinput wrapper (input emit only, no FF).
// Never import from host/ or android/. Linux x86_64 ABI reused from spikes/t01-uinput-ff.
package main

import (
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

const (
	busVirtual = 0x06

	evSyn = 0x00
	evKey = 0x01
	evAbs = 0x03

	synReport = 0x00
	btnSouth  = 0x130
	absX      = 0x00

	uiDevSetup   = 0x405c5503
	uiAbsSetup   = 0x401c5504
	uiDevCreate  = 0x5501
	uiDevDestroy = 0x5502
	uiSetEvBit   = 0x40045564
	uiSetKeyBit  = 0x40045565
	uiSetAbsBit  = 0x40045567
)

type inputEvent struct {
	Sec   int64
	Usec  int64
	Type  uint16
	Code  uint16
	Value int32
}

type inputID struct {
	Bustype uint16
	Vendor  uint16
	Product uint16
	Version uint16
}

type uinputSetup struct {
	ID           inputID
	Name         [80]byte
	FFEffectsMax uint32
}

type inputAbsinfo struct {
	Value      int32
	Minimum    int32
	Maximum    int32
	Fuzz       int32
	Flat       int32
	Resolution int32
}

type uinputAbsSetup struct {
	Code    uint16
	_       uint16 // padding
	Absinfo inputAbsinfo
}

func init() {
	checkSize := func(name string, got, want uintptr) {
		if got != want {
			panic(fmt.Sprintf("ABI mismatch: sizeof(%s)=%d, want %d", name, got, want))
		}
	}
	checkSize("input_event", unsafe.Sizeof(inputEvent{}), 24)
	checkSize("input_id", unsafe.Sizeof(inputID{}), 8)
	checkSize("uinput_setup", unsafe.Sizeof(uinputSetup{}), 92)
	checkSize("uinput_abs_setup", unsafe.Sizeof(uinputAbsSetup{}), 28)
}

func ioctl(fd, req, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

type minimalGamepad struct {
	file *os.File
}

func createMinimalGamepad() (*minimalGamepad, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/uinput: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
		}
	}()

	fd := f.Fd()
	for _, ev := range []uintptr{evSyn, evKey, evAbs} {
		if err := ioctl(fd, uiSetEvBit, ev); err != nil {
			return nil, fmt.Errorf("UI_SET_EVBIT(0x%x): %w", ev, err)
		}
	}
	if err := ioctl(fd, uiSetKeyBit, btnSouth); err != nil {
		return nil, fmt.Errorf("UI_SET_KEYBIT(BTN_SOUTH): %w", err)
	}
	if err := ioctl(fd, uiSetAbsBit, absX); err != nil {
		return nil, fmt.Errorf("UI_SET_ABSBIT(ABS_X): %w", err)
	}

	abs := uinputAbsSetup{
		Code: absX,
		Absinfo: inputAbsinfo{
			Minimum: -32768,
			Maximum: 32767,
		},
	}
	if err := ioctl(fd, uiAbsSetup, uintptr(unsafe.Pointer(&abs))); err != nil {
		return nil, fmt.Errorf("UI_ABS_SETUP(ABS_X): %w", err)
	}

	var setup uinputSetup
	setup.ID = inputID{
		Bustype: busVirtual,
		Vendor:  0x1209,
		Product: 0x0004,
		Version: 0x0001,
	}
	copy(setup.Name[:], "Thumbwave T0.4 Latency Spike (PROTOTYPE)")
	if err := ioctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&setup))); err != nil {
		return nil, fmt.Errorf("UI_DEV_SETUP: %w", err)
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		return nil, fmt.Errorf("UI_DEV_CREATE: %w", err)
	}

	ok = true
	return &minimalGamepad{file: f}, nil
}

// emitState writes BTN_SOUTH, ABS_X, and SYN_REPORT in a single write syscall.
func (g *minimalGamepad) emitState(btn uint8, lx int16) error {
	events := [3]inputEvent{
		{Type: evKey, Code: btnSouth, Value: int32(btn)},
		{Type: evAbs, Code: absX, Value: int32(lx)},
		{Type: evSyn, Code: synReport, Value: 0},
	}
	buf := (*[unsafe.Sizeof(events)]byte)(unsafe.Pointer(&events))[:]
	_, err := g.file.Write(buf)
	return err
}

func (g *minimalGamepad) close() error {
	_ = ioctl(g.file.Fd(), uiDevDestroy, 0)
	return g.file.Close()
}
