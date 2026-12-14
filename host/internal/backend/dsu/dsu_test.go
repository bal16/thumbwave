package dsu

import (
	"encoding/binary"
	"hash/crc32"
	"math"
	"net"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

func buildDSUCRequest(t *testing.T, clientID uint32, msgType uint32, body []byte) []byte {
	t.Helper()
	payloadLen := 4 + len(body)
	pkt := make([]byte, 16+payloadLen)
	copy(pkt[0:4], "DSUC")
	binary.LittleEndian.PutUint16(pkt[4:6], protocolVersion)
	binary.LittleEndian.PutUint16(pkt[6:8], uint16(payloadLen))
	// pkt[8:12] zeroed for CRC32
	binary.LittleEndian.PutUint32(pkt[12:16], clientID)
	binary.LittleEndian.PutUint32(pkt[16:20], msgType)
	copy(pkt[20:], body)

	sum := crc32.ChecksumIEEE(pkt)
	binary.LittleEndian.PutUint32(pkt[8:12], sum)
	return pkt
}

func assertValidDSUSHeader(t *testing.T, pkt []byte, wantType uint32, wantLen int) {
	t.Helper()
	if len(pkt) != wantLen {
		t.Fatalf("packet len = %d, want %d", len(pkt), wantLen)
	}
	if string(pkt[0:4]) != "DSUS" {
		t.Fatalf("magic = %q, want DSUS", string(pkt[0:4]))
	}
	if ver := binary.LittleEndian.Uint16(pkt[4:6]); ver != protocolVersion {
		t.Fatalf("version = %d, want %d", ver, protocolVersion)
	}
	if plen := int(binary.LittleEndian.Uint16(pkt[6:8])); plen != wantLen-16 {
		t.Fatalf("payload len = %d, want %d", plen, wantLen-16)
	}
	gotCRC := binary.LittleEndian.Uint32(pkt[8:12])
	cp := append([]byte(nil), pkt...)
	clear(cp[8:12])
	wantCRC := crc32.ChecksumIEEE(cp)
	if gotCRC != wantCRC {
		t.Fatalf("crc32 = 0x%08x, want 0x%08x", gotCRC, wantCRC)
	}
	if mt := binary.LittleEndian.Uint32(pkt[16:20]); mt != wantType {
		t.Fatalf("msgType = 0x%08x, want 0x%08x", mt, wantType)
	}
}

func TestAxisConversionAllRotations(t *testing.T) {
	const g = 9.80665
	const rad90 = math.Pi / 2

	// Input in Android device coordinates:
	// accel = (1g, 2g, 3g) m/s^2, gyro = (90 deg/s, 180 deg/s, -90 deg/s) rad/s
	m := model.Motion{
		TimestampUs: 123456,
		Accel:       [3]float32{1 * g, 2 * g, 3 * g},
		Gyro:        [3]float32{rad90, 2 * rad90, -rad90},
	}

	cases := []struct {
		rot                          uint8
		ax, ay, az, pitch, yaw, roll float32
	}{
		{rot: 0, ax: -1, ay: -3, az: 2, pitch: 90, yaw: 90, roll: 180},
		{rot: 1, ax: 2, ay: -3, az: 1, pitch: -180, yaw: 90, roll: 90},
		{rot: 2, ax: 1, ay: -3, az: -2, pitch: -90, yaw: 90, roll: -180},
		{rot: 3, ax: -2, ay: -3, az: -1, pitch: 180, yaw: 90, roll: -90},
	}

	for _, tc := range cases {
		m.Rotation = tc.rot
		d := convertMotion(m)
		assertNear := func(name string, got, want float32) {
			t.Helper()
			if math.Abs(float64(got-want)) > 1e-3 {
				t.Errorf("rot=%d %s = %v, want %v", tc.rot, name, got, want)
			}
		}
		assertNear("accelX", d.accelX, tc.ax)
		assertNear("accelY", d.accelY, tc.ay)
		assertNear("accelZ", d.accelZ, tc.az)
		assertNear("gyroPitch", d.gyroPitch, tc.pitch)
		assertNear("gyroYaw", d.gyroYaw, tc.yaw)
		assertNear("gyroRoll", d.gyroRoll, tc.roll)
	}
}

func TestServerImplementsMotionSink(t *testing.T) {
	var _ backend.MotionSink = (*Server)(nil)
}

func TestServerProtocolVersionAndPortInfo(t *testing.T) {
	srv, err := NewServer(Config{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Close() }()

	srv.SetSlotConnected(0, true)

	conn, err := net.Dial("udp", srv.Addr())
	if err != nil {
		t.Fatalf("Dial udp: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	// 1) 0x100000 Protocol Version
	req := buildDSUCRequest(t, 42, msgTypeVersion, nil)
	if _, err := conn.Write(req); err != nil {
		t.Fatalf("write version req: %v", err)
	}
	buf := make([]byte, 256)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read version resp: %v", err)
	}
	assertValidDSUSHeader(t, buf[:n], msgTypeVersion, 22)
	if maxVer := binary.LittleEndian.Uint16(buf[20:22]); maxVer != protocolVersion {
		t.Fatalf("maxVer = %d, want %d", maxVer, protocolVersion)
	}

	// 2) 0x100001 Port Info for slots 0 and 1
	body := make([]byte, 6)
	binary.LittleEndian.PutUint32(body[0:4], 2)
	body[4] = 0
	body[5] = 1
	if _, err := conn.Write(buildDSUCRequest(t, 42, msgTypePortInfo, body)); err != nil {
		t.Fatalf("write port info req: %v", err)
	}

	seen := map[byte]byte{}
	for range 2 {
		n, err := conn.Read(buf)
		if err != nil {
			t.Fatalf("read port info resp: %v", err)
		}
		assertValidDSUSHeader(t, buf[:n], msgTypePortInfo, 32)
		slot := buf[20]
		state := buf[21]
		seen[slot] = state
		if buf[31] != 0x00 {
			t.Fatalf("slot %d terminator = 0x%02x, want 0x00", slot, buf[31])
		}
	}
	if seen[0] != slotStateConnected {
		t.Fatalf("slot 0 state = %d, want %d", seen[0], slotStateConnected)
	}
	if seen[1] != slotStateDisconnected {
		t.Fatalf("slot 1 state = %d, want %d", seen[1], slotStateDisconnected)
	}
}

func TestServerDataSubscriptionPushAndExpiry(t *testing.T) {
	now := time.Unix(1000, 0)
	srv, err := NewServer(Config{
		Addr:                "127.0.0.1:0",
		SubscriptionTimeout: 5 * time.Second,
		Now:                 func() time.Time { return now },
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer func() { _ = srv.Close() }()

	srv.SetSlotConnected(0, true)

	conn, err := net.Dial("udp", srv.Addr())
	if err != nil {
		t.Fatalf("Dial udp: %v", err)
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))

	// Subscribe to slot 0 (flags=1, slot=0, mac=0)
	subBody := make([]byte, 8)
	subBody[0] = 1 // by slot
	subBody[1] = 0 // slot 0
	if _, err := conn.Write(buildDSUCRequest(t, 99, msgTypePadData, subBody)); err != nil {
		t.Fatalf("write pad data req: %v", err)
	}

	buf := make([]byte, 256)
	n, err := conn.Read(buf)
	if err != nil {
		t.Fatalf("read initial pad data: %v", err)
	}
	assertValidDSUSHeader(t, buf[:n], msgTypePadData, 100)
	if buf[31] != 1 {
		t.Fatalf("connected byte = %d, want 1", buf[31])
	}

	// Apply input + motion -> should push 100-byte packet to subscriber
	if err := srv.ApplyInput(0, model.InputState{
		Buttons: (1 << 0) | (1 << 11), // Cross/A + DpadUp
		LX:      -32768,
		LY:      32767,
		LT:      200,
		RT:      100,
	}); err != nil {
		t.Fatalf("ApplyInput: %v", err)
	}
	if err := srv.ApplyMotion(0, model.Motion{
		TimestampUs: 7777,
		Accel:       [3]float32{0, 0, 9.80665},
		Gyro:        [3]float32{math.Pi / 2, 0, 0},
		Rotation:    0,
	}); err != nil {
		t.Fatalf("ApplyMotion: %v", err)
	}

	n, err = conn.Read(buf)
	if err != nil {
		t.Fatalf("read pushed pad data: %v", err)
	}
	assertValidDSUSHeader(t, buf[:n], msgTypePadData, 100)
	if buf[36]&0x10 == 0 {
		t.Fatalf("expected DpadUp bit (0x10) in buttons1=0x%02x", buf[36])
	}
	if buf[37]&0x40 == 0 {
		t.Fatalf("expected Cross/A bit (0x40) in buttons2=0x%02x", buf[37])
	}
	if buf[40] != 0 || buf[41] != 0 {
		t.Fatalf("LX=%d LY=%d, want LX=0 LY=0 (DSU down)", buf[40], buf[41])
	}
	if buf[54] != 100 || buf[55] != 200 {
		t.Fatalf("R2=%d L2=%d, want R2=100 L2=200", buf[54], buf[55])
	}
	ts := binary.LittleEndian.Uint64(buf[68:76])
	if ts != 7777 {
		t.Fatalf("motionTimestampUs = %d, want 7777", ts)
	}
	ay := math.Float32frombits(binary.LittleEndian.Uint32(buf[80:84]))
	pitch := math.Float32frombits(binary.LittleEndian.Uint32(buf[88:92]))
	if math.Abs(float64(ay+1.0)) > 1e-3 || math.Abs(float64(pitch-90.0)) > 1e-3 {
		t.Fatalf("accelY=%v gyroPitch=%v, want -1.0 and 90.0", ay, pitch)
	}

	// Advance clock past 5s timeout -> subscription expires, no packet pushed
	now = now.Add(6 * time.Second)
	if err := srv.ApplyMotion(0, model.Motion{TimestampUs: 8888}); err != nil {
		t.Fatalf("ApplyMotion after expiry: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(80 * time.Millisecond))
	if _, err := conn.Read(buf); err == nil {
		t.Fatal("expected no packet after subscription timeout")
	}
}

func TestServerValidationErrors(t *testing.T) {
	srv, err := NewServer(Config{Addr: "127.0.0.1:0"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	if err := srv.ApplyMotion(-1, model.Motion{}); err == nil {
		t.Fatal("expected error for slot -1")
	}
	if err := srv.ApplyMotion(4, model.Motion{}); err == nil {
		t.Fatal("expected error for slot 4")
	}
	if err := srv.ApplyInput(4, model.InputState{}); err == nil {
		t.Fatal("expected error for slot 4 input")
	}
	if err := srv.ApplyMotion(0, model.Motion{Accel: [3]float32{float32(math.NaN()), 0, 0}}); err == nil {
		t.Fatal("expected error for NaN motion")
	}
}
