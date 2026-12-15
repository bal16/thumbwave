package profile_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bal16/thumbwave/host/internal/profile"
)

func TestStoreSeedsBuiltInPresetsAndDefaultActive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	st, err := profile.OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	got := st.List()
	wantIDs := []string{"default-generic", "eden-motion", "cemu-motion", "dolphin-motion", "dualsense"}
	if len(got) != len(wantIDs) {
		t.Fatalf("len(List()) = %d, want %d", len(got), len(wantIDs))
	}
	for i, id := range wantIDs {
		if got[i].ID != id {
			t.Fatalf("List()[%d].ID = %q, want %q", i, got[i].ID, id)
		}
		if !got[i].BuiltIn {
			t.Fatalf("preset %q BuiltIn = false, want true", id)
		}
	}

	active := st.Active()
	if active.ID != "default-generic" || active.Mode != profile.ModeGeneric || active.Motion.Enabled {
		t.Fatalf("unexpected default active profile: %+v", active)
	}

	eden, ok := st.Get("eden-motion")
	if !ok || eden.Mode != profile.ModeGenericDSU || !eden.Motion.Enabled || eden.Motion.TargetHz != 100 {
		t.Fatalf("unexpected eden-motion preset: ok=%v %+v", ok, eden)
	}

	ds, ok := st.Get("dualsense")
	if !ok || ds.Mode != profile.ModeDualSense || !ds.Motion.Enabled || ds.Motion.TargetHz != 100 ||
		ds.Motion.Activation != profile.ActivationAlwaysOn || ds.Motion.Sensitivity != 1.0 || ds.Motion.Deadzone != 0.02 {
		t.Fatalf("unexpected dualsense preset: ok=%v %+v", ok, ds)
	}
}

func TestStoreCreateUseDeletePersistsAtomicallyWith0600(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "profiles.json")
	st, err := profile.OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	created, err := st.Create(profile.Profile{
		ID:   "zelda-totk",
		Name: "Zelda TotK",
		Mode: profile.ModeGenericDSU,
		Motion: profile.MotionProfile{
			Enabled:     true,
			TargetHz:    150,
			Activation:  profile.ActivationHoldLT,
			Sensitivity: 1.5,
			Deadzone:    0.03,
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.BuiltIn {
		t.Fatal("custom profile must not be BuiltIn")
	}

	if _, err := st.Use("zelda-totk"); err != nil {
		t.Fatalf("Use(zelda-totk): %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat(%s): %v", path, err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("file perm = %04o, want 0600", perm)
	}

	// Re-open from disk and verify persistence + SyncPayload shape.
	st2, err := profile.OpenStore(path)
	if err != nil {
		t.Fatalf("re-open OpenStore: %v", err)
	}
	if st2.Active().ID != "zelda-totk" || st2.Active().Motion.Activation != profile.ActivationHoldLT {
		t.Fatalf("re-opened active = %+v", st2.Active())
	}

	raw, err := st2.MarshalSyncPayload()
	if err != nil {
		t.Fatalf("MarshalSyncPayload: %v", err)
	}
	var sync profile.SyncPayload
	if err := json.Unmarshal(raw, &sync); err != nil {
		t.Fatalf("unmarshal SyncPayload: %v", err)
	}
	if sync.Active.ID != "zelda-totk" || len(sync.Profiles) != 6 {
		t.Fatalf("unexpected SyncPayload: %+v", sync)
	}

	// Deleting active custom profile falls back to default-generic.
	if err := st2.Delete("zelda-totk"); err != nil {
		t.Fatalf("Delete(zelda-totk): %v", err)
	}
	if st2.Active().ID != "default-generic" {
		t.Fatalf("after delete active = %q, want default-generic", st2.Active().ID)
	}

	customDS, err := st2.Create(profile.Profile{
		ID:   "ps5-custom",
		Name: "PS5 Custom",
		Mode: profile.ModeDualSense,
	})
	if err != nil {
		t.Fatalf("Create dualsense custom profile: %v", err)
	}
	if customDS.Mode != profile.ModeDualSense {
		t.Fatalf("customDS.Mode = %q, want %q", customDS.Mode, profile.ModeDualSense)
	}
}

func TestStoreValidationAndImmutability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	st, err := profile.OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	if err := st.Delete("eden-motion"); !errors.Is(err, profile.ErrBuiltInImmutable) {
		t.Fatalf("Delete(eden-motion) err = %v, want ErrBuiltInImmutable", err)
	}
	if _, err := st.Create(profile.Profile{ID: "eden-motion", Name: "Override", Mode: profile.ModeGeneric}); !errors.Is(err, profile.ErrDuplicateID) {
		t.Fatalf("Create(duplicate) err = %v, want ErrDuplicateID", err)
	}
	if _, err := st.Use("missing-id"); !errors.Is(err, profile.ErrNotFound) {
		t.Fatalf("Use(missing) err = %v, want ErrNotFound", err)
	}
	if _, err := st.Create(profile.Profile{ID: "bad id!", Name: "Bad", Mode: profile.ModeGeneric}); !errors.Is(err, profile.ErrInvalidProfile) {
		t.Fatalf("Create(bad id) err = %v, want ErrInvalidProfile", err)
	}
	if _, err := st.Create(profile.Profile{ID: "bad-mode", Name: "Bad Mode", Mode: "bogus"}); !errors.Is(err, profile.ErrInvalidProfile) {
		t.Fatalf("Create(bad mode) err = %v, want ErrInvalidProfile", err)
	}
	if _, err := st.Create(profile.Profile{
		ID:     "too-fast",
		Name:   "Fast",
		Mode:   profile.ModeGenericDSU,
		Motion: profile.MotionProfile{Enabled: true, TargetHz: 250},
	}); !errors.Is(err, profile.ErrInvalidProfile) {
		t.Fatalf("Create(hz>200) err = %v, want ErrInvalidProfile", err)
	}
}

func TestStoreSyncPayloadForSelectsProfileByID(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profiles.json")
	st, err := profile.OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}

	got := st.SyncPayloadFor("eden-motion")
	if got.Active.ID != "eden-motion" || got.Active.Mode != profile.ModeGenericDSU {
		t.Fatalf("SyncPayloadFor(eden-motion).Active = %+v, want eden-motion/generic_dsu", got.Active)
	}
	if len(got.Profiles) != 5 {
		t.Fatalf("SyncPayloadFor(eden-motion).Profiles len = %d, want 5 built-ins", len(got.Profiles))
	}

	raw, err := st.MarshalSyncPayloadFor("cemu-motion")
	if err != nil {
		t.Fatalf("MarshalSyncPayloadFor: %v", err)
	}
	var decoded profile.SyncPayload
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal SyncPayloadFor JSON: %v", err)
	}
	if decoded.Active.ID != "cemu-motion" {
		t.Fatalf("decoded Active.ID = %q, want cemu-motion", decoded.Active.ID)
	}

	if got := st.SyncPayloadFor("missing-id"); got.Active.ID != profile.DefaultProfileID {
		t.Fatalf("SyncPayloadFor(missing).Active.ID = %q, want fallback default %q", got.Active.ID, profile.DefaultProfileID)
	}
	if got := st.SyncPayloadFor(""); got.Active.ID != profile.DefaultProfileID {
		t.Fatalf("SyncPayloadFor(\"\").Active.ID = %q, want fallback default %q", got.Active.ID, profile.DefaultProfileID)
	}
}
