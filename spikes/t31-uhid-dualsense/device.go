package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
)

const uhidEIO = 5

type DeviceOptions struct {
	Name     string
	Phys     string
	Uniq     string
	MAC      [6]byte
	OnOutput func(DualSenseOutput)
	OnLog    func(string)
}

type Device struct {
	rwc     io.ReadWriteCloser
	opts    DeviceOptions
	writeMu sync.Mutex

	startOnce sync.Once
	closeOnce sync.Once
	done      chan struct{}
	wg        sync.WaitGroup
}

func Open(path string, opts DeviceOptions) (*Device, error) {
	f, err := os.OpenFile(path, os.O_RDWR|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return NewDevice(f, opts), nil
}

func NewDevice(rwc io.ReadWriteCloser, opts DeviceOptions) *Device {
	if opts.Name == "" {
		opts.Name = "DualSense Wireless Controller"
	}
	if opts.Phys == "" {
		opts.Phys = "thumbwave/uhid0"
	}
	if opts.MAC == ([6]byte{}) {
		opts.MAC = [6]byte{0x02, 0x54, 0x48, 0x55, 0x4d, 0x01}
	}
	if opts.Uniq == "" {
		m := opts.MAC
		opts.Uniq = fmt.Sprintf("%02x:%02x:%02x:%02x:%02x:%02x", m[0], m[1], m[2], m[3], m[4], m[5])
	}
	return &Device{
		rwc:  rwc,
		opts: opts,
		done: make(chan struct{}),
	}
}

func (d *Device) Create() error {
	d.startOnce.Do(func() {
		d.wg.Add(1)
		go d.readLoop()
	})

	req, err := EncodeCreate2(Create2Config{
		Name:       d.opts.Name,
		Phys:       d.opts.Phys,
		Uniq:       d.opts.Uniq,
		Bus:        busUSB,
		Vendor:     DualSenseVendorID,
		Product:    DualSenseProductID,
		Version:    0x0100,
		Country:    0,
		Descriptor: DualSenseUSBDescriptor,
	})
	if err != nil {
		return err
	}
	return d.writeEvent(req[:])
}

func (d *Device) SendInput(in DualSenseInput) error {
	report := EncodeInputReport01(in)
	ev, err := EncodeInput2(report)
	if err != nil {
		return err
	}
	return d.writeEvent(ev[:])
}

func (d *Device) Close() error {
	var closeErr error
	d.closeOnce.Do(func() {
		close(d.done)
		destroy := EncodeDestroy()
		_ = d.writeEvent(destroy[:])
		closeErr = d.rwc.Close()
		d.wg.Wait()
	})
	return closeErr
}

func (d *Device) writeEvent(ev []byte) error {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()
	_, err := d.rwc.Write(ev)
	return err
}

func (d *Device) logf(format string, args ...any) {
	if d.opts.OnLog != nil {
		d.opts.OnLog(fmt.Sprintf(format, args...))
	}
}

func (d *Device) readLoop() {
	defer d.wg.Done()
	var buf [uhidEventSize]byte
	for {
		n, err := d.rwc.Read(buf[:])
		if err != nil {
			select {
			case <-d.done:
				return
			default:
			}
			if errors.Is(err, io.EOF) || errors.Is(err, os.ErrClosed) {
				return
			}
			d.logf("uhid read error: %v", err)
			return
		}
		if n == 0 {
			continue
		}
		ev, err := DecodeEvent(buf[:n])
		if err != nil {
			d.logf("uhid decode error: %v", err)
			continue
		}
		d.handleEvent(ev)
	}
}

func (d *Device) handleEvent(ev UHIDEvent) {
	switch ev.Type {
	case uhidStart:
		d.logf("UHID_START dev_flags=0x%x", ev.DevFlags)
	case uhidStop:
		d.logf("UHID_STOP")
	case uhidOpen:
		d.logf("UHID_OPEN")
	case uhidClose:
		d.logf("UHID_CLOSE")
	case uhidGetReport:
		d.handleGetReport(ev)
	case uhidSetReport:
		d.logf("UHID_SET_REPORT id=%d rnum=0x%02x rtype=%d len=%d", ev.ID, ev.RNum, ev.RType, len(ev.Data))
		reply := EncodeSetReportReply(ev.ID, 0)
		if err := d.writeEvent(reply[:]); err != nil {
			d.logf("UHID_SET_REPORT_REPLY write error: %v", err)
		}
	case uhidOutput:
		if ev.RType != uhidOutputReport || len(ev.Data) == 0 || ev.Data[0] != 0x02 {
			var first uint8
			if len(ev.Data) > 0 {
				first = ev.Data[0]
			}
			d.logf("UHID_OUTPUT raw rtype=%d len=%d first=0x%02x", ev.RType, len(ev.Data), first)
			return
		}
		out, err := ParseOutputReport02(ev.Data)
		if err != nil {
			d.logf("output 0x02 parse error: %v", err)
			return
		}
		if d.opts.OnOutput != nil {
			d.opts.OnOutput(out)
		}
	}
}

func (d *Device) handleGetReport(ev UHIDEvent) {
	var data []byte
	var errCode uint16

	switch ev.RNum {
	case 0x05:
		data = BuildFeatureCalibration05()
	case 0x09:
		data = BuildFeaturePairingInfo09(d.opts.MAC)
	case 0x20:
		data = BuildFeatureFirmwareInfo20()
	default:
		errCode = uhidEIO
	}
	d.logf("UHID_GET_REPORT id=%d rnum=0x%02x rtype=%d -> err=%d len=%d", ev.ID, ev.RNum, ev.RType, errCode, len(data))
	reply, err := EncodeGetReportReply(ev.ID, errCode, data)
	if err != nil {
		d.logf("encode get_report_reply error: %v", err)
		return
	}
	if err := d.writeEvent(reply[:]); err != nil {
		d.logf("write get_report_reply error: %v", err)
	}
}
