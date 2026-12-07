package session_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/bal16/thumbwave/host/internal/session"
)

func TestDeviceStorePersistenceListAndRevoke(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state", "trusted_clients.json")

	s, err := session.OpenDeviceStore(path)
	if err != nil {
		t.Fatalf("OpenDeviceStore(new): %v", err)
	}
	if len(s.List()) != 0 {
		t.Fatalf("expected empty list, got %d", len(s.List()))
	}

	pk1 := bytes.Repeat([]byte{0x11}, 32)
	pk2 := bytes.Repeat([]byte{0x22}, 32)

	dev1, err := s.Add(pk1, "Pixel 8")
	if err != nil {
		t.Fatalf("Add(pk1): %v", err)
	}
	if dev1.ID == "" || dev1.Name != "Pixel 8" {
		t.Fatalf("unexpected dev1: %+v", dev1)
	}
	if _, err := s.Add(pk2, "Galaxy S24"); err != nil {
		t.Fatalf("Add(pk2): %v", err)
	}
	if !s.IsTrusted(pk1) || !s.IsTrusted(pk2) {
		t.Fatal("added keys must be trusted")
	}
	if s.IsTrusted(bytes.Repeat([]byte{0x33}, 32)) {
		t.Fatal("unknown key must not be trusted")
	}

	// File must be 0600 (owner read/write only).
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat store: %v", err)
	}
	if fi.Mode().Perm() != 0600 {
		t.Fatalf("store mode = %o, want 0600", fi.Mode().Perm())
	}

	// Re-open store to verify persistence across daemon restarts.
	s2, err := session.OpenDeviceStore(path)
	if err != nil {
		t.Fatalf("OpenDeviceStore(reload): %v", err)
	}
	if !s2.IsTrusted(pk1) || !s2.IsTrusted(pk2) || len(s2.List()) != 2 {
		t.Fatalf("reloaded store mismatch: list=%d", len(s2.List()))
	}

	// Revoke dev1 and verify persistence.
	revokedPK, ok, err := s2.Revoke(dev1.ID)
	if err != nil || !ok || !bytes.Equal(revokedPK, pk1) {
		t.Fatalf("Revoke(%s): ok=%v err=%v", dev1.ID, ok, err)
	}
	if s2.IsTrusted(pk1) || !s2.IsTrusted(pk2) {
		t.Fatal("trust state wrong after Revoke")
	}
	if _, ok, err := s2.Revoke(dev1.ID); err != nil || ok {
		t.Fatalf("second Revoke must return ok=false, got ok=%v err=%v", ok, err)
	}

	s3, err := session.OpenDeviceStore(path)
	if err != nil {
		t.Fatalf("OpenDeviceStore(after revoke): %v", err)
	}
	if s3.IsTrusted(pk1) || !s3.IsTrusted(pk2) || len(s3.List()) != 1 {
		t.Fatalf("revocation did not persist: list=%d", len(s3.List()))
	}
}
