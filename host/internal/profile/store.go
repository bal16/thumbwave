package profile

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/bal16/thumbwave/host/internal/backend"
)

const (
	ModeGeneric    = backend.ModeGeneric
	ModeGenericDSU = backend.ModeGenericDSU
	ModeDualSense  = backend.ModeDualSense

	ActivationAlwaysOn = "always_on"
	ActivationHoldLT   = "hold_lt"
	ActivationOff      = "off"

	DefaultProfileID   = "default-generic"
	DualSenseProfileID = "dualsense"
	DefaultMotionHz    = 100
	MaxMotionHz        = 200
	DefaultSensitivity = 1.0
	DefaultDeadzone    = 0.02
)

// modeRegistry validates profile modes from pure metadata; it needs
// no backend constructors, so OpenStore works standalone.
var modeRegistry = backend.DefaultModeRegistry()

var (
	ErrNotFound         = errors.New("profile not found")
	ErrDuplicateID      = errors.New("profile id already exists")
	ErrBuiltInImmutable = errors.New("built-in preset cannot be modified or deleted")
	ErrInvalidProfile   = errors.New("invalid profile")
)

type MotionProfile struct {
	Enabled     bool    `json:"enabled"`
	TargetHz    uint16  `json:"target_hz"`
	Activation  string  `json:"activation"`
	Sensitivity float32 `json:"sensitivity"`
	Deadzone    float32 `json:"deadzone"`
}

type Profile struct {
	ID      string        `json:"id"`
	Name    string        `json:"name"`
	Mode    string        `json:"mode"`
	Motion  MotionProfile `json:"motion"`
	BuiltIn bool          `json:"built_in,omitempty"`
}

type ProfileSummary struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	BuiltIn bool   `json:"built_in,omitempty"`
}

type SyncPayload struct {
	Active   Profile          `json:"active"`
	Profiles []ProfileSummary `json:"profiles"`
}

type SelectRequest struct {
	SelectID string `json:"select_id"`
}

type persistedState struct {
	ActiveID       string    `json:"active_id"`
	CustomProfiles []Profile `json:"custom_profiles"`
}

// DefaultPath returns $XDG_CONFIG_HOME/thumbwave/profiles.json (falling back to
// ~/.config/thumbwave/profiles.json, or /tmp/thumbwave-$UID/profiles.json).
func DefaultPath() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "thumbwave", "profiles.json")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return filepath.Join(home, ".config", "thumbwave", "profiles.json")
	}
	return filepath.Join(fmt.Sprintf("/tmp/thumbwave-%d", os.Getuid()), "profiles.json")
}

func builtInPresets() []Profile {
	return []Profile{
		{
			ID:      DefaultProfileID,
			Name:    "Default Generic",
			Mode:    ModeGeneric,
			BuiltIn: true,
			Motion: MotionProfile{
				Enabled:     false,
				TargetHz:    DefaultMotionHz,
				Activation:  ActivationOff,
				Sensitivity: DefaultSensitivity,
				Deadzone:    DefaultDeadzone,
			},
		},
		{
			ID:      "eden-motion",
			Name:    "Eden Motion",
			Mode:    ModeGenericDSU,
			BuiltIn: true,
			Motion: MotionProfile{
				Enabled:     true,
				TargetHz:    DefaultMotionHz,
				Activation:  ActivationAlwaysOn,
				Sensitivity: DefaultSensitivity,
				Deadzone:    DefaultDeadzone,
			},
		},
		{
			ID:      "cemu-motion",
			Name:    "Cemu Motion",
			Mode:    ModeGenericDSU,
			BuiltIn: true,
			Motion: MotionProfile{
				Enabled:     true,
				TargetHz:    DefaultMotionHz,
				Activation:  ActivationAlwaysOn,
				Sensitivity: DefaultSensitivity,
				Deadzone:    DefaultDeadzone,
			},
		},
		{
			ID:      "dolphin-motion",
			Name:    "Dolphin Motion",
			Mode:    ModeGenericDSU,
			BuiltIn: true,
			Motion: MotionProfile{
				Enabled:     true,
				TargetHz:    DefaultMotionHz,
				Activation:  ActivationAlwaysOn,
				Sensitivity: DefaultSensitivity,
				Deadzone:    DefaultDeadzone,
			},
		},
		{
			ID:      DualSenseProfileID,
			Name:    "DualSense",
			Mode:    ModeDualSense,
			BuiltIn: true,
			Motion: MotionProfile{
				Enabled:     true,
				TargetHz:    DefaultMotionHz,
				Activation:  ActivationAlwaysOn,
				Sensitivity: DefaultSensitivity,
				Deadzone:    DefaultDeadzone,
			},
		},
	}
}

// Store manages built-in presets and persisted custom profiles with atomic 0600 saves.
type Store struct {
	mu       sync.RWMutex
	path     string
	activeID string
	builtins []Profile
	custom   []Profile
}

// OpenStore loads persisted profiles from path (or seeds defaults if absent).
func OpenStore(path string) (*Store, error) {
	if path == "" {
		path = DefaultPath()
	}
	s := &Store{
		path:     path,
		activeID: DefaultProfileID,
		builtins: builtInPresets(),
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s, nil
		}
		return nil, fmt.Errorf("read profiles %s: %w", path, err)
	}
	if len(raw) == 0 {
		return s, nil
	}

	var st persistedState
	if err := json.Unmarshal(raw, &st); err != nil {
		return nil, fmt.Errorf("parse profiles %s: %w", path, err)
	}
	for _, cp := range st.CustomProfiles {
		norm, err := normalizeCustomProfile(cp)
		if err != nil {
			continue
		}
		if s.isBuiltInLocked(norm.ID) || s.hasCustomLocked(norm.ID) {
			continue
		}
		s.custom = append(s.custom, norm)
	}
	if st.ActiveID != "" {
		if _, ok := s.getLocked(st.ActiveID); ok {
			s.activeID = st.ActiveID
		}
	}
	return s, nil
}

func (s *Store) List() []Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]Profile, 0, len(s.builtins)+len(s.custom))
	out = append(out, s.builtins...)
	out = append(out, s.custom...)
	return out
}

func (s *Store) Active() Profile {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if p, ok := s.getLocked(s.activeID); ok {
		return p
	}
	return s.builtins[0]
}

func (s *Store) Get(id string) (Profile, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.getLocked(id)
}

func (s *Store) Use(id string) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.getLocked(id)
	if !ok {
		return Profile{}, fmt.Errorf("use profile %q: %w", id, ErrNotFound)
	}
	prev := s.activeID
	s.activeID = id
	if err := s.saveLocked(); err != nil {
		s.activeID = prev
		return Profile{}, err
	}
	return p, nil
}

func (s *Store) Create(p Profile) (Profile, error) {
	norm, err := normalizeCustomProfile(p)
	if err != nil {
		return Profile{}, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if s.isBuiltInLocked(norm.ID) || s.hasCustomLocked(norm.ID) {
		return Profile{}, fmt.Errorf("create profile %q: %w", norm.ID, ErrDuplicateID)
	}
	s.custom = append(s.custom, norm)
	if err := s.saveLocked(); err != nil {
		s.custom = s.custom[:len(s.custom)-1]
		return Profile{}, err
	}
	return norm, nil
}

func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.isBuiltInLocked(id) {
		return fmt.Errorf("delete profile %q: %w", id, ErrBuiltInImmutable)
	}
	idx := -1
	for i, cp := range s.custom {
		if cp.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("delete profile %q: %w", id, ErrNotFound)
	}

	removed := s.custom[idx]
	prevActive := s.activeID
	s.custom = append(s.custom[:idx], s.custom[idx+1:]...)
	if s.activeID == id {
		s.activeID = DefaultProfileID
	}
	if err := s.saveLocked(); err != nil {
		s.custom = append(s.custom[:idx], append([]Profile{removed}, s.custom[idx:]...)...)
		s.activeID = prevActive
		return err
	}
	return nil
}

func (s *Store) SyncPayload() SyncPayload {
	// Empty ID resolves to the global active profile under lock in SyncPayloadFor.
	return s.SyncPayloadFor("")
}

// SyncPayloadFor encodes the profile with the given ID as the active
// profile (used for per-slot ProfileSync), falling back to the global
// active profile when id is empty or unknown.
func (s *Store) SyncPayloadFor(id string) SyncPayload {
	s.mu.RLock()
	defer s.mu.RUnlock()

	active, ok := s.getLocked(id)
	if !ok {
		active, ok = s.getLocked(s.activeID)
	}
	if !ok {
		active = s.builtins[0]
	}
	summaries := make([]ProfileSummary, 0, len(s.builtins)+len(s.custom))
	for _, p := range s.builtins {
		summaries = append(summaries, ProfileSummary{
			ID:      p.ID,
			Name:    p.Name,
			Mode:    p.Mode,
			BuiltIn: true,
		})
	}
	for _, p := range s.custom {
		summaries = append(summaries, ProfileSummary{
			ID:   p.ID,
			Name: p.Name,
			Mode: p.Mode,
		})
	}
	return SyncPayload{
		Active:   active,
		Profiles: summaries,
	}
}

func (s *Store) MarshalSyncPayload() (json.RawMessage, error) {
	return s.MarshalSyncPayloadFor(s.Active().ID)
}

// MarshalSyncPayloadFor marshals SyncPayloadFor(id).
func (s *Store) MarshalSyncPayloadFor(id string) (json.RawMessage, error) {
	b, err := json.Marshal(s.SyncPayloadFor(id))
	if err != nil {
		return nil, fmt.Errorf("marshal profile sync: %w", err)
	}
	return json.RawMessage(b), nil
}

func (s *Store) isBuiltInLocked(id string) bool {
	for _, p := range s.builtins {
		if p.ID == id {
			return true
		}
	}
	return false
}

func (s *Store) hasCustomLocked(id string) bool {
	for _, p := range s.custom {
		if p.ID == id {
			return true
		}
	}
	return false
}

func (s *Store) getLocked(id string) (Profile, bool) {
	for _, p := range s.builtins {
		if p.ID == id {
			return p, true
		}
	}
	for _, p := range s.custom {
		if p.ID == id {
			return p, true
		}
	}
	return Profile{}, false
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create profile dir: %w", err)
	}
	payload, err := json.MarshalIndent(persistedState{
		ActiveID:       s.activeID,
		CustomProfiles: s.custom,
	}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode profiles: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".profiles-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp profile file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(0600); err != nil {
		cleanup()
		return fmt.Errorf("chmod temp profile file: %w", err)
	}
	if _, err := tmp.Write(payload); err != nil {
		cleanup()
		return fmt.Errorf("write temp profile file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temp profile file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp profile file: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename profile file: %w", err)
	}
	return nil
}

func normalizeCustomProfile(p Profile) (Profile, error) {
	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	p.BuiltIn = false

	if !isValidSlug(p.ID) {
		return Profile{}, fmt.Errorf("%w: id %q must be 1..64 chars of [a-z0-9-_]", ErrInvalidProfile, p.ID)
	}
	if p.Name == "" {
		return Profile{}, fmt.Errorf("%w: name is required", ErrInvalidProfile)
	}
	if p.Mode == "" {
		p.Mode = ModeGeneric
	}
	if _, ok := modeRegistry.Spec(p.Mode); !ok {
		return Profile{}, fmt.Errorf("%w: unsupported mode %q", ErrInvalidProfile, p.Mode)
	}

	if p.Motion.TargetHz == 0 {
		p.Motion.TargetHz = DefaultMotionHz
	}
	if p.Motion.TargetHz > MaxMotionHz {
		return Profile{}, fmt.Errorf("%w: target_hz %d exceeds %d", ErrInvalidProfile, p.Motion.TargetHz, MaxMotionHz)
	}
	if p.Motion.Activation == "" {
		if p.Motion.Enabled {
			p.Motion.Activation = ActivationAlwaysOn
		} else {
			p.Motion.Activation = ActivationOff
		}
	}
	switch p.Motion.Activation {
	case ActivationAlwaysOn, ActivationHoldLT, ActivationOff:
	default:
		return Profile{}, fmt.Errorf("%w: unsupported activation %q", ErrInvalidProfile, p.Motion.Activation)
	}
	if p.Motion.Sensitivity == 0 {
		p.Motion.Sensitivity = DefaultSensitivity
	}
	if math.IsNaN(float64(p.Motion.Sensitivity)) || math.IsInf(float64(p.Motion.Sensitivity), 0) || p.Motion.Sensitivity < 0 {
		return Profile{}, fmt.Errorf("%w: invalid sensitivity %v", ErrInvalidProfile, p.Motion.Sensitivity)
	}
	if math.IsNaN(float64(p.Motion.Deadzone)) || math.IsInf(float64(p.Motion.Deadzone), 0) || p.Motion.Deadzone < 0 {
		return Profile{}, fmt.Errorf("%w: invalid deadzone %v", ErrInvalidProfile, p.Motion.Deadzone)
	}
	return p, nil
}

func isValidSlug(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}
