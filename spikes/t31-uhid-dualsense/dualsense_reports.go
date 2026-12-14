package main

import (
	"encoding/binary"
	"fmt"
)

const (
	DualSenseVendorID  = 0x054c
	DualSenseProductID = 0x0ce6

	DPadUp        uint8 = 0
	DPadUpRight   uint8 = 1
	DPadRight     uint8 = 2
	DPadDownRight uint8 = 3
	DPadDown      uint8 = 4
	DPadDownLeft  uint8 = 5
	DPadLeft      uint8 = 6
	DPadUpLeft    uint8 = 7
	DPadNeutral   uint8 = 8
)

// DualSenseUSBDescriptor is the 273-byte Sony DualSense USB HID report descriptor (054c:0ce6).
var DualSenseUSBDescriptor = []byte{
	0x05, 0x01, 0x09, 0x05, 0xa1, 0x01, 0x85, 0x01, 0x09, 0x30, 0x09, 0x31, 0x09, 0x32, 0x09, 0x35,
	0x09, 0x33, 0x09, 0x34, 0x15, 0x00, 0x26, 0xff, 0x00, 0x75, 0x08, 0x95, 0x06, 0x81, 0x02, 0x06,
	0x00, 0xff, 0x09, 0x20, 0x95, 0x01, 0x81, 0x02, 0x05, 0x01, 0x09, 0x39, 0x15, 0x00, 0x25, 0x07,
	0x35, 0x00, 0x46, 0x3b, 0x01, 0x65, 0x14, 0x75, 0x04, 0x95, 0x01, 0x81, 0x42, 0x65, 0x00, 0x05,
	0x09, 0x19, 0x01, 0x29, 0x0f, 0x15, 0x00, 0x25, 0x01, 0x75, 0x01, 0x95, 0x0f, 0x81, 0x02, 0x06,
	0x00, 0xff, 0x09, 0x21, 0x95, 0x0d, 0x81, 0x02, 0x06, 0x00, 0xff, 0x09, 0x22, 0x15, 0x00, 0x26,
	0xff, 0x00, 0x75, 0x08, 0x95, 0x34, 0x81, 0x02, 0x85, 0x02, 0x09, 0x23, 0x95, 0x2f, 0x91, 0x02,
	0x85, 0x05, 0x09, 0x33, 0x95, 0x28, 0xb1, 0x02, 0x85, 0x08, 0x09, 0x34, 0x95, 0x2f, 0xb1, 0x02,
	0x85, 0x09, 0x09, 0x24, 0x95, 0x13, 0xb1, 0x02, 0x85, 0x0a, 0x09, 0x25, 0x95, 0x1a, 0xb1, 0x02,
	0x85, 0x20, 0x09, 0x26, 0x95, 0x3f, 0xb1, 0x02, 0x85, 0x21, 0x09, 0x27, 0x95, 0x04, 0xb1, 0x02,
	0x85, 0x22, 0x09, 0x40, 0x95, 0x3f, 0xb1, 0x02, 0x85, 0x80, 0x09, 0x28, 0x95, 0x3f, 0xb1, 0x02,
	0x85, 0x81, 0x09, 0x29, 0x95, 0x3f, 0xb1, 0x02, 0x85, 0x82, 0x09, 0x2a, 0x95, 0x09, 0xb1, 0x02,
	0x85, 0x83, 0x09, 0x2b, 0x95, 0x3f, 0xb1, 0x02, 0x85, 0x84, 0x09, 0x2c, 0x95, 0x3f, 0xb1, 0x02,
	0x85, 0x85, 0x09, 0x2d, 0x95, 0x02, 0xb1, 0x02, 0x85, 0xa0, 0x09, 0x2e, 0x95, 0x01, 0xb1, 0x02,
	0x85, 0xe0, 0x09, 0x2f, 0x95, 0x3f, 0xb1, 0x02, 0x85, 0xf0, 0x09, 0x30, 0x95, 0x3f, 0xb1, 0x02,
	0x85, 0xf1, 0x09, 0x31, 0x95, 0x3f, 0xb1, 0x02, 0x85, 0xf2, 0x09, 0x32, 0x95, 0x0f, 0xb1, 0x02,
	0x85, 0xf4, 0x09, 0x35, 0x95, 0x3f, 0xb1, 0x02, 0x85, 0xf5, 0x09, 0x36, 0x95, 0x03, 0xb1, 0x02,
	0xc0,
}

type DualSenseInput struct {
	LX, LY, RX, RY uint8
	L2, R2         uint8
	Seq            uint8
	DPad           uint8

	Square, Cross, Circle, Triangle bool
	L1, R1, L2Btn, R2Btn            bool
	Create, Options, L3, R3         bool
	PS, TouchpadClick, Mute         bool

	Gyro      [3]int16
	Accel     [3]int16
	Timestamp uint32
}

type DualSenseOutput struct {
	ValidFlag0    uint8
	ValidFlag1    uint8
	ValidFlag2    uint8
	HasRumble     bool
	MotorLeft     uint8
	MotorRight    uint8
	HasLightbar   bool
	Lightbar      [3]uint8
	HasPlayerLEDs bool
	PlayerLEDs    uint8
}

// BuildFeatureCalibration05 returns a 41-byte DualSense IMU calibration report (0x05)
// with non-zero symmetric ranges so hid-playstation never encounters zero denominators.
func BuildFeatureCalibration05() []byte {
	buf := make([]byte, 41)
	buf[0] = 0x05
	putI16 := func(off int, v int16) {
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(v))
	}
	// Gyro pitch/yaw/roll bias = 0 (bytes 1..6)
	putI16(7, 1024)   // gyro_pitch_plus
	putI16(9, -1024)  // gyro_pitch_minus
	putI16(11, 1024)  // gyro_yaw_plus
	putI16(13, -1024) // gyro_yaw_minus
	putI16(15, 1024)  // gyro_roll_plus
	putI16(17, -1024) // gyro_roll_minus
	putI16(19, 540)   // gyro_speed_plus
	putI16(21, 540)   // gyro_speed_minus
	putI16(23, 8192)  // acc_x_plus
	putI16(25, -8192) // acc_x_minus
	putI16(27, 8192)  // acc_y_plus
	putI16(29, -8192) // acc_y_minus
	putI16(31, 8192)  // acc_z_plus
	putI16(33, -8192) // acc_z_minus
	return buf
}

// BuildFeaturePairingInfo09 returns a 20-byte DualSense pairing info report (0x09)
// with the 6-byte MAC address reversed at buf[1:7] as expected by hid-playstation.
func BuildFeaturePairingInfo09(mac [6]byte) []byte {
	buf := make([]byte, 20)
	buf[0] = 0x09
	for i := 0; i < 6; i++ {
		buf[1+i] = mac[5-i]
	}
	return buf
}

// BuildFeatureFirmwareInfo20 returns a 64-byte DualSense firmware info report (0x20).
func BuildFeatureFirmwareInfo20() []byte {
	buf := make([]byte, 64)
	buf[0] = 0x20
	binary.LittleEndian.PutUint32(buf[24:28], 0x00000100) // hw_version
	binary.LittleEndian.PutUint32(buf[28:32], 0x00010000) // fw_version
	binary.LittleEndian.PutUint16(buf[44:46], 0x0356)     // update_version
	return buf
}

func EncodeInputReport01(in DualSenseInput) []byte {
	buf := make([]byte, 64)
	buf[0] = 0x01
	buf[1] = in.LX
	buf[2] = in.LY
	buf[3] = in.RX
	buf[4] = in.RY
	buf[5] = in.L2
	buf[6] = in.R2
	buf[7] = in.Seq

	b0 := in.DPad & 0x0f
	if in.Square {
		b0 |= 0x10
	}
	if in.Cross {
		b0 |= 0x20
	}
	if in.Circle {
		b0 |= 0x40
	}
	if in.Triangle {
		b0 |= 0x80
	}
	buf[8] = b0

	var b1 uint8
	if in.L1 {
		b1 |= 0x01
	}
	if in.R1 {
		b1 |= 0x02
	}
	if in.L2Btn {
		b1 |= 0x04
	}
	if in.R2Btn {
		b1 |= 0x08
	}
	if in.Create {
		b1 |= 0x10
	}
	if in.Options {
		b1 |= 0x20
	}
	if in.L3 {
		b1 |= 0x40
	}
	if in.R3 {
		b1 |= 0x80
	}
	buf[9] = b1

	var b2 uint8
	if in.PS {
		b2 |= 0x01
	}
	if in.TouchpadClick {
		b2 |= 0x02
	}
	if in.Mute {
		b2 |= 0x04
	}
	buf[10] = b2

	for i := 0; i < 3; i++ {
		binary.LittleEndian.PutUint16(buf[16+i*2:18+i*2], uint16(in.Gyro[i]))
		binary.LittleEndian.PutUint16(buf[22+i*2:24+i*2], uint16(in.Accel[i]))
	}
	binary.LittleEndian.PutUint32(buf[28:32], in.Timestamp)

	// Mark both touchpad contacts inactive (bit 7 = 1).
	buf[33] = 0x80
	buf[37] = 0x80

	// USB charging/full battery status (status=0x2, level=10 -> 100%).
	buf[53] = 0x2a
	return buf
}

func ParseOutputReport02(data []byte) (DualSenseOutput, error) {
	if len(data) < 48 {
		return DualSenseOutput{}, fmt.Errorf("dualsense output report 0x02 too short: %d bytes", len(data))
	}
	if data[0] != 0x02 {
		return DualSenseOutput{}, fmt.Errorf("unexpected output report ID 0x%02x, want 0x02", data[0])
	}
	valid0 := data[1]
	valid1 := data[2]
	valid2 := data[39]
	return DualSenseOutput{
		ValidFlag0:    valid0,
		ValidFlag1:    valid1,
		ValidFlag2:    valid2,
		HasRumble:     (valid0&0x03 != 0) || (valid2&0x04 != 0),
		MotorRight:    data[3],
		MotorLeft:     data[4],
		HasPlayerLEDs: valid1&0x10 != 0,
		PlayerLEDs:    data[44],
		HasLightbar:   valid1&0x04 != 0,
		Lightbar:      [3]uint8{data[45], data[46], data[47]},
	}, nil
}
