// PROTOTYPE (Phase 0 / T0.1): Throwaway thin uinput + Force Feedback ioctl wrapper.
// Never import from host/ or android/. Linux x86_64 ABI verified against <linux/uinput.h>.
package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// Linux input/uinput constants (verified from /usr/include/linux/uinput.h & input-event-codes.h).
const (
	busUSB     = 0x03
	busVirtual = 0x06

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

	btnSouth  = 0x130
	btnEast   = 0x131
	btnNorth  = 0x133
	btnWest   = 0x134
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

	uiDevSetup      = 0x405c5503
	uiAbsSetup      = 0x401c5504
	uiDevCreate     = 0x5501
	uiDevDestroy    = 0x5502
	uiSetEvBit      = 0x40045564
	uiSetKeyBit     = 0x40045565
	uiSetAbsBit     = 0x40045567
	uiSetFFBit      = 0x4004556b
	uiBeginFFUpload = 0xc06855c8
	uiEndFFUpload   = 0x406855c9
	uiBeginFFErase  = 0xc00c55ca
	uiEndFFErase    = 0x400c55cb
	uiGetSysname64  = 0x8040552c
	eviocSFF        = 0x40304580
	eviocRmFF       = 0x40044581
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

type uinputFFUpload struct {
	RequestID uint32
	Retval    int32
	Effect    ffEffect
	Old       ffEffect
}

type uinputFFErase struct {
	RequestID uint32
	Retval    int32
	EffectID  uint32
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
	checkSize("ff_effect", unsafe.Sizeof(ffEffect{}), 48)
	checkSize("uinput_ff_upload", unsafe.Sizeof(uinputFFUpload{}), 104)
	checkSize("uinput_ff_erase", unsafe.Sizeof(uinputFFErase{}), 12)
}

func ioctl(fd uintptr, req uintptr, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

type deviceIdentity struct {
	Name    string
	Bustype uint16
	Vendor  uint16
	Product uint16
	Version uint16
}

func identityFor(profile string) (deviceIdentity, error) {
	switch profile {
	case "x360":
		return deviceIdentity{
			Name:    "Microsoft X-Box 360 pad",
			Bustype: busUSB,
			Vendor:  0x045e,
			Product: 0x028e,
			Version: 0x0110,
		}, nil
	case "custom":
		return deviceIdentity{
			Name:    "Thumbwave Virtual Gamepad (PROTOTYPE)",
			Bustype: busVirtual,
			Vendor:  0x1209,
			Product: 0x0001,
			Version: 0x0001,
		}, nil
	default:
		return deviceIdentity{}, fmt.Errorf("unknown identity %q (use x360 or custom)", profile)
	}
}

type virtualGamepad struct {
	file      *os.File
	identity  deviceIdentity
	sysname   string
	eventPath string
}

func createVirtualGamepad(id deviceIdentity) (*virtualGamepad, error) {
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

	// Enable event types
	for _, ev := range []uintptr{evSyn, evKey, evAbs, evFF} {
		if err := ioctl(fd, uiSetEvBit, ev); err != nil {
			return nil, fmt.Errorf("UI_SET_EVBIT(0x%x): %w", ev, err)
		}
	}

	// Standard Xbox 360 gamepad buttons
	buttons := []uintptr{
		btnSouth, btnEast, btnNorth, btnWest,
		btnTL, btnTR, btnSelect, btnStart, btnMode,
		btnThumbL, btnThumbR,
	}
	for _, btn := range buttons {
		if err := ioctl(fd, uiSetKeyBit, btn); err != nil {
			return nil, fmt.Errorf("UI_SET_KEYBIT(0x%x): %w", btn, err)
		}
	}

	// Standard axes: dual sticks (-32768..32767), triggers (0..255), dpad hat (-1..1)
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
		if err := ioctl(fd, uiSetAbsBit, uintptr(axes[i].Code)); err != nil {
			return nil, fmt.Errorf("UI_SET_ABSBIT(0x%x): %w", axes[i].Code, err)
		}
		if err := ioctl(fd, uiAbsSetup, uintptr(unsafe.Pointer(&axes[i]))); err != nil {
			return nil, fmt.Errorf("UI_ABS_SETUP(0x%x): %w", axes[i].Code, err)
		}
	}

	// Enable Force Feedback (rumble + global gain)
	for _, ff := range []uintptr{ffRumble, ffGain} {
		if err := ioctl(fd, uiSetFFBit, ff); err != nil {
			return nil, fmt.Errorf("UI_SET_FFBIT(0x%x): %w", ff, err)
		}
	}

	var setup uinputSetup
	setup.ID = inputID{
		Bustype: id.Bustype,
		Vendor:  id.Vendor,
		Product: id.Product,
		Version: id.Version,
	}
	copy(setup.Name[:], id.Name)
	setup.FFEffectsMax = 16

	if err := ioctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&setup))); err != nil {
		return nil, fmt.Errorf("UI_DEV_SETUP: %w", err)
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		return nil, fmt.Errorf("UI_DEV_CREATE: %w", err)
	}

	var sysBuf [64]byte
	sysname := ""
	if err := ioctl(fd, uiGetSysname64, uintptr(unsafe.Pointer(&sysBuf[0]))); err == nil {
		sysname = strings.TrimRight(string(sysBuf[:]), "\x00")
	}

	eventPath := ""
	if sysname != "" {
		matches, _ := filepath.Glob(filepath.Join("/sys/devices/virtual/input", sysname, "event*"))
		if len(matches) > 0 {
			eventPath = filepath.Join("/dev/input", filepath.Base(matches[0]))
		}
	}

	ok = true
	return &virtualGamepad{
		file:      f,
		identity:  id,
		sysname:   sysname,
		eventPath: eventPath,
	}, nil
}

func (g *virtualGamepad) emit(evType, code uint16, value int32) error {
	ev := inputEvent{Type: evType, Code: code, Value: value}
	buf := (*[unsafe.Sizeof(inputEvent{})]byte)(unsafe.Pointer(&ev))[:]
	_, err := g.file.Write(buf)
	return err
}

func (g *virtualGamepad) sync() error {
	return g.emit(evSyn, synReport, 0)
}

func (g *virtualGamepad) readEvent() (inputEvent, error) {
	var buf [unsafe.Sizeof(inputEvent{})]byte
	n, err := g.file.Read(buf[:])
	if err != nil {
		return inputEvent{}, err
	}
	if n != len(buf) {
		return inputEvent{}, fmt.Errorf("short read: got %d bytes, want %d", n, len(buf))
	}
	return *(*inputEvent)(unsafe.Pointer(&buf[0])), nil
}

func (g *virtualGamepad) close() error {
	_ = ioctl(g.file.Fd(), uiDevDestroy, 0)
	return g.file.Close()
}
