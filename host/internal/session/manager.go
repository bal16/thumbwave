package session

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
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

// SlotStateSink is optionally implemented by a MotionSink to track active DSU slots.
type SlotStateSink interface {
	SetSlotConnected(slot int, connected bool)
}

// Config configures a session Manager.
type Config struct {
	// BackendFactory optionally overrides backend creation. It receives
	// the requested mode and takes precedence over Registry constructors.
	BackendFactory func(mode string) backend.Backend
	// Registry supplies mode metadata and, when BackendFactory is nil,
	// backend constructors. Nil defaults to backend.DefaultModeRegistry.
	Registry        *backend.Registry
	MaxSlots        int
	WatchdogTimeout time.Duration
	PingInterval    time.Duration
	Demuxer         *UDPDemuxer
	MotionSink      backend.MotionSink
	OnProfileSelect func(sess *Session, selectID string)
}

// Manager owns Player Slots, active client sessions, and session superseding.
type Manager struct {
	backendFactory  func(mode string) backend.Backend
	registry        *backend.Registry
	maxSlots        int
	watchdogTimeout time.Duration
	pingInterval    time.Duration
	demuxer         *UDPDemuxer
	motionSink      backend.MotionSink
	onProfileSelect func(sess *Session, selectID string)

	mu       sync.Mutex
	closed   bool
	slots    []*Session
	byClient map[string]*Session
	byID     map[uint32]*Session
}

// NewManager creates a Manager with validated configuration and defaults.
func NewManager(cfg Config) (*Manager, error) {
	if cfg.BackendFactory == nil && cfg.Registry == nil {
		return nil, fmt.Errorf("new session manager: %w", ErrNilBackendFactory)
	}
	registry := cfg.Registry
	if registry == nil {
		registry = backend.DefaultModeRegistry()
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
		registry:        registry,
		maxSlots:        maxSlots,
		watchdogTimeout: watchdogTimeout,
		pingInterval:    pingInterval,
		demuxer:         cfg.Demuxer,
		motionSink:      cfg.MotionSink,
		onProfileSelect: cfg.OnProfileSelect,
		slots:           make([]*Session, maxSlots),
		byClient:        make(map[string]*Session),
		byID:            make(map[uint32]*Session),
	}, nil
}

// Attach binds a paired NoiseConn for clientKey to a Player Slot, superseding
// any active session for the same clientKey without closing its Backend (resetting
// virtual input to neutral and sending best-effort StopAll to the old session).
func (m *Manager) Attach(nc *transport.NoiseConn, clientKey []byte, caps model.ClientCaps, mode string) (*Session, error) {
	if nc == nil || len(clientKey) == 0 {
		return nil, fmt.Errorf("attach session: %w", ErrInvalidAttach)
	}
	if mode == "" {
		mode = defaultSessionMode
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
		slot           = -1
		be             backend.Backend
		sessionID      uint32
		superseded     *Session
		fallbackReason string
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
			})
			return nil, fmt.Errorf("attach session: %w", ErrSlotUnavailable)
		}

		be, fallbackReason, err = m.createBackendWithFallback(slot, caps, mode)
		if err != nil {
			m.mu.Unlock()
			bestEffortWriteControl(nc, transport.ControlError{
				Code:    transport.ErrCodeBackendUnavailable,
				Name:    "backend_unavailable",
				Message: err.Error(),
			})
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
		caps:            caps,
		nc:              nc,
		backend:         be,
		registry:        m.registry,
		fbSwapCh:        make(chan fbSwapReq),
		motionSink:      m.motionSink,
		onProfileSelect: m.onProfileSelect,
		udpCipher:       udpCipher,
		demuxer:         m.demuxer,
		watchdogTimeout: m.watchdogTimeout,
		pingInterval:    m.pingInterval,
		startedAt:       time.Now(),
		inputCh:         make(chan model.InputState, 1),
		motionCh:        make(chan model.Motion, 1),
		touchpadCh:      make(chan model.TouchpadState, 1),
		stopCh:          make(chan struct{}),
		done:            make(chan struct{}),
	}
	if superseded != nil {
		superseded.lightbarMu.Lock()
		if superseded.hasLightbar {
			sess.hasLightbar = true
			sess.lightbarPending = true
			sess.lightbar = superseded.lightbar
			sess.playerLED = superseded.playerLED
		}
		superseded.lightbarMu.Unlock()
		sess.SetProfileID(superseded.ProfileID())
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
	var activeMode string
	if superseded != nil {
		var prevMode string
		be, prevMode = superseded.finishSuperseded()
		if be == nil {
			targetMode := prevMode
			if targetMode == "" {
				targetMode = mode
			}
			be, fallbackReason, err = m.createBackendWithFallback(slot, caps, targetMode)
			if err != nil {
				m.mu.Lock()
				if m.slots[slot] == sess {
					m.slots[slot] = nil
				}
				if m.byClient[keyStr] == sess {
					delete(m.byClient, keyStr)
				}
				if m.byID[sessionID] == sess {
					delete(m.byID, sessionID)
				}
				m.mu.Unlock()
				sess.mu.Lock()
				sess.closing = true
				close(sess.done)
				sess.mu.Unlock()
				bestEffortWriteControl(nc, transport.ControlError{
					Code:    transport.ErrCodeBackendUnavailable,
					Name:    "backend_unavailable",
					Message: err.Error(),
				})
				return nil, fmt.Errorf("attach session: recreate backend after supersede: %w", err)
			}
			activeMode = m.registry.ClampMode(targetMode, be.Name(), m.motionSink != nil)
		} else {
			activeMode = prevMode
		}
		sess.backendMu.Lock()
		sess.backend = be
		sess.backendMu.Unlock()
	}
	if activeMode == "" && be != nil {
		activeMode = m.registry.ClampMode(mode, be.Name(), m.motionSink != nil)
	}
	if fallbackReason != "" {
		sess.setFallbackReason(fallbackReason)
	} else if superseded != nil {
		sess.setFallbackReason(superseded.lastFallbackReason())
	}
	sess.SetMode(activeMode)

	// Register UDP handler and start goroutines under sess.mu, then unlock BEFORE
	// network I/O (WriteControl) so Manager.Close()/supersede can never deadlock on a stalled peer.
	if m.demuxer != nil {
		m.demuxer.Register(sessionID, sess.handleUDP)
	}
	sess.start()
	sess.mu.Unlock()

	err = nc.WriteControl(transport.SlotAssigned{
		SlotIndex:       uint8(slot),
		ActiveMode:      activeMode,
		SessionID:       sessionID,
		UDPMasterSecret: base64.RawURLEncoding.EncodeToString(secret[:]),
	})
	if err != nil {
		_ = sess.Close()
		return nil, fmt.Errorf("attach session: write slot_assigned: %w", err)
	}
	if fallbackReason != "" {
		if err := nc.WriteControl(transport.ModeChanged{
			ActiveMode:     activeMode,
			Switching:      false,
			FallbackReason: fallbackReason,
		}); err != nil {
			_ = sess.Close()
			return nil, fmt.Errorf("attach session: write fallback mode_changed: %w", err)
		}
	}
	return sess, nil
}

// newBackend creates a backend for mode through the BackendFactory
// override when set, falling back to Registry constructors.
func (m *Manager) newBackend(mode string) (backend.Backend, error) {
	if m.backendFactory != nil {
		be := m.backendFactory(mode)
		if be == nil {
			return nil, fmt.Errorf("create backend for mode %q: %w", mode, ErrNilBackendFactory)
		}
		return be, nil
	}
	return m.registry.NewBackend(mode)
}

func (m *Manager) createBackendWithFallback(slot int, caps model.ClientCaps, desiredMode string) (backend.Backend, string, error) {
	be, err := m.newBackend(desiredMode)
	if err == nil {
		if cerr := be.Create(slot, caps); cerr == nil {
			return be, "", nil
		} else {
			err = cerr
		}
	}

	spec, ok := m.registry.Spec(desiredMode)
	if !ok || spec.FallbackMode == "" {
		return nil, "", err
	}
	chain, chainErr := m.registry.FallbackChain(desiredMode)
	if chainErr != nil {
		return nil, "", fmt.Errorf("%s failed (%w); resolve fallback chain (%w)", desiredMode, err, chainErr)
	}
	var lastErr error
	fallbackMode := ""
	for _, fbSpec := range chain {
		fallbackMode = fbSpec.Name
		fbBe, ferr := m.newBackend(fbSpec.Name)
		if ferr == nil {
			if cerr := fbBe.Create(slot, caps); cerr == nil {
				return fbBe, err.Error(), nil
			} else {
				ferr = cerr
			}
		}
		lastErr = ferr
	}
	return nil, "", fmt.Errorf("%s failed (%w); %s fallback failed (%w)", desiredMode, err, fallbackMode, lastErr)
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

// Sessions returns a snapshot of active sessions in slot order.
func (m *Manager) Sessions() []*Session {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*Session, 0, len(m.slots))
	for _, s := range m.slots {
		if s != nil {
			out = append(out, s)
		}
	}
	return out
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

// BroadcastProfile applies mode, motion config, and ProfileSync to all active sessions.
func (m *Manager) BroadcastProfile(mode string, motionEnabled bool, targetHz uint16, syncPayload json.RawMessage) {
	m.mu.Lock()
	active := make([]*Session, 0, len(m.slots))
	for _, s := range m.slots {
		if s != nil {
			active = append(active, s)
		}
	}
	m.mu.Unlock()

	for _, s := range active {
		_ = s.ApplyProfile(mode, motionEnabled, targetHz, syncPayload)
	}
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
