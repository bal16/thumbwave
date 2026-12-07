//go:build linux && (amd64 || arm64 || riscv64 || loong64)

package generic

import (
	"encoding/binary"
	"fmt"
	"os"
	"syscall"
	"unsafe"
)

// Linux input/uinput constants (64-bit Linux ABI, <linux/uinput.h> and <linux/input-event-codes.h>).
const (
	uinputDevicePath = "/dev/uinput"
	ffEffectsMax     = 16

	busUSB = 0x03

	x360Name    = "Microsoft X-Box 360 pad"
	x360Vendor  = 0x045e
	x360Product = 0x028e
	x360Version = 0x0110

	evSyn    = 0x00
	evKey    = 0x01
	evAbs    = 0x03
	evFF     = 0x15
	evUinput = 0x101

	synReport = 0x00

	uiFFUpload = 1
	uiFFErase  = 2

	ffRumble = 0x50
	ffGain   = 0x60

	btnSouth  = 0x130 // BTN_A
	btnEast   = 0x131 // BTN_B
	btnNorth  = 0x133 // BTN_X
	btnWest   = 0x134 // BTN_Y
	btnTL     = 0x136
	btnTR     = 0x137
	btnSelect = 0x13a
	btnStart  = 0x13b
	btnMode   = 0x13c
	btnThumbL = 0x13d
	btnThumbR = 0x13e

	absX     = 0x00
	absY     = 0x01
	absZ     = 0x02
	absRX    = 0x03
	absRY    = 0x04
	absRZ    = 0x05
	absHat0X = 0x10
	absHat0Y = 0x11

	uiDevCreate     = 0x5501
	uiDevDestroy    = 0x5502
	uiDevSetup      = 0x405c5503
	uiAbsSetup      = 0x401c5504
	uiSetEvBit      = 0x40045564
	uiSetKeyBit     = 0x40045565
	uiSetAbsBit     = 0x40045567
	uiSetFFBit      = 0x4004556b
	uiBeginFFUpload = 0xc06855c8
	uiEndFFUpload   = 0x406855c9
	uiBeginFFErase  = 0xc00c55ca
	uiEndFFErase    = 0x400c55cb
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

type ffTrigger struct {
	Button   uint16
	Interval uint16
}

type ffReplay struct {
	Length uint16
	Delay  uint16
}

// ffEffect matches struct ff_effect on 64-bit Linux (48 bytes).
// Union u starts at offset 16 (8-byte aligned due to pointer in ff_periodic_effect).
type ffEffect struct {
	Type      uint16
	ID        int16
	Direction uint16
	Trigger   ffTrigger
	Replay    ffReplay
	_         uint16 // padding to align U to 8-byte boundary (offset 16)
	U         [32]byte
}

func (e *ffEffect) Rumble() (strong, weak uint16) {
	strong = binary.LittleEndian.Uint16(e.U[0:2])
	weak = binary.LittleEndian.Uint16(e.U[2:4])
	return strong, weak
}

func (e *ffEffect) SetRumble(strong, weak uint16) {
	binary.LittleEndian.PutUint16(e.U[0:2], strong)
	binary.LittleEndian.PutUint16(e.U[2:4], weak)
}

// uinputFFUpload matches struct uinput_ff_upload on 64-bit Linux (104 bytes).
type uinputFFUpload struct {
	RequestID uint32
	Retval    int32
	Effect    ffEffect
	Old       ffEffect
}

// uinputFFErase matches struct uinput_ff_erase on 64-bit Linux (12 bytes).
type uinputFFErase struct {
	RequestID uint32
	Retval    int32
	EffectID  uint32
}

func ioctlFile(f *os.File, req, arg uintptr) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var ioctlErr error
	if err := rc.Control(func(fd uintptr) {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
		if errno != 0 {
			ioctlErr = errno
		}
	}); err != nil {
		return err
	}
	return ioctlErr
}

// ioctlFilePtr converts ptr to uintptr only inside syscall.Syscall to obey Go unsafe.Pointer Rule 4.
func ioctlFilePtr(f *os.File, req uintptr, ptr unsafe.Pointer) error {
	rc, err := f.SyscallConn()
	if err != nil {
		return err
	}
	var ioctlErr error
	if err := rc.Control(func(fd uintptr) {
		_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(ptr))
		if errno != 0 {
			ioctlErr = errno
		}
	}); err != nil {
		return err
	}
	return ioctlErr
}

type linuxUinputDevice struct {
	file *os.File
}

func openLinuxUinputDevice() (uinputDevice, error) {
	f, err := os.OpenFile(uinputDevicePath, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", uinputDevicePath, err)
	}
	ok := false
	defer func() {
		if !ok {
			_ = f.Close()
		}
	}()

	for _, ev := range []uintptr{evSyn, evKey, evAbs, evFF} {
		if err := ioctlFile(f, uiSetEvBit, ev); err != nil {
			return nil, fmt.Errorf("UI_SET_EVBIT(0x%x): %w", ev, err)
		}
	}

	buttons := []uintptr{
		btnSouth, btnEast, btnNorth, btnWest,
		btnTL, btnTR, btnSelect, btnStart, btnMode,
		btnThumbL, btnThumbR,
	}
	for _, btn := range buttons {
		if err := ioctlFile(f, uiSetKeyBit, btn); err != nil {
			return nil, fmt.Errorf("UI_SET_KEYBIT(0x%x): %w", btn, err)
		}
	}

	axes := []uinputAbsSetup{
		{Code: absX, Absinfo: inputAbsinfo{Minimum: -32768, Maximum: 32767, Fuzz: 16, Flat: 128}},
		{Code: absY, Absinfo: inputAbsinfo{Minimum: -32768, Maximum: 32767, Fuzz: 16, Flat: 128}},
		{Code: absRX, Absinfo: inputAbsinfo{Minimum: -32768, Maximum: 32767, Fuzz: 16, Flat: 128}},
		{Code: absRY, Absinfo: inputAbsinfo{Minimum: -32768, Maximum: 32767, Fuzz: 16, Flat: 128}},
		{Code: absZ, Absinfo: inputAbsinfo{Minimum: 0, Maximum: 255}},
		{Code: absRZ, Absinfo: inputAbsinfo{Minimum: 0, Maximum: 255}},
		{Code: absHat0X, Absinfo: inputAbsinfo{Minimum: -1, Maximum: 1}},
		{Code: absHat0Y, Absinfo: inputAbsinfo{Minimum: -1, Maximum: 1}},
	}
	for i := range axes {
		if err := ioctlFile(f, uiSetAbsBit, uintptr(axes[i].Code)); err != nil {
			return nil, fmt.Errorf("UI_SET_ABSBIT(0x%x): %w", axes[i].Code, err)
		}
		if err := ioctlFilePtr(f, uiAbsSetup, unsafe.Pointer(&axes[i])); err != nil {
			return nil, fmt.Errorf("UI_ABS_SETUP(0x%x): %w", axes[i].Code, err)
		}
	}

	for _, ff := range []uintptr{ffRumble, ffGain} {
		if err := ioctlFile(f, uiSetFFBit, ff); err != nil {
			return nil, fmt.Errorf("UI_SET_FFBIT(0x%x): %w", ff, err)
		}
	}

	var setup uinputSetup
	setup.ID = inputID{
		Bustype: busUSB,
		Vendor:  x360Vendor,
		Product: x360Product,
		Version: x360Version,
	}
	copy(setup.Name[:], x360Name)
	setup.FFEffectsMax = ffEffectsMax

	if err := ioctlFilePtr(f, uiDevSetup, unsafe.Pointer(&setup)); err != nil {
		return nil, fmt.Errorf("UI_DEV_SETUP: %w", err)
	}
	if err := ioctlFile(f, uiDevCreate, 0); err != nil {
		return nil, fmt.Errorf("UI_DEV_CREATE: %w", err)
	}

	ok = true
	return &linuxUinputDevice{file: f}, nil
}

func (d *linuxUinputDevice) writeEvents(evs []inputEvent) error {
	if len(evs) == 0 {
		return nil
	}
	nbytes := len(evs) * int(unsafe.Sizeof(inputEvent{}))
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&evs[0])), nbytes)
	_, err := d.file.Write(buf)
	return err
}

func (d *linuxUinputDevice) readEvent() (inputEvent, error) {
	var ev inputEvent
	buf := unsafe.Slice((*byte)(unsafe.Pointer(&ev)), unsafe.Sizeof(ev))
	n, err := d.file.Read(buf)
	if err != nil {
		return inputEvent{}, err
	}
	if n != len(buf) {
		return inputEvent{}, fmt.Errorf("short uinput read: got %d bytes, want %d", n, len(buf))
	}
	return ev, nil
}

func (d *linuxUinputDevice) beginFFUpload(up *uinputFFUpload) error {
	return ioctlFilePtr(d.file, uiBeginFFUpload, unsafe.Pointer(up))
}

func (d *linuxUinputDevice) endFFUpload(up *uinputFFUpload) error {
	return ioctlFilePtr(d.file, uiEndFFUpload, unsafe.Pointer(up))
}

func (d *linuxUinputDevice) beginFFErase(er *uinputFFErase) error {
	return ioctlFilePtr(d.file, uiBeginFFErase, unsafe.Pointer(er))
}

func (d *linuxUinputDevice) endFFErase(er *uinputFFErase) error {
	return ioctlFilePtr(d.file, uiEndFFErase, unsafe.Pointer(er))
}

func (d *linuxUinputDevice) close() error {
	_ = ioctlFile(d.file, uiDevDestroy, 0)
	return d.file.Close()
}
