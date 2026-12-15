package session

import (
	"encoding/json"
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
	defaultSessionMode  = backend.ModeGeneric
	controlWriteTimeout = 2 * time.Second
)

// defaultModeRegistry serves sessions constructed without a Manager.
var defaultModeRegistry = backend.DefaultModeRegistry()

// Session represents one active client connection bound to a Player Slot and Backend.
type Session struct {
	mgr             *Manager
	id              uint32
	slot            int
	clientKey       string
	caps            model.ClientCaps
	nc              *transport.NoiseConn
	backendMu       sync.RWMutex
	backend         backend.Backend
	fbClosed        bool
	fbDrainedCh     chan struct{}
	fbSwapCh        chan fbSwapReq
	switchMu        sync.Mutex
	registry        *backend.Registry
	motionSink      backend.MotionSink
	onProfileSelect func(sess *Session, selectID string)
	udpCipher       *transport.UDPCipher
	demuxer         *UDPDemuxer
	watchdogTimeout time.Duration
	pingInterval    time.Duration
	startedAt       time.Time

	inputCh    chan model.InputState
	motionCh   chan model.Motion
	touchpadCh chan model.TouchpadState
	stopCh     chan struct{}
	done       chan struct{}
	wg         sync.WaitGroup

	lastSeenNs atomic.Int64 // monotonic nanoseconds elapsed since startedAt
	rumbleSeq  atomic.Uint32
	pingToken  atomic.Uint32

	rxPackets      atomic.Uint64
	txPackets      atomic.Uint64
	rxDropped      atomic.Uint64
	fallbackReason atomic.Pointer[string] // last creation-failure fallback root cause

	inputMu      sync.Mutex
	hasInput     bool
	lastSeq      uint16
	hasMotion    bool
	lastMotion   uint64
	hasTouchpad  bool
	lastTouchpad uint64

	lightbarMu      sync.Mutex
	hasLightbar     bool
	lightbarPending bool
	lightbar        [3]uint8
	playerLED       uint8

	modeMu    sync.RWMutex
	mode      string
	profileID string

	mu         sync.Mutex
	closing    bool
	superseded bool
}

type fbSwapReq struct {
	ch  <-chan model.Feedback
	ack chan struct{}
}

func (s *Session) currentBackend() backend.Backend {
	s.backendMu.RLock()
	be := s.backend
	s.backendMu.RUnlock()
	return be
}

func (s *Session) modeRegistry() *backend.Registry {
	if s.registry != nil {
		return s.registry
	}
	if s.mgr != nil && s.mgr.registry != nil {
		return s.mgr.registry
	}
	return defaultModeRegistry
}

func (s *Session) usesDSU() bool {
	spec, ok := s.modeRegistry().Spec(s.Mode())
	return ok && spec.UsesDSU
}

func (s *Session) currentBackendName() string {
	be := s.currentBackend()
	if be == nil {
		return ""
	}
	return be.Name()
}

func (s *Session) isClosing() bool {
	s.mu.Lock()
	c := s.closing
	s.mu.Unlock()
	return c
}

func (s *Session) ID() uint32            { return s.id }
func (s *Session) Slot() int             { return s.slot }
func (s *Session) ActiveMode() string    { return s.Mode() }
func (s *Session) RemoteAddr() net.Addr  { return s.udpCipher.RemoteAddr() }
func (s *Session) Done() <-chan struct{} { return s.done }

// Mode returns the current session mode (e.g. "generic" or "generic_dsu").
func (s *Session) Mode() string {
	s.modeMu.RLock()
	m := s.mode
	s.modeMu.RUnlock()
	if m == "" {
		return s.currentBackendName()
	}
	return m
}

// SetMode updates the session mode and notifies any SlotStateSink.
func (s *Session) SetMode(mode string) {
	s.modeMu.Lock()
	s.mode = mode
	s.modeMu.Unlock()
	spec, ok := s.modeRegistry().Spec(mode)
	s.setMotionSlotConnected(ok && spec.UsesDSU)
}

// ProfileID returns this slot's selected profile ID, preserved across
// superseding reconnects on the same Player Slot.
func (s *Session) ProfileID() string {
	s.modeMu.RLock()
	defer s.modeMu.RUnlock()
	return s.profileID
}

// SetProfileID updates this slot's selected profile ID.
func (s *Session) SetProfileID(id string) {
	s.modeMu.Lock()
	s.profileID = id
	s.modeMu.Unlock()
}

// SessionTelemetry is a point-in-time snapshot of per-session counters
// for host status reporting (rx = valid decrypted UDP packets received,
// tx = UDP packets sent, dropped = decrypt/anti-replay/decode failures).
type SessionTelemetry struct {
	Slot           int    `json:"slot"`
	Mode           string `json:"mode"`
	ProfileID      string `json:"profile_id"`
	RxPackets      uint64 `json:"rx_packets"`
	TxPackets      uint64 `json:"tx_packets"`
	RxDropped      uint64 `json:"rx_dropped"`
	FallbackReason string `json:"fallback_reason"`
	UptimeSec      int64  `json:"uptime_sec"`
}

// Telemetry returns the session's current telemetry snapshot.
func (s *Session) Telemetry() SessionTelemetry {
	return SessionTelemetry{
		Slot:           s.slot,
		Mode:           s.Mode(),
		ProfileID:      s.ProfileID(),
		RxPackets:      s.rxPackets.Load(),
		TxPackets:      s.txPackets.Load(),
		RxDropped:      s.rxDropped.Load(),
		FallbackReason: s.lastFallbackReason(),
		UptimeSec:      int64(time.Since(s.startedAt).Seconds()),
	}
}

func (s *Session) setFallbackReason(reason string) {
	if reason != "" {
		s.fallbackReason.Store(&reason)
	}
}

func (s *Session) lastFallbackReason() string {
	if p := s.fallbackReason.Load(); p != nil {
		return *p
	}
	return ""
}

func (s *Session) sendUdpData(pkt []byte, addr net.Addr) {
	if s.demuxer == nil || addr == nil {
		return
	}
	if err := s.demuxer.SendTo(pkt, addr); err == nil {
		s.txPackets.Add(1)
	}
}

// SyncProfile clamps the profile's mode to the currently active backend without swapping
// virtual devices, updates DSU slot state, and sends SetMotionConfig + ProfileSync.
func (s *Session) SyncProfile(mode string, motionEnabled bool, targetHz uint16, syncPayload json.RawMessage) error {
	effectiveMode := s.modeRegistry().ClampMode(mode, s.currentBackendName(), s.motionSink != nil)
	prevMode := s.Mode()
	s.SetMode(effectiveMode)
	if prevMode != effectiveMode {
		if err := writeControlBounded(s.nc, transport.ModeChanged{
			ActiveMode: effectiveMode,
			Switching:  false,
		}); err != nil {
			return fmt.Errorf("write ModeChanged: %w", err)
		}
	}
	return s.writeMotionAndProfileSync(effectiveMode, motionEnabled, targetHz, syncPayload)
}

func (s *Session) writeMotionAndProfileSync(effectiveMode string, motionEnabled bool, targetHz uint16, syncPayload json.RawMessage) error {
	spec, ok := s.modeRegistry().Spec(effectiveMode)
	enabled := ok && motionEnabled && spec.MotionEnabled
	if err := writeControlBounded(s.nc, transport.SetMotionConfig{
		Enabled:  enabled,
		TargetHz: targetHz,
	}); err != nil {
		return fmt.Errorf("write SetMotionConfig: %w", err)
	}
	if len(syncPayload) > 0 {
		if err := writeControlBounded(s.nc, transport.ProfileSync{Profile: syncPayload}); err != nil {
			return fmt.Errorf("write ProfileSync: %w", err)
		}
	}
	return nil
}

// SwitchMode switches the session to targetMode (recreating the virtual backend when
// crossing between generic and dualsense, or toggling DSU in-place), with automatic
// DualSense -> Generic fallback and root-cause reporting.
func (s *Session) SwitchMode(targetMode string) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.switchModeLocked(targetMode)
}

// switchModeLocked requires s.switchMu to be held.
func (s *Session) switchModeLocked(targetMode string) error {
	if targetMode == "" {
		targetMode = defaultSessionMode
	}

	if s.isClosing() {
		return nil
	}

	curBackend := s.currentBackendName()
	targetSpec, known := s.modeRegistry().Spec(targetMode)
	if !known {
		if err := writeControlBounded(s.nc, transport.ModeChanged{
			ActiveMode: s.Mode(),
			Switching:  false,
		}); err != nil {
			return fmt.Errorf("write ModeChanged: %w", err)
		}
		return nil
	}
	if targetSpec.UsesDSU && s.motionSink == nil && curBackend == targetSpec.BackendName {
		if err := writeControlBounded(s.nc, transport.ModeChanged{
			ActiveMode: s.Mode(),
			Switching:  false,
		}); err != nil {
			return fmt.Errorf("write ModeChanged: %w", err)
		}
		return nil
	}

	wantBackend := targetSpec.BackendName
	if wantBackend == curBackend {
		effective := s.modeRegistry().ClampMode(targetMode, curBackend, s.motionSink != nil)
		s.SetMode(effective)
		if err := writeControlBounded(s.nc, transport.ModeChanged{
			ActiveMode: effective,
			Switching:  false,
		}); err != nil {
			return fmt.Errorf("write ModeChanged: %w", err)
		}
		return nil
	}

	// Cross-backend switch (docs/ARCHITECTURE.md Section 6).
	s.sendStopAllBestEffort()
	s.setMotionSlotConnected(false)

	s.backendMu.Lock()
	oldBe := s.backend
	drained := make(chan struct{})
	if oldBe == nil || s.fbClosed {
		close(drained)
	} else {
		s.fbDrainedCh = drained
	}
	s.backend = nil
	s.backendMu.Unlock()

	s.resetBackendNeutral(oldBe)
	if err := writeControlBounded(s.nc, transport.ModeChanged{
		ActiveMode: s.Mode(),
		Switching:  true,
	}); err != nil {
		if oldBe != nil {
			_ = oldBe.Close()
		}
		return fmt.Errorf("write ModeChanged(switching=true): %w", err)
	}

	if oldBe != nil {
		_ = oldBe.Close()
		select {
		case <-drained:
		case <-s.stopCh:
			return nil
		}
	}

	newBe, fallbackReason, err := s.mgr.createBackendWithFallback(s.slot, s.caps, targetMode)
	if err != nil {
		bestEffortWriteControl(s.nc, transport.ControlError{
			Code:    transport.ErrCodeBackendUnavailable,
			Name:    "backend_unavailable",
			Message: err.Error(),
		})
		go func() { _ = s.Close() }()
		return fmt.Errorf("switch backend: %w", err)
	}

	s.backendMu.Lock()
	s.backend = newBe
	s.backendMu.Unlock()
	if fallbackReason != "" {
		s.setFallbackReason(fallbackReason)
	}

	ack := make(chan struct{})
	select {
	case s.fbSwapCh <- fbSwapReq{ch: newBe.Feedback(), ack: ack}:
		select {
		case <-ack:
		case <-s.stopCh:
			return nil
		}
	case <-s.stopCh:
		return nil
	}

	effective := s.modeRegistry().ClampMode(targetMode, newBe.Name(), s.motionSink != nil)
	s.SetMode(effective)
	if err := writeControlBounded(s.nc, transport.ModeChanged{
		ActiveMode:     effective,
		Switching:      false,
		FallbackReason: fallbackReason,
	}); err != nil {
		return fmt.Errorf("write ModeChanged(switching=false): %w", err)
	}
	if spec, ok := s.modeRegistry().Spec(effective); ok && spec.HasLightbar {
		if addr := s.udpCipher.RemoteAddr(); addr != nil {
			s.flushCachedLightbar(addr, true)
		}
	}
	return nil
}

func (s *Session) sendStopAllBestEffort() {
	seq := s.nextRumbleSeq()
	if addr := s.udpCipher.RemoteAddr(); addr != nil && s.demuxer != nil {
		if rbuf, err := transport.EncodeRumble(transport.RumblePacket{
			RumbleSeq: seq,
			Op:        transport.RumbleOpStopAll,
		}); err == nil {
			if pkt, err := s.udpCipher.Seal(transport.MsgRumble, rbuf[:]); err == nil {
				s.sendUdpData(pkt, addr)
			}
		}
	}
	bestEffortWriteControl(s.nc, transport.StopAll{RumbleSeq: seq})
}

// ApplyProfile switches mode/backend if needed and emits SetMotionConfig + ProfileSync
// on the active control channel without dropping the session. Serialized with
// SwitchMode and SelectProfile via switchMu.
func (s *Session) ApplyProfile(mode string, motionEnabled bool, targetHz uint16, syncPayload json.RawMessage) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.applyProfileLocked(s.ProfileID(), mode, motionEnabled, targetHz, syncPayload)
}

// SelectProfile atomically records profileID and applies that profile,
// so profileID, backend mode, and the ProfileSync payload can never
// disagree under concurrent selects on the same session.
func (s *Session) SelectProfile(profileID, mode string, motionEnabled bool, targetHz uint16, syncPayload json.RawMessage) error {
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	return s.applyProfileLocked(profileID, mode, motionEnabled, targetHz, syncPayload)
}

// applyProfileLocked requires s.switchMu to be held.
func (s *Session) applyProfileLocked(profileID, mode string, motionEnabled bool, targetHz uint16, syncPayload json.RawMessage) error {
	if profileID != "" {
		s.SetProfileID(profileID)
	}
	if mode != s.Mode() {
		if err := s.switchModeLocked(mode); err != nil {
			return err
		}
	}
	return s.writeMotionAndProfileSync(s.Mode(), motionEnabled, targetHz, syncPayload)
}

func (s *Session) setMotionSlotConnected(connected bool) {
	if s.motionSink == nil {
		return
	}
	if sink, ok := s.motionSink.(SlotStateSink); ok {
		sink.SetSlotConnected(s.slot, connected)
	}
}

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

func (s *Session) finishSuperseded() (backend.Backend, string) {
	if s.demuxer != nil {
		s.demuxer.Unregister(s.id)
	}
	bestEffortWriteControl(s.nc, transport.StopAll{RumbleSeq: s.nextRumbleSeq()})
	close(s.stopCh)
	_ = s.nc.Close()
	s.wg.Wait()
	s.switchMu.Lock()
	defer s.switchMu.Unlock()
	s.setMotionSlotConnected(false)
	s.resetBackendNeutral(s.currentBackend())
	be := s.currentBackend()
	mode := s.Mode()
	close(s.done)
	return be, mode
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

	s.sendStopAllBestEffort()
	bestEffortWriteControl(s.nc, transport.Disconnect{Code: "session_closed", Message: "session closed"})

	close(s.stopCh)
	_ = s.nc.Close()
	s.wg.Wait()

	s.setMotionSlotConnected(false)
	s.switchMu.Lock()
	be := s.currentBackend()
	s.resetBackendNeutral(be)
	if be != nil {
		_ = be.Close()
	}
	s.switchMu.Unlock()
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
	wasUnbound := s.udpCipher.RemoteAddr() == nil
	hdr, pt, err := s.udpCipher.Open(pkt, from)
	if err != nil {
		s.rxDropped.Add(1)
		return
	}
	s.touchLiveness()
	if wasUnbound {
		if boundAddr := s.udpCipher.RemoteAddr(); boundAddr != nil {
			s.flushCachedLightbar(boundAddr, false)
		}
	}

	switch hdr.Type {
	case transport.MsgPing:
		ping, err := transport.DecodePing(pt)
		if err != nil {
			s.rxDropped.Add(1)
			return
		}
		s.rxPackets.Add(1)
		pong := transport.EncodePong(transport.PongPacket{
			Token:           ping.Token,
			TimestampUs:     ping.TimestampUs,
			PeerTimestampUs: s.monotonicMicros(),
		})
		if addr := s.udpCipher.RemoteAddr(); addr != nil && s.demuxer != nil {
			if out, err := s.udpCipher.Seal(transport.MsgPong, pong[:]); err == nil {
				s.sendUdpData(out, addr)
			}
		}

	case transport.MsgPong:
		if _, err := transport.DecodePong(pt); err != nil {
			s.rxDropped.Add(1)
		} else {
			s.rxPackets.Add(1)
		}

	case transport.MsgInputState:
		in, err := transport.DecodeInputState(pt)
		if err != nil {
			s.rxDropped.Add(1)
			return
		}
		s.rxPackets.Add(1)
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
			s.rxDropped.Add(1)
			return
		}
		s.rxPackets.Add(1)
		s.enqueueMotion(hdr.Counter, model.Motion{
			TimestampUs: mp.TimestampUs,
			Accel:       mp.Accel,
			Gyro:        mp.Gyro,
			Rotation:    mp.Rotation,
		})

	case transport.MsgTouchpad:
		tp, err := transport.DecodeTouchpad(pt)
		if err != nil {
			s.rxDropped.Add(1)
			return
		}
		s.rxPackets.Add(1)
		var state model.TouchpadState
		for i := range 2 {
			state.Contacts[i] = model.TouchpadContact{
				Active:     tp.Contacts[i].Active,
				TrackingID: tp.Contacts[i].TrackingID,
				X:          tp.Contacts[i].X,
				Y:          tp.Contacts[i].Y,
			}
		}
		s.enqueueTouchpad(hdr.Counter, state)

	default:
		// Decrypted and authenticated, unknown type: valid wire packet.
		s.rxPackets.Add(1)
	}
}

func (s *Session) enqueueTouchpad(counter uint64, tp model.TouchpadState) {
	s.inputMu.Lock()
	if s.hasTouchpad && counter <= s.lastTouchpad {
		s.inputMu.Unlock()
		return
	}
	s.hasTouchpad = true
	s.lastTouchpad = counter
	s.inputMu.Unlock()

	select {
	case s.touchpadCh <- tp:
	default:
		select {
		case <-s.touchpadCh:
		default:
		}
		select {
		case s.touchpadCh <- tp:
		default:
		}
	}
}

func (s *Session) resetBackendNeutral(be backend.Backend) {
	if be == nil {
		return
	}
	_ = be.ApplyInput(model.NeutralInputState(0))
	if sink, ok := be.(backend.TouchpadSink); ok {
		_ = sink.ApplyTouchpad(model.NeutralTouchpadState())
	}
}

func (s *Session) resetTouchpadNeutral() {
	if sink, ok := s.currentBackend().(backend.TouchpadSink); ok {
		_ = sink.ApplyTouchpad(model.NeutralTouchpadState())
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
		msgType, msg, err := s.nc.ReadControl()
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
			if req, ok := msg.(transport.SetMode); ok {
				go func() { _ = s.SwitchMode(req.Mode) }()
			}
		case transport.CtrlProfileSync:
			if req, ok := msg.(transport.ProfileSync); ok && s.onProfileSelect != nil {
				var sel struct {
					SelectID string `json:"select_id"`
				}
				if json.Unmarshal(req.Profile, &sel) == nil && sel.SelectID != "" {
					go s.onProfileSelect(s, sel.SelectID)
				}
			}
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
			if be := s.currentBackend(); be != nil {
				_ = be.ApplyInput(state)
			}
			if s.motionSink != nil && s.usesDSU() {
				_ = s.motionSink.ApplyInput(s.slot, state)
			}
		case m := <-s.motionCh:
			if be := s.currentBackend(); be != nil {
				_ = be.ApplyMotion(m)
			}
			if s.motionSink != nil && s.usesDSU() {
				_ = s.motionSink.ApplyMotion(s.slot, m)
			}
		case tp := <-s.touchpadCh:
			if sink, ok := s.currentBackend().(backend.TouchpadSink); ok {
				_ = sink.ApplyTouchpad(tp)
			}
		}
	}
}

func (s *Session) feedbackWriter() {
	defer s.wg.Done()
	var fbCh <-chan model.Feedback
	if be := s.currentBackend(); be != nil {
		fbCh = be.Feedback()
	}
	for {
		select {
		case <-s.stopCh:
			return
		case req := <-s.fbSwapCh:
			fbCh = req.ch
			s.backendMu.Lock()
			s.fbClosed = req.ch == nil
			s.backendMu.Unlock()
			close(req.ack)
		case fb, ok := <-fbCh:
			if !ok {
				fbCh = nil
				s.notifyFeedbackDrained()
				continue
			}
			s.sendFeedback(fb)
		}
	}
}

func (s *Session) notifyFeedbackDrained() {
	s.backendMu.Lock()
	s.fbClosed = true
	ch := s.fbDrainedCh
	s.fbDrainedCh = nil
	s.backendMu.Unlock()
	if ch != nil {
		close(ch)
	}
}

func (s *Session) sendFeedback(fb model.Feedback) {
	addr := s.udpCipher.RemoteAddr()

	if fb.Rumble != nil && addr != nil && s.demuxer != nil {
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
				s.sendUdpData(pkt, addr)
			}
		}
	}

	if fb.Lightbar != nil || fb.PlayerLED != nil {
		s.lightbarMu.Lock()
		s.hasLightbar = true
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
		// Re-read RemoteAddr under lightbarMu so a concurrent first-bind flush
		// cannot miss a newly cached lightbar update.
		addr = s.udpCipher.RemoteAddr()
		if addr == nil || s.demuxer == nil {
			s.lightbarPending = true
			s.lightbarMu.Unlock()
			return
		}
		s.lightbarPending = false
		s.lightbarMu.Unlock()

		s.sendEncodedLightbar(addr, lb)
	}
}

func (s *Session) flushCachedLightbar(addr net.Addr, force bool) {
	if s.demuxer == nil || addr == nil {
		return
	}
	s.lightbarMu.Lock()
	if !s.hasLightbar || (!force && !s.lightbarPending) {
		s.lightbarMu.Unlock()
		return
	}
	s.lightbarPending = false
	lb := transport.EncodeLightbar(transport.LightbarPacket{
		R:         s.lightbar[0],
		G:         s.lightbar[1],
		B:         s.lightbar[2],
		PlayerLED: s.playerLED,
	})
	s.lightbarMu.Unlock()

	s.sendEncodedLightbar(addr, lb)
}

func (s *Session) sendEncodedLightbar(addr net.Addr, lb [4]byte) {
	if pkt, err := s.udpCipher.Seal(transport.MsgLightbar, lb[:]); err == nil {
		s.sendUdpData(pkt, addr)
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
				s.resetTouchpadNeutral()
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
						s.sendUdpData(pkt, addr)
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

func writeControlBounded(nc *transport.NoiseConn, msg transport.ControlMessage) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- nc.WriteControl(msg)
	}()
	select {
	case err := <-errCh:
		return err
	case <-time.After(controlWriteTimeout):
		_ = nc.Close()
		<-errCh
		return errors.New("control write timeout")
	}
}

func bestEffortWriteControl(nc *transport.NoiseConn, msg transport.ControlMessage) {
	done := make(chan struct{})
	go func() {
		_ = nc.WriteControl(msg)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(stopAllWriteTimeout):
		_ = nc.Close()
		<-done
	}
}
