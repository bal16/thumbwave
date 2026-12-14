package dualsense

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestUHIDEventSizeMatchesKernelABI(t *testing.T) {
	// sizeof(struct uhid_event) on Linux x86_64/arm64 is 4376 bytes (4 + 4372).
	if uhidEventSize != 4376 {
		t.Fatalf("uhidEventSize = %d, want 4376", uhidEventSize)
	}
}

func TestEncodeCreate2(t *testing.T) {
	desc := []byte{0x05, 0x01, 0x09, 0x05, 0xc0}
	buf, err := encodeCreate2(create2Config{
		Name:       "DualSense Wireless Controller",
		Phys:       "thumbwave/uhid0",
		Uniq:       "02:54:48:55:4d:01",
		Bus:        busUSB,
		Vendor:     DualSenseVendorID,
		Product:    DualSenseProductID,
		Version:    0x0100,
		Country:    0,
		Descriptor: desc,
	})
	if err != nil {
		t.Fatalf("encodeCreate2: %v", err)
	}
	if len(buf) != uhidEventSize {
		t.Fatalf("len(buf) = %d, want %d", len(buf), uhidEventSize)
	}
	if got := binary.LittleEndian.Uint32(buf[0:4]); got != uhidCreate2 {
		t.Fatalf("type = %d, want %d", got, uhidCreate2)
	}
	if !bytes.HasPrefix(buf[4:132], []byte("DualSense Wireless Controller\x00")) {
		t.Fatalf("unexpected name bytes: %q", buf[4:40])
	}
	if !bytes.HasPrefix(buf[132:196], []byte("thumbwave/uhid0\x00")) {
		t.Fatalf("unexpected phys bytes: %q", buf[132:155])
	}
	if !bytes.HasPrefix(buf[196:260], []byte("02:54:48:55:4d:01\x00")) {
		t.Fatalf("unexpected uniq bytes: %q", buf[196:220])
	}
	if got := binary.LittleEndian.Uint16(buf[260:262]); got != uint16(len(desc)) {
		t.Fatalf("rd_size = %d, want %d", got, len(desc))
	}
	if got := binary.LittleEndian.Uint16(buf[262:264]); got != busUSB {
		t.Fatalf("bus = %d, want %d", got, busUSB)
	}
	if got := binary.LittleEndian.Uint32(buf[264:268]); got != DualSenseVendorID {
		t.Fatalf("vendor = 0x%x, want 0x%x", got, DualSenseVendorID)
	}
	if got := binary.LittleEndian.Uint32(buf[268:272]); got != DualSenseProductID {
		t.Fatalf("product = 0x%x, want 0x%x", got, DualSenseProductID)
	}
	if !bytes.Equal(buf[280:280+len(desc)], desc) {
		t.Fatalf("descriptor mismatch: %x", buf[280:280+len(desc)])
	}

	if _, err := encodeCreate2(create2Config{}); err == nil {
		t.Fatal("expected error for empty descriptor")
	}
	if _, err := encodeCreate2(create2Config{Descriptor: make([]byte, uhidDataMax+1)}); err == nil {
		t.Fatal("expected error for oversized descriptor")
	}
}

func TestEncodeInput2AndRepliesAndDestroy(t *testing.T) {
	payload := []byte{0x01, 0x80, 0x80}
	inBuf, err := encodeInput2(payload)
	if err != nil {
		t.Fatalf("encodeInput2: %v", err)
	}
	if got := binary.LittleEndian.Uint32(inBuf[0:4]); got != uhidInput2 {
		t.Fatalf("type = %d, want %d", got, uhidInput2)
	}
	if got := binary.LittleEndian.Uint16(inBuf[4:6]); got != uint16(len(payload)) {
		t.Fatalf("size = %d, want %d", got, len(payload))
	}
	if !bytes.Equal(inBuf[6:6+len(payload)], payload) {
		t.Fatalf("payload mismatch")
	}
	if _, err := encodeInput2(nil); err == nil {
		t.Fatal("expected error for empty input2 payload")
	}

	getReply, err := encodeGetReportReply(42, 0, []byte{0x05, 0xaa})
	if err != nil {
		t.Fatalf("encodeGetReportReply: %v", err)
	}
	if got := binary.LittleEndian.Uint32(getReply[0:4]); got != uhidGetReportReply {
		t.Fatalf("getReply type = %d, want %d", got, uhidGetReportReply)
	}
	if got := binary.LittleEndian.Uint32(getReply[4:8]); got != 42 {
		t.Fatalf("getReply id = %d, want 42", got)
	}
	if got := binary.LittleEndian.Uint16(getReply[8:10]); got != 0 {
		t.Fatalf("getReply err = %d, want 0", got)
	}
	if got := binary.LittleEndian.Uint16(getReply[10:12]); got != 2 {
		t.Fatalf("getReply size = %d, want 2", got)
	}
	if !bytes.Equal(getReply[12:14], []byte{0x05, 0xaa}) {
		t.Fatalf("getReply data = %x", getReply[12:14])
	}

	setReply := encodeSetReportReply(7, 5)
	if got := binary.LittleEndian.Uint32(setReply[0:4]); got != uhidSetReportReply {
		t.Fatalf("setReply type = %d, want %d", got, uhidSetReportReply)
	}
	if got := binary.LittleEndian.Uint32(setReply[4:8]); got != 7 {
		t.Fatalf("setReply id = %d, want 7", got)
	}
	if got := binary.LittleEndian.Uint16(setReply[8:10]); got != 5 {
		t.Fatalf("setReply err = %d, want 5", got)
	}

	destroy := encodeDestroy()
	if got := binary.LittleEndian.Uint32(destroy[0:4]); got != uhidDestroy {
		t.Fatalf("destroy type = %d, want %d", got, uhidDestroy)
	}
}

func TestDecodeEvent(t *testing.T) {
	// UHID_START
	var raw [uhidEventSize]byte
	binary.LittleEndian.PutUint32(raw[0:4], uhidStart)
	binary.LittleEndian.PutUint64(raw[4:12], 0x07)
	ev, err := decodeEvent(raw[:])
	if err != nil || ev.Type != uhidStart || ev.DevFlags != 0x07 {
		t.Fatalf("UHID_START decode = %+v, err=%v", ev, err)
	}

	// UHID_GET_REPORT
	raw = [uhidEventSize]byte{}
	binary.LittleEndian.PutUint32(raw[0:4], uhidGetReport)
	binary.LittleEndian.PutUint32(raw[4:8], 9)
	raw[8] = 0x05
	raw[9] = uhidFeatureReport
	ev, err = decodeEvent(raw[:10])
	if err != nil || ev.ID != 9 || ev.RNum != 0x05 || ev.RType != uhidFeatureReport {
		t.Fatalf("UHID_GET_REPORT decode = %+v, err=%v", ev, err)
	}

	// UHID_SET_REPORT
	raw = [uhidEventSize]byte{}
	binary.LittleEndian.PutUint32(raw[0:4], uhidSetReport)
	binary.LittleEndian.PutUint32(raw[4:8], 11)
	raw[8] = 0x02
	raw[9] = uhidOutputReport
	binary.LittleEndian.PutUint16(raw[10:12], 3)
	copy(raw[12:15], []byte{0x02, 0x01, 0x02})
	ev, err = decodeEvent(raw[:15])
	if err != nil || ev.ID != 11 || ev.RNum != 0x02 || !bytes.Equal(ev.Data, []byte{0x02, 0x01, 0x02}) {
		t.Fatalf("UHID_SET_REPORT decode = %+v, err=%v", ev, err)
	}

	// UHID_OUTPUT
	raw = [uhidEventSize]byte{}
	binary.LittleEndian.PutUint32(raw[0:4], uhidOutput)
	raw[4] = 0x02
	raw[5] = 0xaa
	binary.LittleEndian.PutUint16(raw[4100:4102], 48)
	raw[4102] = uhidOutputReport
	ev, err = decodeEvent(raw[:])
	if err != nil || ev.Type != uhidOutput || ev.RType != uhidOutputReport || len(ev.Data) != 48 || ev.Data[1] != 0xaa {
		t.Fatalf("UHID_OUTPUT decode = %+v, err=%v", ev, err)
	}

	// Short / invalid buffers
	if _, err := decodeEvent([]byte{1, 2}); err == nil {
		t.Fatal("expected error on 2-byte event")
	}
	if _, err := decodeEvent([]byte{uhidOutput, 0, 0, 0}); err == nil {
		t.Fatal("expected error on short UHID_OUTPUT")
	}
	if _, err := decodeEvent([]byte{uhidGetReport, 0, 0, 0}); err == nil {
		t.Fatal("expected error on short UHID_GET_REPORT")
	}
	if _, err := decodeEvent([]byte{uhidSetReport, 0, 0, 0}); err == nil {
		t.Fatal("expected error on short UHID_SET_REPORT")
	}
}
