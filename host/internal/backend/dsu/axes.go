package dsu

import (
	"math"

	"github.com/bal16/thumbwave/host/internal/model"
)

const (
	standardGravity = 9.80665
	radToDeg        = 180.0 / math.Pi
)

// dsuMotion holds motion values in Cemuhook DSU (DS4 / Yuzu / Dolphin) units and coordinate space:
//   - accel in g (+X left, -Y down -> -1g flat face-up, +Z forward)
//   - gyro in deg/s (pitch around +X [+ = up], yaw around -Z [+ = CW/right], roll around +Y [+ = CW/right])
type dsuMotion struct {
	timestampUs uint64
	accelX      float32
	accelY      float32
	accelZ      float32
	gyroPitch   float32
	gyroYaw     float32
	gyroRoll    float32
}

// rotateScreen2D rotates Android device-frame (x, y) by 90° * rotation CCW
// so the resulting axes align with the user's screen orientation:
//   - rotation 0 (0° portrait):           screenX = +x, screenY = +y
//   - rotation 1 (90° CCW landscape):       screenX = -y, screenY = +x
//   - rotation 2 (180° reverse portrait):   screenX = -x, screenY = -y
//   - rotation 3 (270° CCW rev-landscape):  screenX = +y, screenY = -x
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

func convertMotion(m model.Motion) dsuMotion {
	ax, ay := rotateScreen2D(m.Accel[0], m.Accel[1], m.Rotation)
	gx, gy := rotateScreen2D(m.Gyro[0], m.Gyro[1], m.Rotation)

	return dsuMotion{
		timestampUs: m.TimestampUs,
		accelX:      -ax / standardGravity,
		accelY:      -m.Accel[2] / standardGravity,
		accelZ:      ay / standardGravity,
		gyroPitch:   float32(float64(gx) * radToDeg),
		gyroYaw:     float32(-float64(m.Gyro[2]) * radToDeg),
		gyroRoll:    float32(float64(gy) * radToDeg),
	}
}
