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
	defaultSessionMode   = "generic"
	dsuSessionMode       = "generic_dsu"
	dualsenseSessionMode = "dualsense"
)

// Session represents one active client connection bound to a Player Slot and Backend.
type Session struct {
	mgr             *Manager
	id              uint32
	slot            int
	clientKey       string
	nc              *transport.NoiseConn
	backend         backend.Backend
	motionSink      backend.MotionSink
	onProfileSelect func(selectID string)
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

	modeMu sync.RWMutex
	mode   string

	mu         sync.Mutex
	closing    bool
	superseded bool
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
		return s.backend.Name()
	}
	return m
}

// SetMode updates the session mode and notifies any SlotStateSink.
func (s *Session) SetMode(mode string) {
	s.modeMu.Lock()
	s.mode = mode
	s.modeMu.Unlock()
	s.setMotionSlotConnected(mode == dsuSessionMode)
}

// ApplyProfile switches mode/MotionSink state and emits SetMotionConfig + ProfileSync
// on the active control channel without dropping the session.
func (s *Session) ApplyProfile(mode string, motionEnabled bool, targetHz uint16, syncPayload json.RawMessage) error {
	activeBackend := s.backend.Name()
	effectiveMode := activeBackend
	if activeBackend == defaultSessionMode {
		if mode == dsuSessionMode && s.motionSink != nil {
			effectiveMode = dsuSessionMode
		} else {
			effectiveMode = defaultSessionMode
		}
	}
	s.SetMode(effectiveMode)

	enabled := motionEnabled && (effectiveMode == dsuSessionMode || effectiveMode == dualsenseSessionMode)
	if err := writeControlBounded(s.nc, transport.SetMotionConfig{
		Enabled:  enabled,
		TargetHz: targetHz,
	}, 2*time.Second); err != nil {
		return fmt.Errorf("write SetMotionConfig: %w", err)
	}
	if len(syncPayload) > 0 {
		if err := writeControlBounded(s.nc, transport.ProfileSync{Profile: syncPayload}, 2*time.Second); err != nil {
			return fmt.Errorf("write ProfileSync: %w", err)
		}
	}
	return nil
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

func (s *Session) finishSuperseded() {
	if s.demuxer != nil {
		s.demuxer.Unregister(s.id)
	}
	bestEffortWriteControl(s.nc, transport.StopAll{RumbleSeq: s.nextRumbleSeq()})
	close(s.stopCh)
	_ = s.nc.Close()
	s.wg.Wait()
	s.setMotionSlotConnected(false)
	_ = s.backend.ApplyInput(model.NeutralInputState(0))
	s.resetTouchpadNeutral()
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
	bestEffortWriteControl(s.nc, transport.StopAll{RumbleSeq: seq})
	bestEffortWriteControl(s.nc, transport.Disconnect{Code: "session_closed", Message: "session closed"})

	close(s.stopCh)
	_ = s.nc.Close()
	s.wg.Wait()

	s.setMotionSlotConnected(false)
	_ = s.backend.ApplyInput(model.NeutralInputState(0))
	s.resetTouchpadNeutral()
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
	wasUnbound := s.udpCipher.RemoteAddr() == nil
	hdr, pt, err := s.udpCipher.Open(pkt, from)
	if err != nil {
		return
	}
	s.touchLiveness()
	if wasUnbound {
		if boundAddr := s.udpCipher.RemoteAddr(); boundAddr != nil {
			s.flushCachedLightbar(boundAddr)
		}
	}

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

	case transport.MsgTouchpad:
		tp, err := transport.DecodeTouchpad(pt)
		if err != nil {
			return
		}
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

func (s *Session) resetTouchpadNeutral() {
	if sink, ok := s.backend.(backend.TouchpadSink); ok {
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
			if req, ok := msg.(transport.SetMode); ok && s.backend.Name() == defaultSessionMode {
				if req.Mode == defaultSessionMode || (req.Mode == dsuSessionMode && s.motionSink != nil) {
					s.SetMode(req.Mode)
				}
			}
			_ = s.nc.WriteControl(transport.ModeChanged{
				ActiveMode: s.Mode(),
				Switching:  false,
			})
		case transport.CtrlProfileSync:
			if req, ok := msg.(transport.ProfileSync); ok && s.onProfileSelect != nil {
				var sel struct {
					SelectID string `json:"select_id"`
				}
				if json.Unmarshal(req.Profile, &sel) == nil && sel.SelectID != "" {
					go s.onProfileSelect(sel.SelectID)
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
			_ = s.backend.ApplyInput(state)
			if s.motionSink != nil && s.Mode() == dsuSessionMode {
				_ = s.motionSink.ApplyInput(s.slot, state)
			}
		case m := <-s.motionCh:
			_ = s.backend.ApplyMotion(m)
			if s.motionSink != nil && s.Mode() == dsuSessionMode {
				_ = s.motionSink.ApplyMotion(s.slot, m)
			}
		case tp := <-s.touchpadCh:
			if sink, ok := s.backend.(backend.TouchpadSink); ok {
				_ = sink.ApplyTouchpad(tp)
			}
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
				_ = s.demuxer.SendTo(pkt, addr)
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

func (s *Session) flushCachedLightbar(addr net.Addr) {
	if s.demuxer == nil || addr == nil {
		return
	}
	s.lightbarMu.Lock()
	if !s.hasLightbar || !s.lightbarPending {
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
		_ = s.demuxer.SendTo(pkt, addr)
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

func writeControlBounded(nc *transport.NoiseConn, msg transport.ControlMessage, timeout time.Duration) error {
	errCh := make(chan error, 1)
	go func() {
		errCh <- nc.WriteControl(msg)
	}()
	select {
	case err := <-errCh:
		return err
	case <-time.After(timeout):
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
