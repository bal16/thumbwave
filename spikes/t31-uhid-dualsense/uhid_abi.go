package main

import (
	"encoding/binary"
	"fmt"
)

const (
	uhidDataMax   = 4096
	uhidEventSize = 4 + 128 + 64 + 64 + 2 + 2 + 4 + 4 + 4 + 4 + uhidDataMax // 4380

	busUSB = 0x03

	uhidDestroy        = 1
	uhidStart          = 2
	uhidStop           = 3
	uhidOpen           = 4
	uhidClose          = 5
	uhidOutput         = 6
	uhidGetReport      = 9
	uhidGetReportReply = 10
	uhidCreate2        = 11
	uhidInput2         = 12
	uhidSetReport      = 13
	uhidSetReportReply = 14

	uhidFeatureReport = 0
	uhidOutputReport  = 1
	uhidInputReport   = 2
)

type Create2Config struct {
	Name       string
	Phys       string
	Uniq       string
	Bus        uint16
	Vendor     uint32
	Product    uint32
	Version    uint32
	Country    uint32
	Descriptor []byte
}

type UHIDEvent struct {
	Type     uint32
	DevFlags uint64
	ID       uint32
	RNum     uint8
	RType    uint8
	Data     []byte
}

func EncodeCreate2(cfg Create2Config) ([uhidEventSize]byte, error) {
	var buf [uhidEventSize]byte
	if len(cfg.Descriptor) == 0 || len(cfg.Descriptor) > uhidDataMax {
		return buf, fmt.Errorf("uhid create2: descriptor size %d out of range [1..%d]", len(cfg.Descriptor), uhidDataMax)
	}
	binary.LittleEndian.PutUint32(buf[0:4], uhidCreate2)
	copyCString(buf[4:132], cfg.Name)
	copyCString(buf[132:196], cfg.Phys)
	copyCString(buf[196:260], cfg.Uniq)
	binary.LittleEndian.PutUint16(buf[260:262], uint16(len(cfg.Descriptor)))
	binary.LittleEndian.PutUint16(buf[262:264], cfg.Bus)
	binary.LittleEndian.PutUint32(buf[264:268], cfg.Vendor)
	binary.LittleEndian.PutUint32(buf[268:272], cfg.Product)
	binary.LittleEndian.PutUint32(buf[272:276], cfg.Version)
	binary.LittleEndian.PutUint32(buf[276:280], cfg.Country)
	copy(buf[280:], cfg.Descriptor)
	return buf, nil
}

func EncodeInput2(data []byte) ([uhidEventSize]byte, error) {
	var buf [uhidEventSize]byte
	if len(data) == 0 || len(data) > uhidDataMax {
		return buf, fmt.Errorf("uhid input2: payload size %d out of range [1..%d]", len(data), uhidDataMax)
	}
	binary.LittleEndian.PutUint32(buf[0:4], uhidInput2)
	binary.LittleEndian.PutUint16(buf[4:6], uint16(len(data)))
	copy(buf[6:], data)
	return buf, nil
}

func EncodeGetReportReply(id uint32, errCode uint16, data []byte) ([uhidEventSize]byte, error) {
	var buf [uhidEventSize]byte
	if len(data) > uhidDataMax {
		return buf, fmt.Errorf("uhid get_report_reply: data size %d exceeds %d", len(data), uhidDataMax)
	}
	binary.LittleEndian.PutUint32(buf[0:4], uhidGetReportReply)
	binary.LittleEndian.PutUint32(buf[4:8], id)
	binary.LittleEndian.PutUint16(buf[8:10], errCode)
	binary.LittleEndian.PutUint16(buf[10:12], uint16(len(data)))
	copy(buf[12:], data)
	return buf, nil
}

func EncodeSetReportReply(id uint32, errCode uint16) [uhidEventSize]byte {
	var buf [uhidEventSize]byte
	binary.LittleEndian.PutUint32(buf[0:4], uhidSetReportReply)
	binary.LittleEndian.PutUint32(buf[4:8], id)
	binary.LittleEndian.PutUint16(buf[8:10], errCode)
	return buf
}

func EncodeDestroy() [uhidEventSize]byte {
	var buf [uhidEventSize]byte
	binary.LittleEndian.PutUint32(buf[0:4], uhidDestroy)
	return buf
}

func DecodeEvent(raw []byte) (UHIDEvent, error) {
	if len(raw) < 4 {
		return UHIDEvent{}, fmt.Errorf("uhid event too short: %d bytes", len(raw))
	}
	ev := UHIDEvent{
		Type: binary.LittleEndian.Uint32(raw[0:4]),
	}
	switch ev.Type {
	case uhidStart:
		if len(raw) >= 12 {
			ev.DevFlags = binary.LittleEndian.Uint64(raw[4:12])
		}
	case uhidStop, uhidOpen, uhidClose:
		// No payload fields.
	case uhidOutput:
		if len(raw) < 4103 {
			return ev, fmt.Errorf("uhid output event too short: %d", len(raw))
		}
		size := binary.LittleEndian.Uint16(raw[4100:4102])
		if int(size) > uhidDataMax {
			return ev, fmt.Errorf("uhid output size %d exceeds %d", size, uhidDataMax)
		}
		ev.RType = raw[4102]
		ev.Data = append([]byte(nil), raw[4:4+int(size)]...)
	case uhidGetReport:
		if len(raw) < 10 {
			return ev, fmt.Errorf("uhid get_report too short: %d", len(raw))
		}
		ev.ID = binary.LittleEndian.Uint32(raw[4:8])
		ev.RNum = raw[8]
		ev.RType = raw[9]
	case uhidSetReport:
		if len(raw) < 12 {
			return ev, fmt.Errorf("uhid set_report too short: %d", len(raw))
		}
		ev.ID = binary.LittleEndian.Uint32(raw[4:8])
		ev.RNum = raw[8]
		ev.RType = raw[9]
		size := binary.LittleEndian.Uint16(raw[10:12])
		if int(size) > uhidDataMax || 12+int(size) > len(raw) {
			return ev, fmt.Errorf("uhid set_report size %d invalid for len %d", size, len(raw))
		}
		ev.Data = append([]byte(nil), raw[12:12+int(size)]...)
	}
	return ev, nil
}

func copyCString(dst []byte, s string) {
	if len(dst) == 0 {
		return
	}
	n := len(s)
	if n >= len(dst) {
		n = len(dst) - 1
	}
	copy(dst[:n], s[:n])
}
