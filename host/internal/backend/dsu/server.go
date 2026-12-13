package dsu

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
)

const (
	defaultListenAddr        = "127.0.0.1:26760"
	defaultServerID   uint32 = 0x54574453 // "TWDS"
	defaultSubTimeout        = 5 * time.Second
)

// Config configures a Cemuhook DSU UDP Server.
type Config struct {
	Addr                string
	ServerID            uint32
	SubscriptionTimeout time.Duration
	Now                 func() time.Time
}

type slotState struct {
	connected bool
	counter   uint32
	input     model.InputState
	motion    dsuMotion
}

type subscriber struct {
	addr    *net.UDPAddr
	expires time.Time
}

// Server is a pure-Go Cemuhook DSU UDP motion sidecar server implementing backend.MotionSink.
type Server struct {
	addr       string
	serverID   uint32
	subTimeout time.Duration
	now        func() time.Time

	mu     sync.Mutex
	conn   *net.UDPConn
	closed bool
	slots  [maxSlots]slotState
	subs   [maxSlots]map[string]subscriber

	wg        sync.WaitGroup
	closeOnce sync.Once
}

// NewServer creates a new Cemuhook DSU UDP server with the given configuration.
func NewServer(cfg Config) (*Server, error) {
	addr := cfg.Addr
	if addr == "" {
		addr = defaultListenAddr
	}
	serverID := cfg.ServerID
	if serverID == 0 {
		serverID = defaultServerID
	}
	subTimeout := cfg.SubscriptionTimeout
	if subTimeout <= 0 {
		subTimeout = defaultSubTimeout
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	s := &Server{
		addr:       addr,
		serverID:   serverID,
		subTimeout: subTimeout,
		now:        nowFn,
	}
	for i := range s.subs {
		s.subs[i] = make(map[string]subscriber)
	}
	return s, nil
}

// Start binds the UDP socket and starts serving Cemuhook DSU requests.
func (s *Server) Start() error {
	udpAddr, err := net.ResolveUDPAddr("udp", s.addr)
	if err != nil {
		return fmt.Errorf("dsu resolve %s: %w", s.addr, err)
	}
	conn, err := net.ListenUDP("udp", udpAddr)
	if err != nil {
		return fmt.Errorf("dsu listen %s: %w", s.addr, err)
	}

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		_ = conn.Close()
		return fmt.Errorf("dsu start: %w", backend.ErrClosed)
	}
	s.conn = conn
	s.mu.Unlock()

	s.wg.Add(1)
	go s.readLoop(conn)
	return nil
}

// Close stops the DSU server and waits for the reader goroutine to exit.
func (s *Server) Close() error {
	var closeErr error
	s.closeOnce.Do(func() {
		s.mu.Lock()
		s.closed = true
		conn := s.conn
		s.conn = nil
		s.mu.Unlock()
		if conn != nil {
			closeErr = conn.Close()
		}
		s.wg.Wait()
	})
	return closeErr
}

// Addr returns the bound UDP address string, or empty if not started.
func (s *Server) Addr() string {
	s.mu.Lock()
	conn := s.conn
	s.mu.Unlock()
	if conn == nil {
		return ""
	}
	return conn.LocalAddr().String()
}

// SetSlotConnected marks a player slot as connected or disconnected.
// Disconnecting resets the slot's input, motion, and counter state.
func (s *Server) SetSlotConnected(slot int, connected bool) {
	if slot < 0 || slot >= maxSlots {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !connected {
		s.slots[slot] = slotState{}
		return
	}
	s.slots[slot].connected = true
}

// ApplyInput updates the slot's current button, stick, and trigger state for DSU packets.
func (s *Server) ApplyInput(slot int, in model.InputState) error {
	if slot < 0 || slot >= maxSlots {
		return fmt.Errorf("dsu apply input: %w: %d", backend.ErrInvalidSlot, slot)
	}
	s.mu.Lock()
	s.slots[slot].input = in
	s.mu.Unlock()
	return nil
}

// ApplyMotion validates m, updates the slot's motion state, and pushes a 100-byte
// pad data packet to all active subscribers for that slot.
func (s *Server) ApplyMotion(slot int, m model.Motion) error {
	if slot < 0 || slot >= maxSlots {
		return fmt.Errorf("dsu apply motion: %w: %d", backend.ErrInvalidSlot, slot)
	}
	if err := m.Validate(); err != nil {
		return fmt.Errorf("dsu apply motion: %w", err)
	}

	dm := convertMotion(m)
	now := s.now()

	s.mu.Lock()
	conn := s.conn
	if s.closed || conn == nil {
		s.slots[slot].motion = dm
		s.mu.Unlock()
		return nil
	}
	st := &s.slots[slot]
	st.motion = dm
	st.counter++
	pkt := encodePadDataResponse(s.serverID, slot, st.connected, st.counter, st.input, st.motion)
	targets := s.activeSubscribersLocked(slot, now)
	s.mu.Unlock()

	for _, addr := range targets {
		_, _ = conn.WriteToUDP(pkt, addr)
	}
	return nil
}

func (s *Server) activeSubscribersLocked(slot int, now time.Time) []*net.UDPAddr {
	m := s.subs[slot]
	if len(m) == 0 {
		return nil
	}
	targets := make([]*net.UDPAddr, 0, len(m))
	for key, sub := range m {
		if now.After(sub.expires) {
			delete(m, key)
			continue
		}
		targets = append(targets, sub.addr)
	}
	return targets
}

func (s *Server) readLoop(conn *net.UDPConn) {
	defer s.wg.Done()
	buf := make([]byte, 1024)
	for {
		n, remote, err := conn.ReadFromUDP(buf)
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			continue
		}
		s.handlePacket(conn, buf[:n], remote)
	}
}

func (s *Server) handlePacket(conn *net.UDPConn, raw []byte, remote *net.UDPAddr) {
	req, ok := parseRequest(raw)
	if !ok {
		return
	}

	switch req.msgType {
	case msgTypeVersion:
		pkt := encodeVersionResponse(s.serverID)
		_, _ = conn.WriteToUDP(pkt, remote)

	case msgTypePortInfo:
		if len(req.payload) < 4 {
			return
		}
		count := int(int32(binary.LittleEndian.Uint32(req.payload[0:4])))
		if count <= 0 || count > maxSlots || len(req.payload) < 4+count {
			return
		}
		var pkts [][]byte
		s.mu.Lock()
		for i := range count {
			slot := int(req.payload[4+i])
			if slot < 0 || slot >= maxSlots {
				continue
			}
			pkts = append(pkts, encodePortInfoResponse(s.serverID, slot, s.slots[slot].connected))
		}
		s.mu.Unlock()
		for _, pkt := range pkts {
			_, _ = conn.WriteToUDP(pkt, remote)
		}

	case msgTypePadData:
		if len(req.payload) < 8 {
			return
		}
		flags := req.payload[0]
		reqSlot := int(req.payload[1])
		var reqMAC [6]byte
		copy(reqMAC[:], req.payload[2:8])

		matched := matchedSlots(flags, reqSlot, reqMAC)
		if len(matched) == 0 {
			return
		}

		now := s.now()
		expires := now.Add(s.subTimeout)
		key := remote.String()

		pkts := make([][]byte, 0, len(matched))
		s.mu.Lock()
		for _, slot := range matched {
			s.subs[slot][key] = subscriber{addr: remote, expires: expires}
			st := &s.slots[slot]
			st.counter++
			pkts = append(pkts, encodePadDataResponse(s.serverID, slot, st.connected, st.counter, st.input, st.motion))
		}
		s.mu.Unlock()

		for _, pkt := range pkts {
			_, _ = conn.WriteToUDP(pkt, remote)
		}
	}
}

func matchedSlots(flags uint8, reqSlot int, reqMAC [6]byte) []int {
	if flags == 0 {
		return []int{0, 1, 2, 3}
	}
	var seen [maxSlots]bool
	var out []int
	if flags&1 != 0 && reqSlot >= 0 && reqSlot < maxSlots {
		seen[reqSlot] = true
		out = append(out, reqSlot)
	}
	if flags&2 != 0 {
		for slot := range maxSlots {
			if !seen[slot] && slotMAC(slot) == reqMAC {
				seen[slot] = true
				out = append(out, slot)
			}
		}
	}
	return out
}
