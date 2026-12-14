package main

import (
	"encoding/binary"
	"testing"
)

func TestDualSenseUSBDescriptor(t *testing.T) {
	if len(DualSenseUSBDescriptor) != 273 {
		t.Fatalf("len(DualSenseUSBDescriptor) = %d, want 273", len(DualSenseUSBDescriptor))
	}
	if DualSenseUSBDescriptor[0] != 0x05 || DualSenseUSBDescriptor[1] != 0x01 {
		t.Fatalf("unexpected descriptor header: %x", DualSenseUSBDescriptor[:4])
	}
}

func TestDualSenseFeatureReports(t *testing.T) {
	cal := BuildFeatureCalibration05()
	if len(cal) != 41 {
		t.Fatalf("len(cal) = %d, want 41", len(cal))
	}
	if cal[0] != 0x05 {
		t.Errorf("cal[0] = 0x%02x, want 0x05", cal[0])
	}
	speedPlus := int16(binary.LittleEndian.Uint16(cal[19:21]))
	speedMinus := int16(binary.LittleEndian.Uint16(cal[21:23]))
	if speedPlus+speedMinus <= 0 {
		t.Errorf("invalid gyro speed sum: %d + %d", speedPlus, speedMinus)
	}
	for _, off := range []int{7, 11, 15, 23, 27, 31} {
		plus := int16(binary.LittleEndian.Uint16(cal[off : off+2]))
		minus := int16(binary.LittleEndian.Uint16(cal[off+2 : off+4]))
		if plus-minus == 0 {
			t.Errorf("zero calibration range at offset %d", off)
		}
	}

	mac := [6]byte{0x02, 0x11, 0x22, 0x33, 0x44, 0x55}
	pair := BuildFeaturePairingInfo09(mac)
	if len(pair) != 20 {
		t.Fatalf("len(pair) = %d, want 20", len(pair))
	}
	if pair[0] != 0x09 {
		t.Errorf("pair[0] = 0x%02x, want 0x09", pair[0])
	}
	// hid-playstation reverses buf[1..6] into mac_address.
	wantRev := []byte{0x55, 0x44, 0x33, 0x22, 0x11, 0x02}
	for i, b := range wantRev {
		if pair[1+i] != b {
			t.Errorf("pair[%d] = 0x%02x, want 0x%02x", 1+i, pair[1+i], b)
		}
	}

	fw := BuildFeatureFirmwareInfo20()
	if len(fw) != 64 {
		t.Fatalf("len(fw) = %d, want 64", len(fw))
	}
	if fw[0] != 0x20 {
		t.Errorf("fw[0] = 0x%02x, want 0x20", fw[0])
	}
	if binary.LittleEndian.Uint32(fw[24:28]) == 0 {
		t.Errorf("hw_version is 0")
	}
	if binary.LittleEndian.Uint32(fw[28:32]) == 0 {
		t.Errorf("fw_version is 0")
	}
	if binary.LittleEndian.Uint16(fw[44:46]) == 0 {
		t.Errorf("update_version is 0")
	}
}

func TestDualSenseEncodeInputReport01(t *testing.T) {
	neutral := EncodeInputReport01(DualSenseInput{
		LX:   0x80,
		LY:   0x80,
		RX:   0x80,
		RY:   0x80,
		DPad: DPadNeutral,
		Seq:  7,
	})
	if len(neutral) != 64 {
		t.Fatalf("len = %d, want 64", len(neutral))
	}
	if neutral[0] != 0x01 {
		t.Errorf("report id = 0x%02x, want 0x01", neutral[0])
	}
	for i := 1; i <= 4; i++ {
		if neutral[i] != 0x80 {
			t.Errorf("neutral[%d] = 0x%02x, want 0x80", i, neutral[i])
		}
	}
	if neutral[5] != 0 || neutral[6] != 0 {
		t.Errorf("triggers = %d,%d, want 0,0", neutral[5], neutral[6])
	}
	if neutral[7] != 7 {
		t.Errorf("seq = %d, want 7", neutral[7])
	}
	if neutral[8]&0x0f != DPadNeutral {
		t.Errorf("dpad = 0x%02x, want 0x08", neutral[8]&0x0f)
	}
	if neutral[33] != 0x80 || neutral[37] != 0x80 {
		t.Errorf("touch contacts = 0x%02x, 0x%02x; want 0x80, 0x80", neutral[33], neutral[37])
	}
	if neutral[53] == 0 {
		t.Errorf("battery byte is 0")
	}

	pressed := EncodeInputReport01(DualSenseInput{
		LX:    0x10,
		LY:    0xf0,
		RX:    0x80,
		RY:    0x80,
		L2:    200,
		R2:    50,
		DPad:  DPadUp,
		Cross: true,
		L1:    true,
		PS:    true,
	})
	if pressed[8] != (DPadUp | 0x20) {
		t.Errorf("buttons[0] = 0x%02x, want 0x%02x", pressed[8], DPadUp|0x20)
	}
	if pressed[9] != 0x01 {
		t.Errorf("buttons[1] = 0x%02x, want 0x01", pressed[9])
	}
	if pressed[10] != 0x01 {
		t.Errorf("buttons[2] = 0x%02x, want 0x01", pressed[10])
	}
}

func TestDualSenseParseOutputReport02(t *testing.T) {
	pkt := make([]byte, 48)
	pkt[0] = 0x02
	pkt[1] = 0x01 | 0x02 // valid_flag0: compatible rumble + haptics select
	pkt[2] = 0x04 | 0x10 // valid_flag1: lightbar + player LEDs
	pkt[3] = 0x40        // motor_right (weak)
	pkt[4] = 0xc0        // motor_left (strong)
	pkt[44] = 0x04       // player_leds
	pkt[45] = 0x11       // R
	pkt[46] = 0x22       // G
	pkt[47] = 0x33       // B

	out, err := ParseOutputReport02(pkt)
	if err != nil {
		t.Fatalf("ParseOutputReport02 failed: %v", err)
	}
	if !out.HasRumble || out.MotorLeft != 0xc0 || out.MotorRight != 0x40 {
		t.Errorf("unexpected rumble: %+v", out)
	}
	if !out.HasPlayerLEDs || out.PlayerLEDs != 0x04 {
		t.Errorf("unexpected player LEDs: %+v", out)
	}
	if !out.HasLightbar || out.Lightbar != [3]uint8{0x11, 0x22, 0x33} {
		t.Errorf("unexpected lightbar: %+v", out)
	}

	// DualSense v2 firmware uses valid_flag2 bit 2 (0x04) for compatible vibration.
	pktV2 := make([]byte, 48)
	pktV2[0] = 0x02
	pktV2[3] = 0x30
	pktV2[4] = 0x90
	pktV2[39] = 0x04
	outV2, err := ParseOutputReport02(pktV2)
	if err != nil {
		t.Fatalf("ParseOutputReport02 v2 failed: %v", err)
	}
	if !outV2.HasRumble || outV2.MotorLeft != 0x90 || outV2.MotorRight != 0x30 {
		t.Errorf("unexpected v2 rumble: %+v", outV2)
	}

	if _, err := ParseOutputReport02([]byte{0x02, 0x01}); err == nil {
		t.Errorf("expected error for short packet")
	}
	wrongID := make([]byte, 48)
	wrongID[0] = 0x31
	if _, err := ParseOutputReport02(wrongID); err == nil {
		t.Errorf("expected error for wrong report ID")
	}
}
