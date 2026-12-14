package main

import (
	"encoding/binary"
	"io"
	"sync"
	"testing"
	"time"
)

type fakeUHIDKernel struct {
	readCh   chan []byte
	writeCh  chan []byte
	closedCh chan struct{}
	once     sync.Once
}

func newFakeUHIDKernel() *fakeUHIDKernel {
	return &fakeUHIDKernel{
		readCh:   make(chan []byte, 16),
		writeCh:  make(chan []byte, 16),
		closedCh: make(chan struct{}),
	}
}

func (f *fakeUHIDKernel) Read(p []byte) (int, error) {
	select {
	case <-f.closedCh:
		return 0, io.EOF
	case msg := <-f.readCh:
		n := copy(p, msg)
		return n, nil
	}
}

func (f *fakeUHIDKernel) Write(p []byte) (int, error) {
	select {
	case <-f.closedCh:
		return 0, io.ErrClosedPipe
	default:
	}
	cp := append([]byte(nil), p...)
	select {
	case f.writeCh <- cp:
		return len(p), nil
	case <-f.closedCh:
		return 0, io.ErrClosedPipe
	}
}

func (f *fakeUHIDKernel) Close() error {
	f.once.Do(func() { close(f.closedCh) })
	return nil
}

func (f *fakeUHIDKernel) pushGetReport(id uint32, rnum uint8) {
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidGetReport)
	binary.LittleEndian.PutUint32(raw[4:8], id)
	raw[8] = rnum
	raw[9] = uhidFeatureReport
	f.readCh <- raw[:]
}

func (f *fakeUHIDKernel) pushSetReport(id uint32, rnum uint8, data []byte) {
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidSetReport)
	binary.LittleEndian.PutUint32(raw[4:8], id)
	raw[8] = rnum
	raw[9] = uhidFeatureReport
	binary.LittleEndian.PutUint16(raw[10:12], uint16(len(data)))
	copy(raw[12:], data)
	f.readCh <- raw[:]
}

func (f *fakeUHIDKernel) pushOutput02(left, right, r, g, b, leds uint8) {
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidOutput)
	raw[4+0] = 0x02
	raw[4+1] = 0x03
	raw[4+2] = 0x14
	raw[4+3] = right
	raw[4+4] = left
	raw[4+44] = leds
	raw[4+45] = r
	raw[4+46] = g
	raw[4+47] = b
	binary.LittleEndian.PutUint16(raw[4100:4102], 48)
	raw[4102] = uhidOutputReport
	f.readCh <- raw[:]
}

func readWrittenEvent(t *testing.T, ch <-chan []byte) []byte {
	t.Helper()
	select {
	case msg := <-ch:
		return msg
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for device write")
		return nil
	}
}

func TestDeviceConcurrentCreateAndFeatureReports(t *testing.T) {
	fk := newFakeUHIDKernel()
	gotOut := make(chan DualSenseOutput, 4)
	dev := NewDevice(fk, DeviceOptions{
		MAC: [6]byte{0x02, 0xaa, 0xbb, 0xcc, 0xdd, 0xee},
		OnOutput: func(out DualSenseOutput) {
			gotOut <- out
		},
	})

	if err := dev.Create(); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	createMsg := readWrittenEvent(t, fk.writeCh)
	if typ := binary.LittleEndian.Uint32(createMsg[0:4]); typ != uhidCreate2 {
		t.Fatalf("expected UHID_CREATE2 (%d), got %d", uhidCreate2, typ)
	}

	// Simulate kernel synchronous feature report queries during hid-playstation probe.
	cases := []struct {
		id      uint32
		rnum    uint8
		wantErr uint16
		wantLen uint16
	}{
		{id: 1, rnum: 0x05, wantErr: 0, wantLen: 41},
		{id: 2, rnum: 0x09, wantErr: 0, wantLen: 20},
		{id: 3, rnum: 0x20, wantErr: 0, wantLen: 64},
		{id: 4, rnum: 0x99, wantErr: 5, wantLen: 0},
	}
	for _, tc := range cases {
		fk.pushGetReport(tc.id, tc.rnum)
		reply := readWrittenEvent(t, fk.writeCh)
		if typ := binary.LittleEndian.Uint32(reply[0:4]); typ != uhidGetReportReply {
			t.Fatalf("rnum 0x%02x: expected UHID_GET_REPORT_REPLY, got %d", tc.rnum, typ)
		}
		if gotID := binary.LittleEndian.Uint32(reply[4:8]); gotID != tc.id {
			t.Fatalf("rnum 0x%02x: reply id = %d, want %d", tc.rnum, gotID, tc.id)
		}
		if gotErr := binary.LittleEndian.Uint16(reply[8:10]); gotErr != tc.wantErr {
			t.Fatalf("rnum 0x%02x: reply err = %d, want %d", tc.rnum, gotErr, tc.wantErr)
		}
		if gotLen := binary.LittleEndian.Uint16(reply[10:12]); gotLen != tc.wantLen {
			t.Fatalf("rnum 0x%02x: reply size = %d, want %d", tc.rnum, gotLen, tc.wantLen)
		}
	}

	// Simulate UHID_SET_REPORT.
	fk.pushSetReport(5, 0x22, []byte{0x22, 0x01})
	setReply := readWrittenEvent(t, fk.writeCh)
	if typ := binary.LittleEndian.Uint32(setReply[0:4]); typ != uhidSetReportReply {
		t.Fatalf("expected UHID_SET_REPORT_REPLY, got %d", typ)
	}
	if gotID := binary.LittleEndian.Uint32(setReply[4:8]); gotID != 5 {
		t.Fatalf("set_report reply id = %d, want 5", gotID)
	}

	// Simulate UHID_OUTPUT 0x02.
	fk.pushOutput02(0x80, 0x40, 0x10, 0x20, 0x30, 0x04)
	select {
	case out := <-gotOut:
		if !out.HasRumble || out.MotorLeft != 0x80 || out.MotorRight != 0x40 ||
			!out.HasLightbar || out.Lightbar != [3]uint8{0x10, 0x20, 0x30} ||
			!out.HasPlayerLEDs || out.PlayerLEDs != 0x04 {
			t.Fatalf("unexpected OnOutput: %+v", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for OnOutput")
	}

	// SendInput should emit UHID_INPUT2.
	if err := dev.SendInput(DualSenseInput{LX: 0x80, LY: 0x80, RX: 0x80, RY: 0x80, DPad: DPadNeutral, Cross: true}); err != nil {
		t.Fatalf("SendInput failed: %v", err)
	}
	inMsg := readWrittenEvent(t, fk.writeCh)
	if typ := binary.LittleEndian.Uint32(inMsg[0:4]); typ != uhidInput2 {
		t.Fatalf("expected UHID_INPUT2, got %d", typ)
	}
	if sz := binary.LittleEndian.Uint16(inMsg[4:6]); sz != 64 {
		t.Fatalf("input2 size = %d, want 64", sz)
	}
	if inMsg[6] != 0x01 || inMsg[6+8]&0x20 == 0 {
		t.Fatalf("unexpected input report payload: reportID=0x%02x btn0=0x%02x", inMsg[6], inMsg[6+8])
	}

	if err := dev.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	destroyMsg := readWrittenEvent(t, fk.writeCh)
	if typ := binary.LittleEndian.Uint32(destroyMsg[0:4]); typ != uhidDestroy {
		t.Fatalf("expected UHID_DESTROY, got %d", typ)
	}
	// Idempotent Close.
	if err := dev.Close(); err != nil {
		t.Fatalf("second Close failed: %v", err)
	}
}
