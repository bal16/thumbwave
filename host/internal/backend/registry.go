package backend

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Canonical controller mode names sent on the wire and stored in profiles.
const (
	ModeGeneric    = "generic"
	ModeGenericDSU = "generic_dsu"
	ModeDualSense  = "dualsense"
)

var (
	ErrDuplicateMode    = errors.New("duplicate controller mode")
	ErrDuplicateBackend = errors.New("duplicate backend constructor")
	ErrUnknownMode      = errors.New("unknown controller mode")
	ErrUnknownBackend   = errors.New("unknown backend")
	ErrInvalidModeSpec  = errors.New("invalid mode spec")
	ErrInvalidBackend   = errors.New("invalid backend registration")
	ErrFallbackCycle    = errors.New("mode fallback cycle")
)

// ModeSpec is pure controller-mode metadata. It deliberately carries no
// backend constructor so standalone callers (profile store, thumbwavectl)
// can validate modes without importing concrete backend packages.
type ModeSpec struct {
	Name         string
	BackendName  string
	UsesDSU      bool
	NativeMotion bool
	// MotionEnabled reports whether a profile with motion enabled should
	// stream SetMotionConfig enabled=true in this mode.
	MotionEnabled bool
	HasLightbar   bool
	HasTouchpad   bool
	// FallbackMode is tried when creating this mode's backend fails.
	// Empty means no creation-failure fallback.
	FallbackMode string
}

// Registry holds ModeSpec metadata and backend constructors keyed by
// backend name. The zero value is not usable; use NewRegistry or
// DefaultModeRegistry.
type Registry struct {
	mu           sync.RWMutex
	order        []string
	modes        map[string]ModeSpec
	constructors map[string]func() Backend
}

func NewRegistry() *Registry {
	return &Registry{
		modes:        make(map[string]ModeSpec),
		constructors: make(map[string]func() Backend),
	}
}

// DefaultModeRegistry returns a Registry seeded with the built-in mode
// metadata and no backend constructors. Concrete constructors are wired
// by the daemon via RegisterBackend, avoiding import cycles with the
// backend/generic and backend/dualsense subpackages.
func DefaultModeRegistry() *Registry {
	r := NewRegistry()
	for _, spec := range []ModeSpec{
		{Name: ModeGeneric, BackendName: ModeGeneric},
		{Name: ModeGenericDSU, BackendName: ModeGeneric, UsesDSU: true, MotionEnabled: true},
		{Name: ModeDualSense, BackendName: ModeDualSense, NativeMotion: true, MotionEnabled: true, HasLightbar: true, HasTouchpad: true, FallbackMode: ModeGeneric},
	} {
		r.modes[spec.Name] = spec
		r.order = append(r.order, spec.Name)
	}
	return r
}

// RegisterMode adds a mode. It rejects empty name/backend, duplicate
// names, and fallback chains that cycle back to the new mode.
func (r *Registry) RegisterMode(spec ModeSpec) error {
	spec.Name = strings.TrimSpace(spec.Name)
	spec.BackendName = strings.TrimSpace(spec.BackendName)
	spec.FallbackMode = strings.TrimSpace(spec.FallbackMode)
	if spec.Name == "" || spec.BackendName == "" {
		return fmt.Errorf("register mode %q: %w", spec.Name, ErrInvalidModeSpec)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.modes[spec.Name]; exists {
		return fmt.Errorf("register mode %q: %w", spec.Name, ErrDuplicateMode)
	}
	if err := r.fallbackCycleLocked(spec); err != nil {
		return err
	}
	r.modes[spec.Name] = spec
	r.order = append(r.order, spec.Name)
	return nil
}

func (r *Registry) fallbackCycleLocked(spec ModeSpec) error {
	visited := map[string]bool{spec.Name: true}
	for cur := spec.FallbackMode; cur != ""; {
		if visited[cur] {
			return fmt.Errorf("register mode %q: fallback %q: %w", spec.Name, cur, ErrFallbackCycle)
		}
		visited[cur] = true
		next, ok := r.modes[cur]
		if !ok {
			return nil
		}
		cur = next.FallbackMode
	}
	return nil
}

// RegisterBackend registers the constructor for a backend name
// (ModeSpec.BackendName). It rejects empty names, nil constructors,
// and duplicate registrations.
func (r *Registry) RegisterBackend(backendName string, fn func() Backend) error {
	backendName = strings.TrimSpace(backendName)
	if backendName == "" || fn == nil {
		return fmt.Errorf("register backend %q: %w", backendName, ErrInvalidBackend)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.constructors[backendName]; exists {
		return fmt.Errorf("register backend %q: %w", backendName, ErrDuplicateBackend)
	}
	r.constructors[backendName] = fn
	return nil
}

// Spec returns the metadata for mode, if registered.
func (r *Registry) Spec(mode string) (ModeSpec, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	spec, ok := r.modes[mode]
	return spec, ok
}

// Modes returns all registered specs in registration order.
func (r *Registry) Modes() []ModeSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]ModeSpec, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.modes[name])
	}
	return out
}

// SupportedModes returns mode names in registration order, omitting
// DSU modes when no motion sink is available.
func (r *Registry) SupportedModes(hasMotionSink bool) []string {
	var out []string
	for _, spec := range r.Modes() {
		if spec.UsesDSU && !hasMotionSink {
			continue
		}
		out = append(out, spec.Name)
	}
	return out
}

// NewBackend creates a backend for mode via its registered constructor.
func (r *Registry) NewBackend(mode string) (Backend, error) {
	spec, ok := r.Spec(mode)
	if !ok {
		return nil, fmt.Errorf("create backend for mode %q: %w", mode, ErrUnknownMode)
	}
	r.mu.RLock()
	fn, registered := r.constructors[spec.BackendName]
	r.mu.RUnlock()
	if !registered {
		return nil, fmt.Errorf("create backend for mode %q: backend %q: %w", mode, spec.BackendName, ErrUnknownBackend)
	}
	be := fn()
	if be == nil {
		return nil, fmt.Errorf("create backend for mode %q: backend %q: %w", mode, spec.BackendName, ErrUnknownBackend)
	}
	return be, nil
}

// FallbackChain returns the specs to try, in order, when creating
// mode's backend fails. Fallback targets may be registered after the
// mode that references them; unknown targets and cycles are explicit
// errors here rather than at registration time.
func (r *Registry) FallbackChain(mode string) ([]ModeSpec, error) {
	spec, ok := r.Spec(mode)
	if !ok {
		return nil, fmt.Errorf("fallback chain for mode %q: %w", mode, ErrUnknownMode)
	}
	visited := map[string]bool{mode: true}
	var chain []ModeSpec
	for cur := spec.FallbackMode; cur != ""; {
		if visited[cur] {
			return nil, fmt.Errorf("fallback chain for mode %q: fallback %q: %w", mode, cur, ErrFallbackCycle)
		}
		visited[cur] = true
		next, ok := r.Spec(cur)
		if !ok {
			return nil, fmt.Errorf("fallback chain for mode %q: fallback mode %q: %w", mode, cur, ErrUnknownMode)
		}
		chain = append(chain, next)
		cur = next.FallbackMode
	}
	return chain, nil
}

// ClampMode maps a requested mode onto the currently active backend.
// A desired mode whose backend differs from the active backend is
// clamped to the active backend name. A DSU mode requested without a
// motion sink degrades to the same backend's non-DSU mode. Unknown
// desired modes clamp to the active backend name unchanged.
func (r *Registry) ClampMode(desired, activeBackend string, hasMotionSink bool) string {
	spec, ok := r.Spec(desired)
	if !ok || spec.BackendName != activeBackend {
		return activeBackend
	}
	if spec.UsesDSU && !hasMotionSink {
		if fallback, ok := r.Spec(spec.FallbackMode); ok && fallback.BackendName == activeBackend && !fallback.UsesDSU {
			return fallback.Name
		}
		for _, m := range r.Modes() {
			if m.BackendName == activeBackend && !m.UsesDSU {
				return m.Name
			}
		}
	}
	return spec.Name
}
