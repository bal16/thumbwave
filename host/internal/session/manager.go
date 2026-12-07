package session

import (
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/bal16/thumbwave/host/internal/backend"
	"github.com/bal16/thumbwave/host/internal/model"
	"github.com/bal16/thumbwave/host/internal/transport"
)

const (
	DefaultMaxSlots        = 4
	DefaultWatchdogTimeout = 2 * time.Second
	DefaultPingInterval    = 200 * time.Millisecond

	stopAllWriteTimeout = 50 * time.Millisecond
)

var (
	ErrNilBackendFactory = errors.New("nil backend factory")
	ErrInvalidAttach     = errors.New("invalid attach arguments")
	ErrManagerClosed     = errors.New("session manager closed")
	ErrSlotUnavailable   = errors.New("no free player slot")
)

// Config configures a session Manager.
type Config struct {
	BackendFactory  func() backend.Backend
	MaxSlots        int
	WatchdogTimeout time.Duration
	PingInterval    time.Duration
	Demuxer         *UDPDemuxer
}

// Manager owns Player Slots, active client sessions, and session superseding.
type Manager struct {
	backendFactory  func() backend.Backend
	maxSlots        int
	watchdogTimeout time.Duration
	pingInterval    time.Duration
	demuxer         *UDPDemuxer

	mu       sync.Mutex
	closed   bool
	slots    []*Session
	byClient map[string]*Session
	byID     map[uint32]*Session
}

// NewManager creates a Manager with validated configuration and defaults.
func NewManager(cfg Config) (*Manager, error) {
	if cfg.BackendFactory == nil {
		return nil, fmt.Errorf("new session manager: %w", ErrNilBackendFactory)
	}
	maxSlots := cfg.MaxSlots
	if maxSlots <= 0 {
		maxSlots = DefaultMaxSlots
	}
	watchdogTimeout := cfg.WatchdogTimeout
	if watchdogTimeout <= 0 {
		watchdogTimeout = DefaultWatchdogTimeout
	}
	pingInterval := cfg.PingInterval
	if pingInterval <= 0 {
		pingInterval = DefaultPingInterval
	}

	return &Manager{
		backendFactory:  cfg.BackendFactory,
		maxSlots:        maxSlots,
		watchdogTimeout: watchdogTimeout,
		pingInterval:    pingInterval,
		demuxer:         cfg.Demuxer,
		slots:           make([]*Session, maxSlots),
		byClient:        make(map[string]*Session),
		byID:            make(map[uint32]*Session),
	}, nil
}

// Attach binds a paired NoiseConn for clientKey to a Player Slot, superseding
// any active session for the same clientKey without closing its Backend (resetting
// virtual input to neutral and sending best-effort StopAll to the old session).
func (m *Manager) Attach(nc *transport.NoiseConn, clientKey []byte, caps model.ClientCaps) (*Session, error) {
	if nc == nil || len(clientKey) == 0 {
		return nil, fmt.Errorf("attach session: %w", ErrInvalidAttach)
	}

	secret, err := transport.NewUDPMasterSecret(nil)
	if err != nil {
		return nil, fmt.Errorf("attach session: %w", err)
	}
	kC2H, kH2C, err := transport.DeriveUDPKeys(secret[:], nc.HandshakeHash())
	if err != nil {
		return nil, fmt.Errorf("attach session: %w", err)
	}

	keyStr := string(clientKey)

	var (
		slot       int = -1
		be         backend.Backend
		sessionID  uint32
		superseded *Session
	)

	for {
		m.mu.Lock()
		if m.closed {
			m.mu.Unlock()
			return nil, fmt.Errorf("attach session: %w", ErrManagerClosed)
		}

		// Allocate a fresh non-zero session_id not currently in use.
		sessionID, err = m.allocSessionIDLocked()
		if err != nil {
			m.mu.Unlock()
			return nil, fmt.Errorf("attach session: %w", err)
		}

		if existing := m.byClient[keyStr]; existing != nil {
			if existing.trySupersede() {
				slot = existing.slot
				be = existing.backend
				superseded = existing
				break
			}
			// Existing session is already tearing down; wait for it and retry.
			doneCh := existing.done
			m.mu.Unlock()
			<-doneCh
			continue
		}

		// Find lowest free player slot.
		for i, s := range m.slots {
			if s == nil {
				slot = i
				break
			}
		}
		if slot < 0 {
			m.mu.Unlock()
			bestEffortWriteControl(nc, transport.ControlError{
				Code:    transport.ErrCodeSlotUnavailable,
				Name:    "slot_unavailable",
				Message: "no free player slot",
			}, stopAllWriteTimeout)
			return nil, fmt.Errorf("attach session: %w", ErrSlotUnavailable)
		}

		be = m.backendFactory()
		if err := be.Create(slot, caps); err != nil {
			m.mu.Unlock()
			bestEffortWriteControl(nc, transport.ControlError{
				Code:    transport.ErrCodeBackendUnavailable,
				Name:    "backend_unavailable",
				Message: err.Error(),
			}, stopAllWriteTimeout)
			return nil, fmt.Errorf("attach session: create backend: %w", err)
		}
		break
	}

	// Host sends with kH2C and receives with kC2H.
	udpCipher, err := transport.NewUDPCipher(sessionID, kH2C, kC2H)
	if err != nil {
		if superseded == nil {
			_ = be.Close()
		}
		m.mu.Unlock()
		return nil, fmt.Errorf("attach session: %w", err)
	}

	sess := &Session{
		mgr:             m,
		id:              sessionID,
		slot:            slot,
		clientKey:       keyStr,
		nc:              nc,
		backend:         be,
		udpCipher:       udpCipher,
		demuxer:         m.demuxer,
		watchdogTimeout: m.watchdogTimeout,
		pingInterval:    m.pingInterval,
		startedAt:       time.Now(),
		inputCh:         make(chan model.InputState, 1),
		motionCh:        make(chan model.Motion, 1),
		stopCh:          make(chan struct{}),
		done:            make(chan struct{}),
	}

	// Hold sess.mu across publication until goroutines start so concurrent Close/supersede
	// cannot race WaitGroup.Add/Wait or leak demuxer registration.
	sess.mu.Lock()
	if superseded != nil {
		delete(m.byID, superseded.id)
	}
	m.slots[slot] = sess
	m.byClient[keyStr] = sess
	m.byID[sessionID] = sess
	m.mu.Unlock()

	// Stop the superseded session's goroutines before starting the new session on the same backend.
	if superseded != nil {
		superseded.finishSuperseded()
	}

	// Register UDP handler and start goroutines under sess.mu, then unlock BEFORE
	// network I/O (WriteControl) so Manager.Close()/supersede can never deadlock on a stalled peer.
	if m.demuxer != nil {
		m.demuxer.Register(sessionID, sess.handleUDP)
	}
	sess.start()
	sess.mu.Unlock()

	err = nc.WriteControl(transport.SlotAssigned{
		SlotIndex:       uint8(slot),
		ActiveMode:      be.Name(),
		SessionID:       sessionID,
		UDPMasterSecret: base64.RawURLEncoding.EncodeToString(secret[:]),
	})
	if err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("attach session: write slot_assigned: %w", err)
	}
	return sess, nil
}

func (m *Manager) allocSessionIDLocked() (uint32, error) {
	for {
		id, err := transport.NewUDPSessionID(nil)
		if err != nil {
			return 0, err
		}
		if _, exists := m.byID[id]; !exists {
			return id, nil
		}
	}
}

func (m *Manager) releaseSession(s *Session) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.slot >= 0 && s.slot < len(m.slots) && m.slots[s.slot] == s {
		m.slots[s.slot] = nil
	}
	if m.byClient[s.clientKey] == s {
		delete(m.byClient, s.clientKey)
	}
	if m.byID[s.id] == s {
		delete(m.byID, s.id)
	}
}

// ActiveSessions returns the number of currently active sessions.
func (m *Manager) ActiveSessions() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, s := range m.slots {
		if s != nil {
			count++
		}
	}
	return count
}

// SessionBySlot returns the active session at slot, or nil if out of range or empty.
func (m *Manager) SessionBySlot(slot int) *Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slot < 0 || slot >= len(m.slots) {
		return nil
	}
	return m.slots[slot]
}

// DisconnectClient immediately closes any active session belonging to clientKey.
func (m *Manager) DisconnectClient(clientKey []byte) bool {
	if len(clientKey) == 0 {
		return false
	}
	m.mu.Lock()
	sess := m.byClient[string(clientKey)]
	m.mu.Unlock()
	if sess == nil {
		return false
	}
	_ = sess.Close()
	return true
}

// Close shuts down all active sessions and their virtual backends.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	var active []*Session
	for _, s := range m.slots {
		if s != nil {
			active = append(active, s)
		}
	}
	m.mu.Unlock()

	for _, s := range active {
		_ = s.Close()
	}
	return nil
}

// Session represents one active client connection bound to a Player Slot and Backend.
type Session struct {
	mgr             *Manager
	id              uint32
	slot            int
	clientKey       string
	nc              *transport.NoiseConn
	backend         backend.Backend
	udpCipher       *transport.UDPCipher
	demuxer         *UDPDemuxer
	watchdogTimeout time.Duration
	pingInterval    time.Duration
	startedAt       time.Time

	inputCh  chan model.InputState
	motionCh chan model.Motion
	stopCh   chan struct{}
	done     chan struct{}
	wg       sync.WaitGroup

	lastSeenNs atomic.Int64 // monotonic nanoseconds elapsed since startedAt
	rumbleSeq  atomic.Uint32
	pingToken  atomic.Uint32

	inputMu    sync.Mutex
	hasInput   bool
	lastSeq    uint16
	hasMotion  bool
	lastMotion uint64

	lightbarMu sync.Mutex
	lightbar   [3]uint8
	playerLED  uint8

	mu         sync.Mutex
	closing    bool
	superseded bool
}

func (s *Session) ID() uint32            { return s.id }
func (s *Session) Slot() int             { return s.slot }
func (s *Session) ActiveMode() string    { return s.backend.Name() }
func (s *Session) RemoteAddr() net.Addr  { return s.udpCipher.RemoteAddr() }
func (s *Session) Done() <-chan struct{} { return s.done }

func (s *Session) start() {
	s.wg.Add(4)
	go s.controlReader()
	go s.inputApplier()
	go s.feedbackWriter()
	go s.watchdog()
}

func (s *Session) trySupersede() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return false
	}
	s.closing = true
	s.superseded = true
	return true
}

func (s *Session) finishSuperseded() {
	if s.demuxer != nil {
		s.demuxer.Unregister(s.id)
	}
	bestEffortWriteControl(s.nc, transport.StopAll{RumbleSeq: s.nextRumbleSeq()}, stopAllWriteTimeout)
	close(s.stopCh)
	_ = s.nc.Close()
	s.wg.Wait()
	_ = s.backend.ApplyInput(model.NeutralInputState(0))
	close(s.done)
}

// Close terminates the session (if not already closing/superseded), sends StopAll,
// resets the virtual backend to neutral, closes the backend, and frees the Player Slot.
func (s *Session) Close() error {
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		<-s.done
		return nil
	}
	s.closing = true
	s.mu.Unlock()

	if s.demuxer != nil {
		s.demuxer.Unregister(s.id)
	}

	seq := s.nextRumbleSeq()
	if addr := s.udpCipher.RemoteAddr(); addr != nil && s.demuxer != nil {
		if rbuf, err := transport.EncodeRumble(transport.RumblePacket{
			RumbleSeq: seq,
			Op:        transport.RumbleOpStopAll,
		}); err == nil {
			if pkt, err := s.udpCipher.Seal(transport.MsgRumble, rbuf[:]); err == nil {
				_ = s.demuxer.SendTo(pkt, addr)
			}
		}
	}
	bestEffortWriteControl(s.nc, transport.StopAll{RumbleSeq: seq}, stopAllWriteTimeout)
	bestEffortWriteControl(s.nc, transport.Disconnect{Code: "session_closed", Message: "session closed"}, stopAllWriteTimeout)

	close(s.stopCh)
	_ = s.nc.Close()
	s.wg.Wait()

	_ = s.backend.ApplyInput(model.NeutralInputState(0))
	_ = s.backend.Close()
	s.mgr.releaseSession(s)
	close(s.done)
	return nil
}

func (s *Session) nextRumbleSeq() uint16 {
	return uint16(s.rumbleSeq.Add(1))
}

func (s *Session) touchLiveness() {
	s.lastSeenNs.Store(int64(time.Since(s.startedAt)))
}

func (s *Session) monotonicMicros() uint64 {
	us := time.Since(s.startedAt).Microseconds()
	if us < 0 {
		return 0
	}
	return uint64(us)
}

func (s *Session) handleUDP(pkt []byte, from net.Addr) {
	hdr, pt, err := s.udpCipher.Open(pkt, from)
	if err != nil {
		return
	}
	s.touchLiveness()

	switch hdr.Type {
	case transport.MsgPing:
		ping, err := transport.DecodePing(pt)
		if err != nil {
			return
		}
		pong := transport.EncodePong(transport.PongPacket{
			Token:           ping.Token,
			TimestampUs:     ping.TimestampUs,
			PeerTimestampUs: s.monotonicMicros(),
		})
		if addr := s.udpCipher.RemoteAddr(); addr != nil && s.demuxer != nil {
			if out, err := s.udpCipher.Seal(transport.MsgPong, pong[:]); err == nil {
				_ = s.demuxer.SendTo(out, addr)
			}
		}

	case transport.MsgPong:
		_, _ = transport.DecodePong(pt)

	case transport.MsgInputState:
		in, err := transport.DecodeInputState(pt)
		if err != nil {
			return
		}
		state := model.InputState{
			Seq:     in.Seq,
			Buttons: in.Buttons,
			LX:      in.LX,
			LY:      in.LY,
			RX:      in.RX,
			RY:      in.RY,
			LT:      in.LT,
			RT:      in.RT,
		}
		s.enqueueInput(state)

	case transport.MsgMotion:
		mp, err := transport.DecodeMotion(pt)
		if err != nil {
			return
		}
		s.enqueueMotion(hdr.Counter, model.Motion{
			TimestampUs: mp.TimestampUs,
			Accel:       mp.Accel,
			Gyro:        mp.Gyro,
			Rotation:    mp.Rotation,
		})
	}
}

func (s *Session) enqueueMotion(counter uint64, m model.Motion) {
	s.inputMu.Lock()
	if s.hasMotion && counter < s.lastMotion {
		s.inputMu.Unlock()
		return
	}
	s.hasMotion = true
	s.lastMotion = counter
	s.inputMu.Unlock()

	select {
	case s.motionCh <- m:
	default:
		select {
		case <-s.motionCh:
		default:
		}
		select {
		case s.motionCh <- m:
		default:
		}
	}
}

func (s *Session) enqueueInput(state model.InputState) {
	s.inputMu.Lock()
	if s.hasInput && !transport.SeqAfter(state.Seq, s.lastSeq) {
		s.inputMu.Unlock()
		return
	}
	s.hasInput = true
	s.lastSeq = state.Seq
	s.inputMu.Unlock()

	select {
	case s.inputCh <- state:
	default:
		select {
		case <-s.inputCh:
		default:
		}
		select {
		case s.inputCh <- state:
		default:
		}
	}
}

func (s *Session) controlReader() {
	defer s.wg.Done()
	for {
		msgType, _, err := s.nc.ReadControl()
		if err != nil {
			if errors.Is(err, transport.ErrUnknownControlType) {
				s.touchLiveness()
				continue
			}
			go func() { _ = s.Close() }()
			return
		}
		s.touchLiveness()

		switch msgType {
		case transport.CtrlDisconnect:
			go func() { _ = s.Close() }()
			return
		case transport.CtrlSetMode:
			_ = s.nc.WriteControl(transport.ModeChanged{
				ActiveMode: s.backend.Name(),
				Switching:  false,
			})
		}
	}
}

func (s *Session) inputApplier() {
	defer s.wg.Done()
	for {
		select {
		case <-s.stopCh:
			return
		case state := <-s.inputCh:
			_ = s.backend.ApplyInput(state)
		case m := <-s.motionCh:
			_ = s.backend.ApplyMotion(m)
		}
	}
}

func (s *Session) feedbackWriter() {
	defer s.wg.Done()
	fbCh := s.backend.Feedback()
	for {
		select {
		case <-s.stopCh:
			return
		case fb, ok := <-fbCh:
			if !ok {
				return
			}
			s.sendFeedback(fb)
		}
	}
}

func (s *Session) sendFeedback(fb model.Feedback) {
	if s.demuxer == nil {
		return
	}
	addr := s.udpCipher.RemoteAddr()
	if addr == nil {
		return
	}

	if fb.Rumble != nil {
		rbuf, err := transport.EncodeRumble(transport.RumblePacket{
			RumbleSeq:  s.nextRumbleSeq(),
			EffectID:   fb.Rumble.ID,
			Op:         uint8(fb.Rumble.Op),
			Strong:     fb.Rumble.Strong,
			Weak:       fb.Rumble.Weak,
			DurationMs: clampDurationMs(fb.Rumble.Duration),
			DelayMs:    clampDurationMs(fb.Rumble.Delay),
		})
		if err == nil {
			if pkt, err := s.udpCipher.Seal(transport.MsgRumble, rbuf[:]); err == nil {
				_ = s.demuxer.SendTo(pkt, addr)
			}
		}
	}

	if fb.Lightbar != nil || fb.PlayerLED != nil {
		s.lightbarMu.Lock()
		if fb.Lightbar != nil {
			s.lightbar = *fb.Lightbar
		}
		if fb.PlayerLED != nil {
			s.playerLED = *fb.PlayerLED
		}
		lb := transport.EncodeLightbar(transport.LightbarPacket{
			R:         s.lightbar[0],
			G:         s.lightbar[1],
			B:         s.lightbar[2],
			PlayerLED: s.playerLED,
		})
		s.lightbarMu.Unlock()

		if pkt, err := s.udpCipher.Seal(transport.MsgLightbar, lb[:]); err == nil {
			_ = s.demuxer.SendTo(pkt, addr)
		}
	}
}

func (s *Session) watchdog() {
	defer s.wg.Done()
	tickInterval := min(s.pingInterval, s.watchdogTimeout/4)
	if tickInterval < 5*time.Millisecond {
		tickInterval = 5 * time.Millisecond
	}
	ticker := time.NewTicker(tickInterval)
	defer ticker.Stop()

	lastPing := time.Now()
	for {
		select {
		case <-s.stopCh:
			return
		case now := <-ticker.C:
			if time.Duration(int64(time.Since(s.startedAt))-s.lastSeenNs.Load()) >= s.watchdogTimeout {
				go func() { _ = s.Close() }()
				return
			}
			if now.Sub(lastPing) >= s.pingInterval {
				if addr := s.udpCipher.RemoteAddr(); addr != nil && s.demuxer != nil {
					pt := transport.EncodePing(transport.PingPacket{
						Token:       s.pingToken.Add(1),
						TimestampUs: s.monotonicMicros(),
					})
					if pkt, err := s.udpCipher.Seal(transport.MsgPing, pt[:]); err == nil {
						_ = s.demuxer.SendTo(pkt, addr)
					}
				}
				lastPing = now
			}
		}
	}
}

func clampDurationMs(d time.Duration) uint16 {
	if d <= 0 {
		return 0
	}
	ms := d.Milliseconds()
	if ms > math.MaxUint16 {
		return math.MaxUint16
	}
	return uint16(ms)
}

func bestEffortWriteControl(nc *transport.NoiseConn, msg transport.ControlMessage, timeout time.Duration) {
	done := make(chan struct{})
	go func() {
		_ = nc.WriteControl(msg)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(timeout):
		_ = nc.Close()
		<-done
	}
}
