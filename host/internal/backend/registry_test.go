package backend

import (
	"errors"
	"reflect"
	"testing"
)

func TestDefaultModeRegistrySpecs(t *testing.T) {
	reg := DefaultModeRegistry()
	want := []ModeSpec{
		{Name: "generic", BackendName: "generic", UsesDSU: false, NativeMotion: false, MotionEnabled: false, HasLightbar: false, HasTouchpad: false, FallbackMode: ""},
		{Name: "generic_dsu", BackendName: "generic", UsesDSU: true, NativeMotion: false, MotionEnabled: true, HasLightbar: false, HasTouchpad: false, FallbackMode: ""},
		{Name: "dualsense", BackendName: "dualsense", UsesDSU: false, NativeMotion: true, MotionEnabled: true, HasLightbar: true, HasTouchpad: true, FallbackMode: "generic"},
	}
	if got := reg.Modes(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Modes() = %+v, want %+v", got, want)
	}
	for _, w := range want {
		got, ok := reg.Spec(w.Name)
		if !ok || got != w {
			t.Fatalf("Spec(%q) = %+v, %v; want %+v, true", w.Name, got, ok, w)
		}
	}
	if _, ok := reg.Spec("bogus"); ok {
		t.Fatal("Spec(bogus) ok = true, want false")
	}
}

func TestRegistrySupportedModes(t *testing.T) {
	reg := DefaultModeRegistry()
	if got, want := reg.SupportedModes(true), []string{"generic", "generic_dsu", "dualsense"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SupportedModes(true) = %v, want %v", got, want)
	}
	if got, want := reg.SupportedModes(false), []string{"generic", "dualsense"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("SupportedModes(false) = %v, want %v", got, want)
	}
}

func TestRegistryRegisterModeErrors(t *testing.T) {
	reg := NewRegistry()

	if err := reg.RegisterMode(ModeSpec{}); !errors.Is(err, ErrInvalidModeSpec) {
		t.Fatalf("RegisterMode(empty) err = %v, want ErrInvalidModeSpec", err)
	}
	if err := reg.RegisterMode(ModeSpec{Name: "x"}); !errors.Is(err, ErrInvalidModeSpec) {
		t.Fatalf("RegisterMode(no backend) err = %v, want ErrInvalidModeSpec", err)
	}
	if err := reg.RegisterMode(ModeSpec{Name: "self", BackendName: "self", FallbackMode: "self"}); !errors.Is(err, ErrFallbackCycle) {
		t.Fatalf("RegisterMode(self fallback) err = %v, want ErrFallbackCycle", err)
	}

	if err := reg.RegisterMode(ModeSpec{Name: "a", BackendName: "a", FallbackMode: "b"}); err != nil {
		t.Fatalf("RegisterMode(a->b): %v", err)
	}
	if err := reg.RegisterMode(ModeSpec{Name: "b", BackendName: "b", FallbackMode: "a"}); !errors.Is(err, ErrFallbackCycle) {
		t.Fatalf("RegisterMode(b->a cycle) err = %v, want ErrFallbackCycle", err)
	}
	if _, ok := reg.Spec("b"); ok {
		t.Fatal("Spec(b) ok = true after rejected cycle registration, want false")
	}
	if err := reg.RegisterMode(ModeSpec{Name: "a", BackendName: "a"}); !errors.Is(err, ErrDuplicateMode) {
		t.Fatalf("RegisterMode(duplicate a) err = %v, want ErrDuplicateMode", err)
	}
}

func TestRegistryRegisterBackendAndNewBackend(t *testing.T) {
	reg := DefaultModeRegistry()

	if _, err := reg.NewBackend("bogus"); !errors.Is(err, ErrUnknownMode) {
		t.Fatalf("NewBackend(bogus) err = %v, want ErrUnknownMode", err)
	}
	if _, err := reg.NewBackend("generic"); !errors.Is(err, ErrUnknownBackend) {
		t.Fatalf("NewBackend(generic) without constructor err = %v, want ErrUnknownBackend", err)
	}
	if err := reg.RegisterBackend("", func() Backend { return NewFake("generic", 1) }); !errors.Is(err, ErrInvalidBackend) {
		t.Fatalf("RegisterBackend(empty) err = %v, want ErrInvalidBackend", err)
	}
	if err := reg.RegisterBackend("generic", nil); !errors.Is(err, ErrInvalidBackend) {
		t.Fatalf("RegisterBackend(nil) err = %v, want ErrInvalidBackend", err)
	}
	if err := reg.RegisterBackend("generic", func() Backend { return NewFake("generic", 1) }); err != nil {
		t.Fatalf("RegisterBackend(generic): %v", err)
	}
	if err := reg.RegisterBackend("generic", func() Backend { return NewFake("generic", 1) }); !errors.Is(err, ErrDuplicateBackend) {
		t.Fatalf("RegisterBackend(duplicate) err = %v, want ErrDuplicateBackend", err)
	}

	// generic_dsu resolves through its BackendName (generic) constructor.
	be, err := reg.NewBackend("generic_dsu")
	if err != nil {
		t.Fatalf("NewBackend(generic_dsu): %v", err)
	}
	if be.Name() != "generic" {
		t.Fatalf("NewBackend(generic_dsu).Name() = %q, want generic", be.Name())
	}
}

func TestRegistryFallbackChain(t *testing.T) {
	reg := DefaultModeRegistry()

	chain, err := reg.FallbackChain("dualsense")
	if err != nil {
		t.Fatalf("FallbackChain(dualsense): %v", err)
	}
	wantGeneric, _ := reg.Spec("generic")
	if len(chain) != 1 || chain[0] != wantGeneric {
		t.Fatalf("FallbackChain(dualsense) = %+v, want [%+v]", chain, wantGeneric)
	}

	chain, err = reg.FallbackChain("generic")
	if err != nil || len(chain) != 0 {
		t.Fatalf("FallbackChain(generic) = %+v, %v; want empty, nil", chain, err)
	}

	if dsuSpec, ok := reg.Spec("generic_dsu"); !ok || dsuSpec.FallbackMode != "" {
		t.Fatalf("generic_dsu FallbackMode = %q, want empty", dsuSpec.FallbackMode)
	}
	if err := reg.RegisterMode(ModeSpec{Name: "self", BackendName: "self", FallbackMode: " self "}); !errors.Is(err, ErrFallbackCycle) {
		t.Fatalf("RegisterMode(self -> ' self ') err = %v, want ErrFallbackCycle", err)
	}

	if _, err := reg.FallbackChain("bogus"); !errors.Is(err, ErrUnknownMode) {
		t.Fatalf("FallbackChain(bogus) err = %v, want ErrUnknownMode", err)
	}

	forward := NewRegistry()
	if err := forward.RegisterMode(ModeSpec{Name: "a", BackendName: "a", FallbackMode: "missing"}); err != nil {
		t.Fatalf("RegisterMode(a->missing): %v", err)
	}
	if _, err := forward.FallbackChain("a"); !errors.Is(err, ErrUnknownMode) {
		t.Fatalf("FallbackChain(a->missing) err = %v, want ErrUnknownMode", err)
	}
}

func TestRegistryClampMode(t *testing.T) {
	reg := DefaultModeRegistry()
	cases := []struct {
		name          string
		desired       string
		activeBackend string
		hasMotionSink bool
		want          string
	}{
		{"generic on generic", "generic", "generic", false, "generic"},
		{"generic_dsu with sink", "generic_dsu", "generic", true, "generic_dsu"},
		{"generic_dsu without sink clamps to generic", "generic_dsu", "generic", false, "generic"},
		{"dualsense desired on generic backend", "dualsense", "generic", true, "generic"},
		{"generic desired on dualsense backend", "generic", "dualsense", true, "dualsense"},
		{"generic_dsu desired on dualsense backend", "generic_dsu", "dualsense", true, "dualsense"},
		{"dualsense on dualsense", "dualsense", "dualsense", false, "dualsense"},
		{"unknown desired on generic", "bogus", "generic", true, "generic"},
		{"unknown desired on dualsense", "bogus", "dualsense", true, "dualsense"},
		{"unknown desired on fake backend", "bogus", "fake", true, "fake"},
		{"generic desired on fake backend", "generic", "fake", true, "fake"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := reg.ClampMode(tc.desired, tc.activeBackend, tc.hasMotionSink); got != tc.want {
				t.Fatalf("ClampMode(%q, %q, %v) = %q, want %q", tc.desired, tc.activeBackend, tc.hasMotionSink, got, tc.want)
			}
		})
	}
}
