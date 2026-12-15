package session

import (
	"context"
	"encoding/binary"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/bal16/thumbwave/host/internal/transport"
)

func makeRawUDPPacket(sessionID uint32, extra []byte) []byte {
	pkt := make([]byte, transport.HeaderSize+len(extra))
	pkt[0] = transport.Magic0
	pkt[1] = transport.Magic1
	pkt[2] = transport.ProtocolVersion
	pkt[3] = transport.MsgPing
	binary.LittleEndian.PutUint32(pkt[4:8], sessionID)
	copy(pkt[transport.HeaderSize:], extra)
	return pkt
}

func TestUDPDemuxerHandlePacketRoutingAndDrops(t *testing.T) {
	d := NewUDPDemuxer(nil)

	var (
		mu       sync.Mutex
		gotA     [][]byte
		gotB     [][]byte
		fromAddr net.Addr
	)

	d.Register(0x11223344, func(pkt []byte, from net.Addr) {
		mu.Lock()
		gotA = append(gotA, append([]byte(nil), pkt...))
		fromAddr = from
		mu.Unlock()
	})
	d.Register(0x55667788, func(pkt []byte, from net.Addr) {
		mu.Lock()
		gotB = append(gotB, append([]byte(nil), pkt...))
		mu.Unlock()
	})

	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40001}

	// Short packet (< HeaderSize) is silently dropped.
	d.HandlePacket(make([]byte, transport.HeaderSize-1), addr)
	// Zero session_id is silently dropped.
	d.HandlePacket(makeRawUDPPacket(0, []byte("zero")), addr)
	// Unknown session_id is silently dropped.
	d.HandlePacket(makeRawUDPPacket(0xdeadbeef, []byte("unknown")), addr)

	// Valid packets route to their respective handlers.
	d.HandlePacket(makeRawUDPPacket(0x11223344, []byte("alpha")), addr)
	d.HandlePacket(makeRawUDPPacket(0x55667788, []byte("beta")), addr)

	// After Unregister, packets for that session_id are dropped.
	d.Unregister(0x11223344)
	d.HandlePacket(makeRawUDPPacket(0x11223344, []byte("after")), addr)

	mu.Lock()
	defer mu.Unlock()
	if len(gotA) != 1 || string(gotA[0][transport.HeaderSize:]) != "alpha" {
		t.Fatalf("handler A got %d packets, want 1 ('alpha')", len(gotA))
	}
	if fromAddr != addr {
		t.Fatalf("handler A from = %v, want %v", fromAddr, addr)
	}
	if len(gotB) != 1 || string(gotB[0][transport.HeaderSize:]) != "beta" {
		t.Fatalf("handler B got %d packets, want 1 ('beta')", len(gotB))
	}
}

func TestUDPDemuxerShortPacketWithKnownSessionIDRoutesToHandler(t *testing.T) {
	d := NewUDPDemuxer(nil)
	got := 0
	d.Register(0x11223344, func(pkt []byte, from net.Addr) { got++ })

	addr := &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 40001}
	// 12 bytes: too short for a valid header, but carries a known session_id,
	// so the session handler sees (and counts) the dropped packet.
	short := make([]byte, 12)
	binary.LittleEndian.PutUint32(short[4:8], 0x11223344)
	d.HandlePacket(short, addr)
	if got != 1 {
		t.Fatalf("handler got %d short packets, want 1", got)
	}

	// Fewer than 8 bytes cannot carry a session_id and stays unattributable.
	d.HandlePacket(make([]byte, 7), addr)
	if got != 1 {
		t.Fatalf("handler got %d packets after 7-byte packet, want 1", got)
	}
}

func TestUDPDemuxerRunLoopbackAndSendTo(t *testing.T) {
	srvConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen server udp: %v", err)
	}
	defer srvConn.Close()

	cliConn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatalf("listen client udp: %v", err)
	}
	defer cliConn.Close()

	d := NewUDPDemuxer(srvConn)
	received := make(chan net.Addr, 1)
	d.Register(0x12345678, func(pkt []byte, from net.Addr) {
		if err := d.SendTo([]byte("pong-reply"), from); err != nil {
			t.Errorf("SendTo: %v", err)
		}
		received <- from
	})

	ctx, cancel := context.WithCancel(context.Background())
	runDone := make(chan error, 1)
	go func() {
		runDone <- d.Run(ctx)
	}()

	pkt := makeRawUDPPacket(0x12345678, []byte("hello"))
	if _, err := cliConn.WriteToUDP(pkt, srvConn.LocalAddr().(*net.UDPAddr)); err != nil {
		t.Fatalf("client write udp: %v", err)
	}

	select {
	case <-received:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for demuxer handler")
	}

	_ = cliConn.SetReadDeadline(time.Now().Add(2 * time.Second))
	buf := make([]byte, 64)
	n, _, err := cliConn.ReadFromUDP(buf)
	if err != nil {
		t.Fatalf("client read reply: %v", err)
	}
	if string(buf[:n]) != "pong-reply" {
		t.Fatalf("reply = %q, want %q", string(buf[:n]), "pong-reply")
	}

	cancel()
	select {
	case err := <-runDone:
		if err != nil && err != context.Canceled {
			t.Fatalf("Run returned unexpected error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not exit on context cancel")
	}
}
