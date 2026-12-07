package session

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const expectedPubKeyLen = 32

var ErrInvalidPublicKey = errors.New("invalid client public key length")

// TrustedDevice represents a paired client persisted in DeviceStore.
type TrustedDevice struct {
	ID        string    `json:"id"`
	PublicKey string    `json:"public_key"`
	Name      string    `json:"name,omitempty"`
	PairedAt  time.Time `json:"paired_at"`
}

// DeviceStore persists Trusted Client static public keys on disk with 0600 permissions.
type DeviceStore struct {
	path string

	mu    sync.RWMutex
	byKey map[string]TrustedDevice // key: raw 32-byte string(pubKey)
	byID  map[string]string        // id -> raw 32-byte string(pubKey)
}

type persistedStore struct {
	Devices []TrustedDevice `json:"devices"`
}

// OpenDeviceStore loads an existing Trusted Client store or initializes an empty one at path.
func OpenDeviceStore(path string) (*DeviceStore, error) {
	ds := &DeviceStore{
		path:  path,
		byKey: make(map[string]TrustedDevice),
		byID:  make(map[string]string),
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ds, nil
		}
		return nil, fmt.Errorf("read device store: %w", err)
	}
	var ps persistedStore
	if err := json.Unmarshal(raw, &ps); err != nil {
		return nil, fmt.Errorf("parse device store: %w", err)
	}
	for _, dev := range ps.Devices {
		pk, err := base64.RawURLEncoding.DecodeString(dev.PublicKey)
		if err != nil || len(pk) != expectedPubKeyLen {
			return nil, fmt.Errorf("load device %q: %w", dev.ID, ErrInvalidPublicKey)
		}
		k := string(pk)
		ds.byKey[k] = dev
		ds.byID[dev.ID] = k
	}
	return ds, nil
}

func deviceIDForKey(pubKey []byte) string {
	sum := sha256.Sum256(pubKey)
	return hex.EncodeToString(sum[:8])
}

func (s *DeviceStore) IsTrusted(pubKey []byte) bool {
	if len(pubKey) != expectedPubKeyLen {
		return false
	}
	s.mu.RLock()
	_, ok := s.byKey[string(pubKey)]
	s.mu.RUnlock()
	return ok
}

func (s *DeviceStore) Add(pubKey []byte, name string) (TrustedDevice, error) {
	if len(pubKey) != expectedPubKeyLen {
		return TrustedDevice{}, fmt.Errorf("add trusted device: %w: got %d", ErrInvalidPublicKey, len(pubKey))
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	k := string(pubKey)
	if existing, ok := s.byKey[k]; ok {
		if name != "" && existing.Name != name {
			prev := existing
			existing.Name = name
			s.byKey[k] = existing
			if err := s.saveLocked(); err != nil {
				s.byKey[k] = prev
				return TrustedDevice{}, err
			}
		}
		return existing, nil
	}

	dev := TrustedDevice{
		ID:        deviceIDForKey(pubKey),
		PublicKey: base64.RawURLEncoding.EncodeToString(pubKey),
		Name:      name,
		PairedAt:  time.Now().UTC(),
	}
	s.byKey[k] = dev
	s.byID[dev.ID] = k
	if err := s.saveLocked(); err != nil {
		delete(s.byKey, k)
		delete(s.byID, dev.ID)
		return TrustedDevice{}, err
	}
	return dev, nil
}

// UpdateName updates a Trusted Client's display name only if its key is still trusted.
// Returns (false, nil) if the key is not present (e.g., revoked concurrently), never re-inserting it.
func (s *DeviceStore) UpdateName(pubKey []byte, name string) (bool, error) {
	if len(pubKey) != expectedPubKeyLen {
		return false, fmt.Errorf("update trusted device name: %w: got %d", ErrInvalidPublicKey, len(pubKey))
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	k := string(pubKey)
	existing, ok := s.byKey[k]
	if !ok {
		return false, nil
	}
	if name != "" && existing.Name != name {
		prev := existing
		existing.Name = name
		s.byKey[k] = existing
		if err := s.saveLocked(); err != nil {
			s.byKey[k] = prev
			return true, err
		}
	}
	return true, nil
}

func (s *DeviceStore) List() []TrustedDevice {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sortedLocked()
}

// Revoke removes a Trusted Client by ID or base64url public key and persists the change.
// Returns the revoked raw 32-byte public key and true if found.
func (s *DeviceStore) Revoke(idOrKey string) ([]byte, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	rawKey, ok := s.byID[idOrKey]
	if !ok {
		if pk, err := base64.RawURLEncoding.DecodeString(idOrKey); err == nil && len(pk) == expectedPubKeyLen {
			if _, exists := s.byKey[string(pk)]; exists {
				rawKey = string(pk)
				ok = true
			}
		}
	}
	if !ok {
		return nil, false, nil
	}

	dev := s.byKey[rawKey]
	delete(s.byKey, rawKey)
	delete(s.byID, dev.ID)
	if err := s.saveLocked(); err != nil {
		s.byKey[rawKey] = dev
		s.byID[dev.ID] = rawKey
		return nil, false, err
	}
	return []byte(rawKey), true, nil
}

func (s *DeviceStore) sortedLocked() []TrustedDevice {
	out := make([]TrustedDevice, 0, len(s.byKey))
	for _, dev := range s.byKey {
		out = append(out, dev)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].PairedAt.Equal(out[j].PairedAt) {
			return out[i].PairedAt.Before(out[j].PairedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (s *DeviceStore) saveLocked() error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("create device store dir: %w", err)
	}
	data, err := json.MarshalIndent(persistedStore{Devices: s.sortedLocked()}, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal device store: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".trusted_clients-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp store file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp store file: %w", err)
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp store file: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp store file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp store file: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		return fmt.Errorf("rename device store: %w", err)
	}
	cleanup = false
	return nil
}
