package token

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Revocations is a live revocation list persisted as a JSON object of jti to
// expiry (0 means "keep until explicitly removed").
type Revocations struct {
	mu   sync.RWMutex
	path string
	m    map[string]int64
}

// OpenRevocations loads path if it exists. An empty path keeps the list in
// memory only.
func OpenRevocations(path string) (*Revocations, error) {
	r := &Revocations{path: path, m: make(map[string]int64)}
	if path == "" {
		return r, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return r, nil
	}
	if err := json.Unmarshal(b, &r.m); err != nil {
		return nil, err
	}
	if r.m == nil {
		r.m = make(map[string]int64)
	}
	return r, nil
}

// Revoke adds jti and atomically persists the list.
func (r *Revocations) Revoke(jti string, exp int64) error {
	if jti == "" {
		return errors.New("jti is required")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[jti] = exp
	return r.persistLocked()
}

// IsRevoked reports whether jti has been revoked.
func (r *Revocations) IsRevoked(jti string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.m[jti]
	return ok
}

// Cleanup drops entries whose expiry has passed. Expiry 0 is kept.
func (r *Revocations) Cleanup(now int64) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	changed := false
	for jti, exp := range r.m {
		if exp != 0 && exp <= now {
			delete(r.m, jti)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	return r.persistLocked()
}

func (r *Revocations) persistLocked() error {
	if r.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(r.m)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(r.path), ".revoke-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, r.path)
}
