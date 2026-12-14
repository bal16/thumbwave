package dualsense

import (
	"encoding/binary"
	"testing"

	"github.com/bal16/thumbwave/host/internal/model"
)

func TestUSBDescriptorAndFeatureReports(t *testing.T) {
	if len(USBDescriptor) != 273 {
		t.Fatalf("len(USBDescriptor) = %d, want 273", len(USBDescriptor))
	}

	mac0 := SlotMAC(0)
	mac1 := SlotMAC(1)
	if mac0 == mac1 {
		t.Fatalf("SlotMAC(0) == SlotMAC(1) == %x, want unique per slot", mac0)
	}
	if mac0 != ([6]byte{0x02, 0x54, 0x48, 0x55, 0x4d, 0x01}) {
		t.Fatalf("SlotMAC(0) = %x, want 025448554d01", mac0)
	}

	cal := BuildFeatureCalibration05()
	if len(cal) != 41 || cal[0] != 0x05 {
		t.Fatalf("calibration len=%d id=0x%02x, want 41 and 0x05", len(cal), cal[0])
	}
	if got := int16(binary.LittleEndian.Uint16(cal[19:21])); got != 540 {
		t.Fatalf("gyro_speed_plus = %d, want 540", got)
	}
	if got := int16(binary.LittleEndian.Uint16(cal[21:23])); got != 540 {
		t.Fatalf("gyro_speed_minus = %d, want 540", got)
	}

	pair := BuildFeaturePairingInfo09(mac0)
	if len(pair) != 20 || pair[0] != 0x09 {
		t.Fatalf("pairing info len=%d id=0x%02x, want 20 and 0x09", len(pair), pair[0])
	}
	wantRev := []byte{0x01, 0x4d, 0x55, 0x48, 0x54, 0x02}
	for i, b := range wantRev {
		if pair[1+i] != b {
			t.Fatalf("pairing MAC byte[%d] = 0x%02x, want 0x%02x", i, pair[1+i], b)
		}
	}

	fw := BuildFeatureFirmwareInfo20()
	if len(fw) != 64 || fw[0] != 0x20 {
		t.Fatalf("firmware info len=%d id=0x%02x, want 64 and 0x20", len(fw), fw[0])
	}
	if got := binary.LittleEndian.Uint32(fw[24:28]); got != 0x00000100 {
		t.Fatalf("hw_version = 0x%x, want 0x100", got)
	}
	if got := binary.LittleEndian.Uint32(fw[28:32]); got != 0x00010000 {
		t.Fatalf("fw_version = 0x%x, want 0x10000", got)
	}
	if got := binary.LittleEndian.Uint16(fw[44:46]); got != 0x0356 {
		t.Fatalf("update_version = 0x%x, want 0x0356", got)
	}
}

func TestEncodeInputReport01NeutralAndSticksAndTriggers(t *testing.T) {
	neutral := EncodeInputReport01(model.NeutralInputState(0), 7)
	if len(neutral) != 64 || neutral[0] != 0x01 {
		t.Fatalf("len=%d id=0x%02x, want 64 and 0x01", len(neutral), neutral[0])
	}
	if neutral[1] != 128 || neutral[2] != 128 || neutral[3] != 128 || neutral[4] != 128 {
		t.Fatalf("neutral sticks = %v, want [128 128 128 128]", neutral[1:5])
	}
	if neutral[5] != 0 || neutral[6] != 0 {
		t.Fatalf("neutral triggers = %v, want [0 0]", neutral[5:7])
	}
	if neutral[7] != 7 {
		t.Fatalf("seq = %d, want 7", neutral[7])
	}
	if neutral[8] != DPadNeutral || neutral[9] != 0 || neutral[10] != 0 {
		t.Fatalf("neutral buttons = [%02x %02x %02x], want [08 00 00]", neutral[8], neutral[9], neutral[10])
	}
	if neutral[33] != 0x80 || neutral[37] != 0x80 {
		t.Fatalf("touchpad inactive flags = [0x%02x 0x%02x], want [0x80 0x80]", neutral[33], neutral[37])
	}
	if neutral[53] != 0x2a {
		t.Fatalf("battery = 0x%02x, want 0x2a", neutral[53])
	}

	stickCases := []struct {
		in   int16
		want uint8
	}{
		{-32768, 0},
		{0, 128},
		{32767, 255},
	}
	for _, tc := range stickCases {
		rep := EncodeInputReport01(model.InputState{LX: tc.in, LY: tc.in, RX: tc.in, RY: tc.in}, 0)
		if rep[1] != tc.want || rep[2] != tc.want || rep[3] != tc.want || rep[4] != tc.want {
			t.Fatalf("stick %d -> %v, want %d", tc.in, rep[1:5], tc.want)
		}
	}

	trig := EncodeInputReport01(model.InputState{LT: 120, RT: 255}, 1)
	if trig[5] != 120 || trig[6] != 255 {
		t.Fatalf("triggers = [%d %d], want [120 255]", trig[5], trig[6])
	}
	if trig[9]&0x0c != 0x0c {
		t.Fatalf("L2Btn/R2Btn bits = 0x%02x, want 0x0c set when LT/RT > 0", trig[9]&0x0c)
	}
}

func TestEncodeInputReport01ButtonsAndDPad(t *testing.T) {
	// Test all button bits from docs/PROTOCOL.md Section 3.7.
	btnCases := []struct {
		name    string
		bit     uint32
		byteIdx int
		mask    uint8
	}{
		{"Cross(A)", 1 << 0, 8, 0x20},
		{"Circle(B)", 1 << 1, 8, 0x40},
		{"Square(X)", 1 << 2, 8, 0x10},
		{"Triangle(Y)", 1 << 3, 8, 0x80},
		{"L1(LB)", 1 << 4, 9, 0x01},
		{"R1(RB)", 1 << 5, 9, 0x02},
		{"Create(Back)", 1 << 6, 9, 0x10},
		{"Options(Start)", 1 << 7, 9, 0x20},
		{"PS(Guide)", 1 << 8, 10, 0x01},
		{"L3", 1 << 9, 9, 0x40},
		{"R3", 1 << 10, 9, 0x80},
		{"TouchpadClick", 1 << 15, 10, 0x02},
		{"Create(Share)", 1 << 16, 9, 0x10},
	}
	for _, tc := range btnCases {
		rep := EncodeInputReport01(model.InputState{Buttons: tc.bit}, 0)
		if rep[tc.byteIdx]&tc.mask == 0 {
			t.Errorf("%s: byte[%d]=0x%02x missing mask 0x%02x", tc.name, tc.byteIdx, rep[tc.byteIdx], tc.mask)
		}
	}

	const (
		up    uint32 = 1 << 11
		down  uint32 = 1 << 12
		left  uint32 = 1 << 13
		right uint32 = 1 << 14
	)
	dpadCases := []struct {
		name    string
		buttons uint32
		want    uint8
	}{
		{"Neutral", 0, DPadNeutral},
		{"Up", up, DPadUp},
		{"UpRight", up | right, DPadUpRight},
		{"Right", right, DPadRight},
		{"DownRight", down | right, DPadDownRight},
		{"Down", down, DPadDown},
		{"DownLeft", down | left, DPadDownLeft},
		{"Left", left, DPadLeft},
		{"UpLeft", up | left, DPadUpLeft},
		{"Up+Down cancel", up | down, DPadNeutral},
		{"Left+Right cancel", left | right, DPadNeutral},
	}
	for _, tc := range dpadCases {
		rep := EncodeInputReport01(model.InputState{Buttons: tc.buttons}, 0)
		if got := rep[8] & 0x0f; got != tc.want {
			t.Errorf("dpad %s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestParseOutputReport02(t *testing.T) {
	// DualSense v2 rumble (valid_flag0=0x02, valid_flag2=0x04 at data[39]).
	pkt := make([]byte, 48)
	pkt[0] = 0x02
	pkt[1] = 0x02
	pkt[3] = 64  // motor_right (weak)
	pkt[4] = 192 // motor_left (strong)
	pkt[39] = 0x04

	out, err := ParseOutputReport02(pkt)
	if err != nil {
		t.Fatalf("ParseOutputReport02: %v", err)
	}
	if !out.HasRumble || out.MotorLeft != 192 || out.MotorRight != 64 {
		t.Fatalf("unexpected v2 rumble parse: %+v", out)
	}

	// Legacy valid_flag0=0x01 also accepted.
	pkt[1] = 0x01
	pkt[39] = 0x00
	out, err = ParseOutputReport02(pkt)
	if err != nil || !out.HasRumble {
		t.Fatalf("expected HasRumble=true for valid_flag0=0x01, got %+v err=%v", out, err)
	}

	// Lightbar + Player LEDs without rumble flags.
	pkt[1] = 0x00
	pkt[2] = 0x14 // valid_flag1: 0x04 lightbar | 0x10 player LEDs
	pkt[3] = 0
	pkt[4] = 0
	pkt[44] = 0x24
	pkt[45], pkt[46], pkt[47] = 0x00, 0xff, 0xff
	out, err = ParseOutputReport02(pkt)
	if err != nil {
		t.Fatalf("ParseOutputReport02 lightbar: %v", err)
	}
	if out.HasRumble || !out.HasLightbar || !out.HasPlayerLEDs {
		t.Fatalf("unexpected lightbar/led parse: %+v", out)
	}
	if out.Lightbar != ([3]uint8{0x00, 0xff, 0xff}) || out.PlayerLEDs != 0x24 {
		t.Fatalf("lightbar=%x led=0x%02x", out.Lightbar, out.PlayerLEDs)
	}

	// Errors on short or wrong report ID.
	if _, err := ParseOutputReport02(make([]byte, 47)); err == nil {
		t.Fatal("expected error for 47-byte report")
	}
	bad := make([]byte, 48)
	bad[0] = 0x05
	if _, err := ParseOutputReport02(bad); err == nil {
		t.Fatal("expected error for wrong report ID")
	}
}

func TestEncodeInputReport01WithIMUAndTouchpad(t *testing.T) {
	// Flat face-up: accel=(0, 0, +9.80665), gyro=(9.424778 rad/s = 540 deg/s, 0, 0), ts=1000 us.
	m := model.Motion{
		TimestampUs: 1000,
		Accel:       [3]float32{0, 0, 9.80665},
		Gyro:        [3]float32{9.424778, 0, 0},
		Rotation:    0,
	}
	tp := model.TouchpadState{
		Contacts: [2]model.TouchpadContact{
			{Active: true, TrackingID: 5, X: 960, Y: 540},
			{Active: true, TrackingID: 12, X: 1919, Y: 1079},
		},
	}
	rep := EncodeInputReport01Full(model.NeutralInputState(0), m, tp, 3, 9)

	gyro0 := int16(binary.LittleEndian.Uint16(rep[16:18]))
	if gyro0 < 1023 || gyro0 > 1025 {
		t.Fatalf("gyro[0] = %d, want ~1024 for 540 deg/s", gyro0)
	}
	accelX := int16(binary.LittleEndian.Uint16(rep[22:24]))
	accelY := int16(binary.LittleEndian.Uint16(rep[24:26]))
	accelZ := int16(binary.LittleEndian.Uint16(rep[26:28]))
	if accelX != 0 || accelY < 8191 || accelY > 8193 || accelZ != 0 {
		t.Fatalf("accel = (%d, %d, %d), want (0, 8192, 0)", accelX, accelY, accelZ)
	}
	ts := binary.LittleEndian.Uint32(rep[28:32])
	if ts != 3000 {
		t.Fatalf("sensor timestamp = %d, want 3000 (ts_us*3)", ts)
	}

	// Screen rotation 1 (90 deg CCW): accel (9.80665, 0, 0) rotates to ay=+9.80665.
	mRot := model.Motion{
		Accel:    [3]float32{9.80665, 0, 0},
		Rotation: 1,
	}
	repRot := EncodeInputReport01Full(model.NeutralInputState(0), mRot, model.NeutralTouchpadState(), 0, 0)
	rotAccelZ := int16(binary.LittleEndian.Uint16(repRot[26:28]))
	if rotAccelZ < 8191 || rotAccelZ > 8193 {
		t.Fatalf("rotated accelZ = %d, want ~8192", rotAccelZ)
	}

	// Touchpad finger 0: active=true (bit7=0), id=5, x=960, y=540.
	if rep[33] != 0x05 {
		t.Fatalf("touch0 flags_id = 0x%02x, want 0x05", rep[33])
	}
	gotX0 := uint16(rep[34]) | (uint16(rep[35]&0x0f) << 8)
	gotY0 := (uint16(rep[35]&0xf0) >> 4) | (uint16(rep[36]) << 4)
	if gotX0 != 960 || gotY0 != 540 {
		t.Fatalf("touch0 coords = (%d, %d), want (960, 540)", gotX0, gotY0)
	}

	// Touchpad finger 1: active=true, id=12, x=1919, y=1079.
	if rep[37] != 12 {
		t.Fatalf("touch1 flags_id = 0x%02x, want 12", rep[37])
	}
	gotX1 := uint16(rep[38]) | (uint16(rep[39]&0x0f) << 8)
	gotY1 := (uint16(rep[39]&0xf0) >> 4) | (uint16(rep[40]) << 4)
	if gotX1 != 1919 || gotY1 != 1079 {
		t.Fatalf("touch1 coords = (%d, %d), want (1919, 1079)", gotX1, gotY1)
	}
	if rep[41] != 9 {
		t.Fatalf("touchSeq = %d, want 9", rep[41])
	}
}

func TestParseOutputReport02AdaptiveTriggers(t *testing.T) {
	base := make([]byte, 48)
	base[0] = 0x02
	base[11] = 0x02 // RT mode
	for i := range 10 {
		base[12+i] = uint8(0x10 + i)
	}
	base[22] = 0x21 // LT mode
	for i := range 10 {
		base[23+i] = uint8(0x30 + i)
	}

	// valid_flag0 = 0x04 -> Right trigger only.
	rtOnly := append([]byte(nil), base...)
	rtOnly[1] = 0x04
	outRT, err := ParseOutputReport02(rtOnly)
	if err != nil {
		t.Fatalf("ParseOutputReport02(rtOnly) error = %v", err)
	}
	wantRTParams := [10]uint8{0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19}
	if !outRT.HasRightTrigger || outRT.RightTriggerMode != 0x02 || outRT.RightTriggerParams != wantRTParams {
		t.Fatalf("rtOnly RT = (%v, 0x%02x, %x), want (true, 0x02, %x)",
			outRT.HasRightTrigger, outRT.RightTriggerMode, outRT.RightTriggerParams, wantRTParams)
	}
	if outRT.HasLeftTrigger || outRT.LeftTriggerMode != 0 || outRT.LeftTriggerParams != ([10]uint8{}) {
		t.Fatalf("rtOnly LT = (%v, 0x%02x, %x), want zeroed", outRT.HasLeftTrigger, outRT.LeftTriggerMode, outRT.LeftTriggerParams)
	}

	// valid_flag0 = 0x08 -> Left trigger only.
	ltOnly := append([]byte(nil), base...)
	ltOnly[1] = 0x08
	outLT, err := ParseOutputReport02(ltOnly)
	if err != nil {
		t.Fatalf("ParseOutputReport02(ltOnly) error = %v", err)
	}
	wantLTParams := [10]uint8{0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39}
	if !outLT.HasLeftTrigger || outLT.LeftTriggerMode != 0x21 || outLT.LeftTriggerParams != wantLTParams {
		t.Fatalf("ltOnly LT = (%v, 0x%02x, %x), want (true, 0x21, %x)",
			outLT.HasLeftTrigger, outLT.LeftTriggerMode, outLT.LeftTriggerParams, wantLTParams)
	}
	if outLT.HasRightTrigger || outLT.RightTriggerMode != 0 || outLT.RightTriggerParams != ([10]uint8{}) {
		t.Fatalf("ltOnly RT = (%v, 0x%02x, %x), want zeroed", outLT.HasRightTrigger, outLT.RightTriggerMode, outLT.RightTriggerParams)
	}

	// valid_flag0 = 0x0c -> Both triggers.
	both := append([]byte(nil), base...)
	both[1] = 0x0c
	outBoth, err := ParseOutputReport02(both)
	if err != nil {
		t.Fatalf("ParseOutputReport02(both) error = %v", err)
	}
	if !outBoth.HasRightTrigger || outBoth.RightTriggerMode != 0x02 || outBoth.RightTriggerParams != wantRTParams ||
		!outBoth.HasLeftTrigger || outBoth.LeftTriggerMode != 0x21 || outBoth.LeftTriggerParams != wantLTParams {
		t.Fatalf("both = %+v, want both triggers populated", outBoth)
	}

	// valid_flag0 = 0x00 with non-zero trigger bytes -> both false, zeroed fields.
	none := append([]byte(nil), base...)
	none[1] = 0x00
	outNone, err := ParseOutputReport02(none)
	if err != nil {
		t.Fatalf("ParseOutputReport02(none) error = %v", err)
	}
	if outNone.HasLeftTrigger || outNone.HasRightTrigger ||
		outNone.LeftTriggerMode != 0 || outNone.RightTriggerMode != 0 ||
		outNone.LeftTriggerParams != ([10]uint8{}) || outNone.RightTriggerParams != ([10]uint8{}) {
		t.Fatalf("none = %+v, want both triggers false and zeroed", outNone)
	}

	// IsActiveTriggerMode checks.
	for _, tc := range []struct {
		mode uint8
		want bool
	}{
		{0x00, false},
		{0x05, false},
		{0x01, true},
		{0x02, true},
		{0x06, true},
		{0x21, true},
		{0x26, true},
	} {
		if got := IsActiveTriggerMode(tc.mode); got != tc.want {
			t.Fatalf("IsActiveTriggerMode(0x%02x) = %v, want %v", tc.mode, got, tc.want)
		}
	}
}
