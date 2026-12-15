package session

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/bal16/thumbwave/host/internal/transport"
)

var (
	ErrNoUDPConn    = errors.New("udp demuxer has no UDPConn")
	ErrNoRemoteAddr = errors.New("nil remote UDP address")
)

// UDPDemuxer reads datagrams from a single shared UDP socket and routes them
// to registered session handlers by the 4-byte little-endian session_id.
type UDPDemuxer struct {
	conn *net.UDPConn

	mu       sync.RWMutex
	handlers map[uint32]func(pkt []byte, from net.Addr)
}

// NewUDPDemuxer creates a UDPDemuxer bound to conn (may be nil for direct HandlePacket tests).
func NewUDPDemuxer(conn *net.UDPConn) *UDPDemuxer {
	return &UDPDemuxer{
		conn:     conn,
		handlers: make(map[uint32]func(pkt []byte, from net.Addr)),
	}
}

// Register binds a receive handler to a non-zero session_id.
func (d *UDPDemuxer) Register(sessionID uint32, handler func(pkt []byte, from net.Addr)) {
	if sessionID == 0 || handler == nil {
		return
	}
	d.mu.Lock()
	d.handlers[sessionID] = handler
	d.mu.Unlock()
}

// Unregister removes the receive handler for sessionID.
func (d *UDPDemuxer) Unregister(sessionID uint32) {
	d.mu.Lock()
	delete(d.handlers, sessionID)
	d.mu.Unlock()
}

// HandlePacket routes a single datagram by its 4-byte little-endian session_id at offset 4..7.
// Packets too short to carry a session_id, or with zero/unknown session_id, are silently
// dropped: no session exists to attribute them to. Short packets that do carry a known
// session_id are routed to the handler, which counts them as dropped (decrypt/decode views
// them as failures) instead of losing the failure silently.
func (d *UDPDemuxer) HandlePacket(pkt []byte, from net.Addr) {
	if len(pkt) < 8 {
		return
	}
	sessionID := binary.LittleEndian.Uint32(pkt[4:8])
	if sessionID == 0 {
		return
	}

	d.mu.RLock()
	h := d.handlers[sessionID]
	d.mu.RUnlock()
	if h == nil {
		return
	}
	h(pkt, from)
}

// Run reads datagrams from the UDP socket until ctx is canceled or the socket is closed.
func (d *UDPDemuxer) Run(ctx context.Context) error {
	if d.conn == nil {
		return fmt.Errorf("udp demuxer run: %w", ErrNoUDPConn)
	}

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = d.conn.SetReadDeadline(time.Now())
		case <-done:
		}
	}()

	buf := make([]byte, transport.MaxDatagramSize+1)
	for {
		n, from, err := d.conn.ReadFromUDP(buf)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return fmt.Errorf("udp demuxer read: %w", err)
		}
		d.HandlePacket(buf[:n], from)
	}
}

// SendTo writes an outbound UDP datagram to addr.
func (d *UDPDemuxer) SendTo(pkt []byte, addr net.Addr) error {
	if d.conn == nil {
		return fmt.Errorf("udp demuxer send: %w", ErrNoUDPConn)
	}
	if addr == nil {
		return fmt.Errorf("udp demuxer send: %w", ErrNoRemoteAddr)
	}
	if _, err := d.conn.WriteTo(pkt, addr); err != nil {
		return fmt.Errorf("udp demuxer send: %w", err)
	}
	return nil
}
