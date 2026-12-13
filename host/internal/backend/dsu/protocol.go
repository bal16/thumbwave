package dsu

import (
	"encoding/binary"
	"hash/crc32"
	"math"

	"github.com/bal16/thumbwave/host/internal/model"
)

const (
	magicClient = "DSUC"
	magicServer = "DSUS"

	protocolVersion uint16 = 1001
)

const (
	headerSize = 16
	maxSlots   = 4

	msgTypeVersion  uint32 = 0x100000
	msgTypePortInfo uint32 = 0x100001
	msgTypePadData  uint32 = 0x100002

	slotStateDisconnected uint8 = 0
	slotStateConnected    uint8 = 2
	deviceModelFullGyro   uint8 = 2
	connTypeUSB           uint8 = 1
	batteryFull           uint8 = 0x05

	versionPacketSize  = 22
	portInfoPacketSize = 32
	padDataPacketSize  = 100
)

// Thumbwave button bitmask constants (docs/PROTOCOL.md Section 3.7).
const (
	btnA         uint32 = 1 << 0
	btnB         uint32 = 1 << 1
	btnX         uint32 = 1 << 2
	btnY         uint32 = 1 << 3
	btnLB        uint32 = 1 << 4
	btnRB        uint32 = 1 << 5
	btnSelect    uint32 = 1 << 6
	btnStart     uint32 = 1 << 7
	btnHome      uint32 = 1 << 8
	btnL3        uint32 = 1 << 9
	btnR3        uint32 = 1 << 10
	btnDpadUp    uint32 = 1 << 11
	btnDpadDown  uint32 = 1 << 12
	btnDpadLeft  uint32 = 1 << 13
	btnDpadRight uint32 = 1 << 14
)

func slotMAC(slot int) [6]byte {
	return [6]byte{0x02, 0x54, 0x57, 0x00, 0x00, byte(slot)}
}

type parsedRequest struct {
	msgType uint32
	payload []byte
}

func parseRequest(pkt []byte) (parsedRequest, bool) {
	if len(pkt) < headerSize+4 {
		return parsedRequest{}, false
	}
	if string(pkt[0:4]) != magicClient {
		return parsedRequest{}, false
	}
	if binary.LittleEndian.Uint16(pkt[4:6]) != protocolVersion {
		return parsedRequest{}, false
	}
	payloadLen := int(binary.LittleEndian.Uint16(pkt[6:8]))
	if payloadLen < 4 || headerSize+payloadLen > len(pkt) {
		return parsedRequest{}, false
	}
	full := pkt[:headerSize+payloadLen]
	gotCRC := binary.LittleEndian.Uint32(full[8:12])
	var scratch [512]byte
	var buf []byte
	if len(full) <= len(scratch) {
		buf = scratch[:len(full)]
	} else {
		buf = make([]byte, len(full))
	}
	copy(buf, full)
	clear(buf[8:12])
	if crc32.ChecksumIEEE(buf) != gotCRC {
		return parsedRequest{}, false
	}
	return parsedRequest{
		msgType: binary.LittleEndian.Uint32(full[16:20]),
		payload: full[20:],
	}, true
}

func finalizeResponse(pkt []byte, serverID uint32, msgType uint32) {
	copy(pkt[0:4], magicServer)
	binary.LittleEndian.PutUint16(pkt[4:6], protocolVersion)
	binary.LittleEndian.PutUint16(pkt[6:8], uint16(len(pkt)-headerSize))
	clear(pkt[8:12])
	binary.LittleEndian.PutUint32(pkt[12:16], serverID)
	binary.LittleEndian.PutUint32(pkt[16:20], msgType)
	sum := crc32.ChecksumIEEE(pkt)
	binary.LittleEndian.PutUint32(pkt[8:12], sum)
}

func writeSlotHeader(dst []byte, slot int, connected bool) {
	dst[0] = byte(slot)
	if connected {
		dst[1] = slotStateConnected
	} else {
		dst[1] = slotStateDisconnected
	}
	dst[2] = deviceModelFullGyro
	dst[3] = connTypeUSB
	mac := slotMAC(slot)
	copy(dst[4:10], mac[:])
	dst[10] = batteryFull
}

func encodeVersionResponse(serverID uint32) []byte {
	pkt := make([]byte, versionPacketSize)
	binary.LittleEndian.PutUint16(pkt[20:22], protocolVersion)
	finalizeResponse(pkt, serverID, msgTypeVersion)
	return pkt
}

func encodePortInfoResponse(serverID uint32, slot int, connected bool) []byte {
	pkt := make([]byte, portInfoPacketSize)
	writeSlotHeader(pkt[20:31], slot, connected)
	pkt[31] = 0x00
	finalizeResponse(pkt, serverID, msgTypePortInfo)
	return pkt
}

func axisToByte(v int16) uint8 {
	return uint8((int32(v) + 32768) >> 8)
}

func axisToByteInverted(v int16) uint8 {
	return 255 - axisToByte(v)
}

func boolByte(pressed bool) uint8 {
	if pressed {
		return 255
	}
	return 0
}

func encodePadDataResponse(serverID uint32, slot int, connected bool, counter uint32, in model.InputState, mot dsuMotion) []byte {
	pkt := make([]byte, padDataPacketSize)
	writeSlotHeader(pkt[20:31], slot, connected)
	if connected {
		pkt[31] = 1
	}
	binary.LittleEndian.PutUint32(pkt[32:36], counter)

	b := in.Buttons
	var b1, b2 uint8
	if b&btnSelect != 0 {
		b1 |= 0x01
	}
	if b&btnL3 != 0 {
		b1 |= 0x02
	}
	if b&btnR3 != 0 {
		b1 |= 0x04
	}
	if b&btnStart != 0 {
		b1 |= 0x08
	}
	if b&btnDpadUp != 0 {
		b1 |= 0x10
	}
	if b&btnDpadRight != 0 {
		b1 |= 0x20
	}
	if b&btnDpadDown != 0 {
		b1 |= 0x40
	}
	if b&btnDpadLeft != 0 {
		b1 |= 0x80
	}

	if in.LT > 0 {
		b2 |= 0x01
	}
	if in.RT > 0 {
		b2 |= 0x02
	}
	if b&btnLB != 0 {
		b2 |= 0x04
	}
	if b&btnRB != 0 {
		b2 |= 0x08
	}
	if b&btnY != 0 {
		b2 |= 0x10
	}
	if b&btnB != 0 {
		b2 |= 0x20
	}
	if b&btnA != 0 {
		b2 |= 0x40
	}
	if b&btnX != 0 {
		b2 |= 0x80
	}

	pkt[36] = b1
	pkt[37] = b2
	if b&btnHome != 0 {
		pkt[38] = 0x01
	}
	pkt[39] = 0x00 // touch button

	pkt[40] = axisToByte(in.LX)
	pkt[41] = axisToByteInverted(in.LY)
	pkt[42] = axisToByte(in.RX)
	pkt[43] = axisToByteInverted(in.RY)

	pkt[44] = boolByte(b&btnDpadLeft != 0)
	pkt[45] = boolByte(b&btnDpadDown != 0)
	pkt[46] = boolByte(b&btnDpadRight != 0)
	pkt[47] = boolByte(b&btnDpadUp != 0)
	pkt[48] = boolByte(b&btnX != 0)
	pkt[49] = boolByte(b&btnA != 0)
	pkt[50] = boolByte(b&btnB != 0)
	pkt[51] = boolByte(b&btnY != 0)
	pkt[52] = boolByte(b&btnRB != 0)
	pkt[53] = boolByte(b&btnLB != 0)
	pkt[54] = in.RT
	pkt[55] = in.LT

	// pkt[56:68] left zeroed (no touchpad events)

	binary.LittleEndian.PutUint64(pkt[68:76], mot.timestampUs)
	binary.LittleEndian.PutUint32(pkt[76:80], math.Float32bits(mot.accelX))
	binary.LittleEndian.PutUint32(pkt[80:84], math.Float32bits(mot.accelY))
	binary.LittleEndian.PutUint32(pkt[84:88], math.Float32bits(mot.accelZ))
	binary.LittleEndian.PutUint32(pkt[88:92], math.Float32bits(mot.gyroPitch))
	binary.LittleEndian.PutUint32(pkt[92:96], math.Float32bits(mot.gyroYaw))
	binary.LittleEndian.PutUint32(pkt[96:100], math.Float32bits(mot.gyroRoll))

	finalizeResponse(pkt, serverID, msgTypePadData)
	return pkt
}
