package main

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestUHIDEventSize(t *testing.T) {
	if uhidEventSize != 4376 {
		t.Fatalf("uhidEventSize = %d, want 4376", uhidEventSize)
	}
}

func TestUHIDEncodeCreate2(t *testing.T) {
	rd := []byte{0x05, 0x01, 0x09, 0x05, 0xc0}
	buf, err := EncodeCreate2(Create2Config{
		Name:       "Wireless Controller",
		Phys:       "thumbwave/0",
		Uniq:       "00:11:22:33:44:55",
		Bus:        busUSB,
		Vendor:     0x054c,
		Product:    0x0ce6,
		Version:    0x0100,
		Country:    0,
		Descriptor: rd,
	})
	if err != nil {
		t.Fatalf("EncodeCreate2 failed: %v", err)
	}
	if len(buf) != uhidEventSize {
		t.Fatalf("len(buf) = %d, want %d", len(buf), uhidEventSize)
	}
	if got := binary.LittleEndian.Uint32(buf[0:4]); got != uhidCreate2 {
		t.Errorf("type = %d, want %d", got, uhidCreate2)
	}
	if got := string(bytes.TrimRight(buf[4:132], "\x00")); got != "Wireless Controller" {
		t.Errorf("name = %q, want %q", got, "Wireless Controller")
	}
	if got := string(bytes.TrimRight(buf[132:196], "\x00")); got != "thumbwave/0" {
		t.Errorf("phys = %q, want %q", got, "thumbwave/0")
	}
	if got := string(bytes.TrimRight(buf[196:260], "\x00")); got != "00:11:22:33:44:55" {
		t.Errorf("uniq = %q, want %q", got, "00:11:22:33:44:55")
	}
	if got := binary.LittleEndian.Uint16(buf[260:262]); got != uint16(len(rd)) {
		t.Errorf("rd_size = %d, want %d", got, len(rd))
	}
	if got := binary.LittleEndian.Uint16(buf[262:264]); got != busUSB {
		t.Errorf("bus = %d, want %d", got, busUSB)
	}
	if got := binary.LittleEndian.Uint32(buf[264:268]); got != 0x054c {
		t.Errorf("vendor = 0x%04x, want 0x054c", got)
	}
	if got := binary.LittleEndian.Uint32(buf[268:272]); got != 0x0ce6 {
		t.Errorf("product = 0x%04x, want 0x0ce6", got)
	}
	if got := binary.LittleEndian.Uint32(buf[272:276]); got != 0x0100 {
		t.Errorf("version = 0x%04x, want 0x0100", got)
	}
	if got := binary.LittleEndian.Uint32(buf[276:280]); got != 0 {
		t.Errorf("country = %d, want 0", got)
	}
	if !bytes.Equal(buf[280:280+len(rd)], rd) {
		t.Errorf("rd_data mismatch")
	}
}

func TestUHIDEncodeInput2(t *testing.T) {
	payload := []byte{0x01, 0x80, 0x80, 0x80, 0x80}
	buf, err := EncodeInput2(payload)
	if err != nil {
		t.Fatalf("EncodeInput2 failed: %v", err)
	}
	if len(buf) != uhidEventSize {
		t.Fatalf("len(buf) = %d, want %d", len(buf), uhidEventSize)
	}
	if got := binary.LittleEndian.Uint32(buf[0:4]); got != uhidInput2 {
		t.Errorf("type = %d, want %d", got, uhidInput2)
	}
	if got := binary.LittleEndian.Uint16(buf[4:6]); got != uint16(len(payload)) {
		t.Errorf("size = %d, want %d", got, len(payload))
	}
	if !bytes.Equal(buf[6:6+len(payload)], payload) {
		t.Errorf("data mismatch")
	}
}

func TestUHIDEncodeGetReportReply(t *testing.T) {
	data := []byte{0x05, 0xaa, 0xbb}
	buf, err := EncodeGetReportReply(42, 0, data)
	if err != nil {
		t.Fatalf("EncodeGetReportReply failed: %v", err)
	}
	if got := binary.LittleEndian.Uint32(buf[0:4]); got != uhidGetReportReply {
		t.Errorf("type = %d, want %d", got, uhidGetReportReply)
	}
	if got := binary.LittleEndian.Uint32(buf[4:8]); got != 42 {
		t.Errorf("id = %d, want 42", got)
	}
	if got := binary.LittleEndian.Uint16(buf[8:10]); got != 0 {
		t.Errorf("err = %d, want 0", got)
	}
	if got := binary.LittleEndian.Uint16(buf[10:12]); got != uint16(len(data)) {
		t.Errorf("size = %d, want %d", got, len(data))
	}
	if !bytes.Equal(buf[12:12+len(data)], data) {
		t.Errorf("data mismatch")
	}
}

func TestUHIDEncodeSetReportReplyAndDestroy(t *testing.T) {
	setReply := EncodeSetReportReply(7, 5)
	if got := binary.LittleEndian.Uint32(setReply[0:4]); got != uhidSetReportReply {
		t.Errorf("type = %d, want %d", got, uhidSetReportReply)
	}
	if got := binary.LittleEndian.Uint32(setReply[4:8]); got != 7 {
		t.Errorf("id = %d, want 7", got)
	}
	if got := binary.LittleEndian.Uint16(setReply[8:10]); got != 5 {
		t.Errorf("err = %d, want 5", got)
	}

	destroy := EncodeDestroy()
	if got := binary.LittleEndian.Uint32(destroy[0:4]); got != uhidDestroy {
		t.Errorf("destroy type = %d, want %d", got, uhidDestroy)
	}
}

func TestUHIDDecodeEvent(t *testing.T) {
	t.Run("UHID_START", func(t *testing.T) {
		var raw [uhidEventSize]byte
		binary.LittleEndian.PutUint32(raw[0:4], uhidStart)
		binary.LittleEndian.PutUint64(raw[4:12], 0x07)
		ev, err := DecodeEvent(raw[:])
		if err != nil {
			t.Fatalf("DecodeEvent failed: %v", err)
		}
		if ev.Type != uhidStart || ev.DevFlags != 0x07 {
			t.Fatalf("got %+v", ev)
		}
	})

	t.Run("UHID_GET_REPORT", func(t *testing.T) {
		var raw [uhidEventSize]byte
		binary.LittleEndian.PutUint32(raw[0:4], uhidGetReport)
		binary.LittleEndian.PutUint32(raw[4:8], 99)
		raw[8] = 0x05
		raw[9] = uhidFeatureReport
		ev, err := DecodeEvent(raw[:])
		if err != nil {
			t.Fatalf("DecodeEvent failed: %v", err)
		}
		if ev.Type != uhidGetReport || ev.ID != 99 || ev.RNum != 0x05 || ev.RType != uhidFeatureReport {
			t.Fatalf("got %+v", ev)
		}
	})

	t.Run("UHID_OUTPUT", func(t *testing.T) {
		var raw [uhidEventSize]byte
		binary.LittleEndian.PutUint32(raw[0:4], uhidOutput)
		raw[4] = 0x02
		raw[7] = 0x80
		raw[8] = 0x40
		binary.LittleEndian.PutUint16(raw[4100:4102], 48)
		raw[4102] = uhidOutputReport
		ev, err := DecodeEvent(raw[:])
		if err != nil {
			t.Fatalf("DecodeEvent failed: %v", err)
		}
		if ev.Type != uhidOutput || ev.RType != uhidOutputReport || len(ev.Data) != 48 || ev.Data[0] != 0x02 || ev.Data[3] != 0x80 || ev.Data[4] != 0x40 {
			t.Fatalf("got %+v (len=%d)", ev, len(ev.Data))
		}
	})

	t.Run("UHID_SET_REPORT", func(t *testing.T) {
		var raw [uhidEventSize]byte
		binary.LittleEndian.PutUint32(raw[0:4], uhidSetReport)
		binary.LittleEndian.PutUint32(raw[4:8], 13)
		raw[8] = 0x22
		raw[9] = uhidFeatureReport
		binary.LittleEndian.PutUint16(raw[10:12], 3)
		copy(raw[12:15], []byte{0x22, 0x01, 0x02})
		ev, err := DecodeEvent(raw[:])
		if err != nil {
			t.Fatalf("DecodeEvent failed: %v", err)
		}
		if ev.Type != uhidSetReport || ev.ID != 13 || ev.RNum != 0x22 || ev.RType != uhidFeatureReport || !bytes.Equal(ev.Data, []byte{0x22, 0x01, 0x02}) {
			t.Fatalf("got %+v", ev)
		}
	})
}
