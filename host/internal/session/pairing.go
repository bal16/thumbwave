package session

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bal16/thumbwave/host/internal/transport"
)

const (
	DefaultTokenTTL            = 120 * time.Second
	DefaultMaxAttemptsPerIP    = 5
	DefaultMaxAttemptsPerToken = 3
	DefaultIPWindow            = time.Minute
	pairingTokenBytes          = 16 // 128-bit CSPRNG
)

var (
	ErrTokenInvalid       = errors.New("pairing token invalid or expired")
	ErrRateLimited        = errors.New("pairing rate limit exceeded")
	ErrUnsupportedVersion = errors.New("unsupported protocol version")
)

type PairConfig struct {
	TokenTTL            time.Duration
	MaxAttemptsPerIP    int
	MaxAttemptsPerToken int
	IPWindow            time.Duration
	Now                 func() time.Time
}

type pendingToken struct {
	value          string
	expiresAt      time.Time
	failedAttempts int
}

// PairManager issues single-use expiring pairing tokens, rate-limits PairRequest,
// and coordinates Trusted Client persistence and active-session revocation.
type PairManager struct {
	store               *DeviceStore
	tokenTTL            time.Duration
	maxAttemptsPerIP    int
	maxAttemptsPerToken int
	ipWindow            time.Duration
	now                 func() time.Time

	mu         sync.Mutex
	tokens     []*pendingToken
	ipFailures map[string][]time.Time
}

func NewPairManager(store *DeviceStore, cfg PairConfig) *PairManager {
	if cfg.TokenTTL <= 0 {
		cfg.TokenTTL = DefaultTokenTTL
	}
	if cfg.MaxAttemptsPerIP <= 0 {
		cfg.MaxAttemptsPerIP = DefaultMaxAttemptsPerIP
	}
	if cfg.MaxAttemptsPerToken <= 0 {
		cfg.MaxAttemptsPerToken = DefaultMaxAttemptsPerToken
	}
	if cfg.IPWindow <= 0 {
		cfg.IPWindow = DefaultIPWindow
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &PairManager{
		store:               store,
		tokenTTL:            cfg.TokenTTL,
		maxAttemptsPerIP:    cfg.MaxAttemptsPerIP,
		maxAttemptsPerToken: cfg.MaxAttemptsPerToken,
		ipWindow:            cfg.IPWindow,
		now:                 cfg.Now,
		ipFailures:          make(map[string][]time.Time),
	}
}

// IssueToken creates a fresh >=128-bit CSPRNG single-use base64url pairing token.
func (pm *PairManager) IssueToken() (string, time.Time, error) {
	var raw [pairingTokenBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, fmt.Errorf("generate pairing token: %w", err)
	}
	tok := base64.RawURLEncoding.EncodeToString(raw[:])
	now := pm.now()
	exp := now.Add(pm.tokenTTL)

	pm.mu.Lock()
	pm.pruneLocked(now)
	pm.tokens = append(pm.tokens, &pendingToken{value: tok, expiresAt: exp})
	pm.mu.Unlock()

	return tok, exp, nil
}

// FormatPairingURI builds a thumbwave://pair URI per docs/PROTOCOL.md Section 2.1.
func FormatPairingURI(hosts []string, hostPubKey []byte, token, hostName string) string {
	q := url.Values{}
	q.Set("v", fmt.Sprintf("%d", transport.ProtocolVersion))
	q.Set("host", strings.Join(hosts, ","))
	q.Set("pk", base64.RawURLEncoding.EncodeToString(hostPubKey))
	q.Set("tok", token)
	if hostName != "" {
		q.Set("name", hostName)
	}
	return "thumbwave://pair?" + q.Encode()
}

// HandleUnpaired processes a single PairRequest on an unpaired NoiseConn.
// Any invalid version, invalid/expired/reused token, or rate-limit hit replies with
// ControlError and immediately closes nc.
func (pm *PairManager) HandleUnpaired(nc *transport.NoiseConn, remoteIP string) (TrustedDevice, error) {
	_, msg, err := nc.ReadControl()
	if err != nil {
		return TrustedDevice{}, fmt.Errorf("read pair request: %w", err)
	}
	req, ok := msg.(transport.PairRequest)
	if !ok {
		_ = nc.Close()
		return TrustedDevice{}, fmt.Errorf("handle unpaired: %w", transport.ErrUnexpectedUnpairedMsg)
	}
	return pm.HandlePairRequest(nc, req, remoteIP)
}

// HandlePairRequest validates an already-read PairRequest (version + single-use token),
// persists/refreshes the client key in DeviceStore, and replies with PairResult{OK: true}.
// Supports both first-time pairing and re-pairing when a client forgot the host locally.
func (pm *PairManager) HandlePairRequest(nc *transport.NoiseConn, req transport.PairRequest, remoteIP string) (TrustedDevice, error) {
	if req.ProtocolVersion != transport.ProtocolVersion {
		bestEffortWriteControl(nc, transport.ControlError{
			Code:    transport.ErrCodeUnsupportedVersion,
			Name:    "unsupported_version",
			Message: "incompatible protocol version",
		}, stopAllWriteTimeout)
		_ = nc.Close()
		return TrustedDevice{}, fmt.Errorf("handle unpaired: %w: %d", ErrUnsupportedVersion, req.ProtocolVersion)
	}

	if err := pm.consumeToken(req.Token, normalizeRemoteIP(remoteIP)); err != nil {
		bestEffortWriteControl(nc, transport.ControlError{
			Code:    transport.ErrCodeTokenInvalid,
			Name:    "token_invalid",
			Message: "pairing token invalid or expired",
		}, stopAllWriteTimeout)
		_ = nc.Close()
		return TrustedDevice{}, err
	}

	dev, err := pm.store.Add(nc.PeerStatic(), "")
	if err != nil {
		bestEffortWriteControl(nc, transport.ControlError{
			Code:    transport.ErrCodeInternal,
			Name:    "internal",
			Message: "failed to persist trusted client",
		}, stopAllWriteTimeout)
		_ = nc.Close()
		return TrustedDevice{}, fmt.Errorf("persist paired client: %w", err)
	}

	nc.SetPaired(true)
	if err := nc.WriteControl(transport.PairResult{OK: true}); err != nil {
		_ = nc.Close()
		return TrustedDevice{}, fmt.Errorf("write pair result: %w", err)
	}
	return dev, nil
}

// RevokeAndDisconnect removes a Trusted Client from the store and immediately
// terminates any active session belonging to it (emitting StopAll).
func (pm *PairManager) RevokeAndDisconnect(idOrKey string, mgr *Manager) (bool, error) {
	pubKey, ok, err := pm.store.Revoke(idOrKey)
	if err != nil || !ok {
		return ok, err
	}
	if mgr != nil {
		mgr.DisconnectClient(pubKey)
	}
	return true, nil
}

func normalizeRemoteIP(remote string) string {
	if host, _, err := net.SplitHostPort(remote); err == nil {
		return host
	}
	return remote
}

func (pm *PairManager) consumeToken(candidate, remoteIP string) error {
	now := pm.now()

	pm.mu.Lock()
	defer pm.mu.Unlock()

	pm.pruneLocked(now)

	if remoteIP != "" && len(pm.ipFailures[remoteIP]) >= pm.maxAttemptsPerIP {
		return fmt.Errorf("pair attempt from %s: %w", remoteIP, ErrRateLimited)
	}

	candBytes := []byte(candidate)
	matchIdx := -1
	for i, pt := range pm.tokens {
		if subtle.ConstantTimeCompare([]byte(pt.value), candBytes) == 1 {
			matchIdx = i
		}
	}
	if matchIdx >= 0 {
		pm.tokens = append(pm.tokens[:matchIdx], pm.tokens[matchIdx+1:]...)
		return nil
	}

	if remoteIP != "" {
		pm.ipFailures[remoteIP] = append(pm.ipFailures[remoteIP], now)
	}
	// Increment failed attempt counter on active tokens and invalidate any that hit the limit.
	kept := pm.tokens[:0]
	for _, pt := range pm.tokens {
		pt.failedAttempts++
		if pt.failedAttempts < pm.maxAttemptsPerToken {
			kept = append(kept, pt)
		}
	}
	pm.tokens = kept

	return fmt.Errorf("validate pairing token: %w", ErrTokenInvalid)
}

func (pm *PairManager) pruneLocked(now time.Time) {
	kept := pm.tokens[:0]
	for _, pt := range pm.tokens {
		if now.Before(pt.expiresAt) {
			kept = append(kept, pt)
		}
	}
	pm.tokens = kept

	cutoff := now.Add(-pm.ipWindow)
	for ip, times := range pm.ipFailures {
		valid := times[:0]
		for _, ts := range times {
			if ts.After(cutoff) {
				valid = append(valid, ts)
			}
		}
		if len(valid) == 0 {
			delete(pm.ipFailures, ip)
		} else {
			pm.ipFailures[ip] = valid
		}
	}
}
