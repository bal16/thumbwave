package dualsense

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/bal16/thumbwave/host/internal/model"
)

const (
	standardGravity = 9.80665
	// Calibration 0x05 sets gyro_plus=1024, speed_plus=540 deg/s (9.424778 rad/s) and acc_plus=8192 (1g).
	dualsenseGyroScale  = 1024.0 / (540.0 * math.Pi / 180.0)
	dualsenseAccelScale = 8192.0 / standardGravity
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

// USBDescriptor is the 273-byte Sony DualSense USB HID report descriptor (054c:0ce6).
var USBDescriptor = []byte{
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

// OutputReport02 holds the decoded DualSense USB output report 0x02 fields.
type OutputReport02 struct {
	ValidFlag0         uint8
	ValidFlag1         uint8
	ValidFlag2         uint8
	HasRumble          bool
	MotorLeft          uint8
	MotorRight         uint8
	HasRightTrigger    bool
	RightTriggerMode   uint8
	RightTriggerParams [10]uint8
	HasLeftTrigger     bool
	LeftTriggerMode    uint8
	LeftTriggerParams  [10]uint8
	HasLightbar        bool
	Lightbar           [3]uint8
	HasPlayerLEDs      bool
	PlayerLEDs         uint8
}

// IsActiveTriggerMode reports whether a DualSense adaptive trigger effect mode
// represents an active resistance/feedback effect (not Off 0x00 or No Resistance 0x05).
func IsActiveTriggerMode(mode uint8) bool {
	return mode != 0x00 && mode != 0x05
}

// SlotMAC derives a deterministic, unique locally-administered MAC per Player Slot.
// hid-playstation rejects duplicate MAC addresses with -EEXIST.
func SlotMAC(slot int) [6]byte {
	return [6]byte{0x02, 0x54, 0x48, 0x55, 0x4d, uint8(slot + 1)}
}

// BuildFeatureCalibration05 returns a 41-byte DualSense IMU calibration report (0x05)
// with non-zero symmetric ranges so hid-playstation never encounters zero denominators.
func BuildFeatureCalibration05() []byte {
	buf := make([]byte, 41)
	buf[0] = 0x05
	putI16 := func(off int, v int16) {
		binary.LittleEndian.PutUint16(buf[off:off+2], uint16(v))
	}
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
	for i := range 6 {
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

// EncodeInputReport01 encodes model.InputState into a 64-byte DualSense USB input report (0x01).
func EncodeInputReport01(s model.InputState, seq uint8) []byte {
	return EncodeInputReport01Full(s, model.Motion{}, model.NeutralTouchpadState(), seq, 0)
}

// EncodeInputReport01Full encodes input, IMU motion, and 2-finger touchpad into a 64-byte DualSense report (0x01).
func EncodeInputReport01Full(s model.InputState, m model.Motion, tp model.TouchpadState, seq, touchSeq uint8) []byte {
	buf := make([]byte, 64)
	buf[0] = 0x01
	buf[1] = axisToUint8(s.LX)
	buf[2] = axisToUint8(s.LY)
	buf[3] = axisToUint8(s.RX)
	buf[4] = axisToUint8(s.RY)
	buf[5] = s.LT
	buf[6] = s.RT
	buf[7] = seq

	b0 := encodeDPad(s.Buttons) & 0x0f
	if s.Buttons&(1<<2) != 0 { // X -> Square
		b0 |= 0x10
	}
	if s.Buttons&(1<<0) != 0 { // A -> Cross
		b0 |= 0x20
	}
	if s.Buttons&(1<<1) != 0 { // B -> Circle
		b0 |= 0x40
	}
	if s.Buttons&(1<<3) != 0 { // Y -> Triangle
		b0 |= 0x80
	}
	buf[8] = b0

	var b1 uint8
	if s.Buttons&(1<<4) != 0 { // LB -> L1
		b1 |= 0x01
	}
	if s.Buttons&(1<<5) != 0 { // RB -> R1
		b1 |= 0x02
	}
	if s.LT > 0 {
		b1 |= 0x04
	}
	if s.RT > 0 {
		b1 |= 0x08
	}
	if s.Buttons&((1<<6)|(1<<16)) != 0 { // Back/Select or Share -> Create
		b1 |= 0x10
	}
	if s.Buttons&(1<<7) != 0 { // Start -> Options
		b1 |= 0x20
	}
	if s.Buttons&(1<<9) != 0 { // L3
		b1 |= 0x40
	}
	if s.Buttons&(1<<10) != 0 { // R3
		b1 |= 0x80
	}
	buf[9] = b1

	var b2 uint8
	if s.Buttons&(1<<8) != 0 { // Guide -> PS
		b2 |= 0x01
	}
	if s.Buttons&(1<<15) != 0 { // TouchpadClick
		b2 |= 0x02
	}
	buf[10] = b2

	// Encode IMU gyro (bytes 16..21), accel (bytes 22..27), and 3 MHz sensor timestamp (bytes 28..31).
	gyro, accel := convertMotionToDualSense(m)
	for i := range 3 {
		binary.LittleEndian.PutUint16(buf[16+i*2:18+i*2], uint16(gyro[i]))
		binary.LittleEndian.PutUint16(buf[22+i*2:24+i*2], uint16(accel[i]))
	}
	binary.LittleEndian.PutUint32(buf[28:32], uint32(m.TimestampUs*3))

	// Encode 2-finger touchpad contacts (bytes 33..40) and touchpad sequence (byte 41).
	encodeTouchSlot(buf[33:37], tp.Contacts[0])
	encodeTouchSlot(buf[37:41], tp.Contacts[1])
	buf[41] = touchSeq

	// USB charging/full battery status (status=0x2, level=10 -> 100%).
	buf[53] = 0x2a
	return buf
}

func rotateScreen2D(x, y float32, rotation uint8) (float32, float32) {
	switch rotation {
	case 1:
		return -y, x
	case 2:
		return -x, -y
	case 3:
		return y, -x
	default:
		return x, y
	}
}

func convertMotionToDualSense(m model.Motion) (gyro, accel [3]int16) {
	ax, ay := rotateScreen2D(m.Accel[0], m.Accel[1], m.Rotation)
	gx, gy := rotateScreen2D(m.Gyro[0], m.Gyro[1], m.Rotation)

	gyro[0] = clampInt16(float64(gx) * dualsenseGyroScale)
	gyro[1] = clampInt16(float64(m.Gyro[2]) * dualsenseGyroScale)
	gyro[2] = clampInt16(float64(gy) * dualsenseGyroScale)

	accel[0] = clampInt16(float64(-ax) * dualsenseAccelScale)
	accel[1] = clampInt16(float64(m.Accel[2]) * dualsenseAccelScale)
	accel[2] = clampInt16(float64(ay) * dualsenseAccelScale)
	return gyro, accel
}

func clampInt16(v float64) int16 {
	if math.IsNaN(v) {
		return 0
	}
	if v >= math.MaxInt16 {
		return math.MaxInt16
	}
	if v <= math.MinInt16 {
		return math.MinInt16
	}
	return int16(math.Round(v))
}

func encodeTouchSlot(dst []byte, c model.TouchpadContact) {
	if !c.Active {
		dst[0] = 0x80
		return
	}
	dst[0] = c.TrackingID & 0x7f
	dst[1] = uint8(c.X & 0xff)
	dst[2] = uint8((c.X>>8)&0x0f) | uint8((c.Y&0x0f)<<4)
	dst[3] = uint8((c.Y >> 4) & 0xff)
}

func axisToUint8(v int16) uint8 {
	return uint8((int32(v) + 32768) >> 8)
}

func encodeDPad(buttons uint32) uint8 {
	up := buttons&(1<<11) != 0
	down := buttons&(1<<12) != 0
	left := buttons&(1<<13) != 0
	right := buttons&(1<<14) != 0

	if up && down {
		up, down = false, false
	}
	if left && right {
		left, right = false, false
	}

	switch {
	case up && right:
		return DPadUpRight
	case up && left:
		return DPadUpLeft
	case down && right:
		return DPadDownRight
	case down && left:
		return DPadDownLeft
	case up:
		return DPadUp
	case right:
		return DPadRight
	case down:
		return DPadDown
	case left:
		return DPadLeft
	default:
		return DPadNeutral
	}
}

// ParseOutputReport02 parses a 48-byte DualSense USB output report (0x02).
func ParseOutputReport02(data []byte) (OutputReport02, error) {
	if len(data) < 48 {
		return OutputReport02{}, fmt.Errorf("dualsense output report 0x02 too short: %d bytes", len(data))
	}
	if data[0] != 0x02 {
		return OutputReport02{}, fmt.Errorf("unexpected output report ID 0x%02x, want 0x02", data[0])
	}
	valid0 := data[1]
	valid1 := data[2]
	valid2 := data[39]
	out := OutputReport02{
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
	}
	if valid0&0x04 != 0 {
		out.HasRightTrigger = true
		out.RightTriggerMode = data[11]
		copy(out.RightTriggerParams[:], data[12:22])
	}
	if valid0&0x08 != 0 {
		out.HasLeftTrigger = true
		out.LeftTriggerMode = data[22]
		copy(out.LeftTriggerParams[:], data[23:33])
	}
	return out, nil
}
