package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	pinIterations = 600000
	pinSaltBytes  = 16
	pinHashBytes  = 32
)

// pinVerifier is a PBKDF2-HMAC-SHA256 hash of the alarm PIN. The keypad checks
// the PIN locally; the PIN is never published, logged or written to the
// verifier file.
type pinVerifier struct {
	iterations int
	salt       []byte
	hash       []byte
}

type pinFile struct {
	Version    int    `json:"version"`
	Algo       string `json:"algo"`
	Iterations int    `json:"iterations"`
	Salt       string `json:"salt"` // base64url
	Hash       string `json:"hash"` // base64url
}

// loadOrCreatePIN loads the verifier from path. When pin is non-empty (from
// KEYPAD_PIN) it is the source of truth: a matching existing verifier is
// reused, otherwise a new one is derived and written (rotation).
func loadOrCreatePIN(path, pin string) (*pinVerifier, error) {
	if pin != "" {
		if !validPIN(pin) {
			return nil, errors.New("KEYPAD_PIN: must be at least six digits")
		}
		if existing, err := loadPINFile(path); err == nil && existing.verify(pin) {
			return existing, nil
		}
		v, err := derivePIN(pin, pinIterations)
		if err != nil {
			return nil, err
		}
		if err := savePINFile(path, v); err != nil {
			return nil, err
		}
		return v, nil
	}
	v, err := loadPINFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("KEYPAD_PIN_FILE: no PIN verifier and KEYPAD_PIN is not set")
		}
		return nil, err
	}
	return v, nil
}

func loadPINFile(path string) (*pinVerifier, error) {
	// #nosec G304 -- the path comes from configuration (KEYPAD_PIN_FILE), not user input.
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var pf pinFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return nil, fmt.Errorf("PIN verifier file: %w", err)
	}
	if pf.Version != 1 || pf.Algo != "pbkdf2-sha256" || pf.Iterations <= 0 {
		return nil, errors.New("PIN verifier file: unsupported format")
	}
	salt, err := DecodeBase64URL(pf.Salt)
	if err != nil || len(salt) < 8 {
		return nil, errors.New("PIN verifier file: invalid salt")
	}
	hash, err := DecodeBase64URL(pf.Hash)
	if err != nil || len(hash) < 16 {
		return nil, errors.New("PIN verifier file: invalid hash")
	}
	return &pinVerifier{iterations: pf.Iterations, salt: salt, hash: hash}, nil
}

func savePINFile(path string, v *pinVerifier) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("PIN verifier directory: %w", err)
	}
	b, err := json.MarshalIndent(pinFile{
		Version:    1,
		Algo:       "pbkdf2-sha256",
		Iterations: v.iterations,
		Salt:       EncodeBase64URL(v.salt),
		Hash:       EncodeBase64URL(v.hash),
	}, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	tmp, err := os.CreateTemp(dir, ".pin-*.json")
	if err != nil {
		return fmt.Errorf("PIN verifier file: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func derivePIN(pin string, iterations int) (*pinVerifier, error) {
	salt := make([]byte, pinSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	hash, err := pbkdf2.Key(sha256.New, pin, salt, iterations, pinHashBytes)
	if err != nil {
		return nil, err
	}
	return &pinVerifier{iterations: iterations, salt: salt, hash: hash}, nil
}

func (v *pinVerifier) verify(pin string) bool {
	if v == nil || len(v.hash) == 0 || v.iterations <= 0 {
		return false
	}
	got, err := pbkdf2.Key(sha256.New, pin, v.salt, v.iterations, len(v.hash))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(got, v.hash) == 1
}

func validPIN(pin string) bool {
	if len(pin) < 6 {
		return false
	}
	for _, r := range pin {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// pinLockout holds the in-memory failure counter and lockout deadline. It is
// reset by a successful PIN and when the alarm is disarmed, matching the
// previous shop-alarm behaviour (ADR 0003, ADR 0006).
type pinLockout struct {
	after     int
	lock      time.Duration
	hardAfter int
	hard      time.Duration
	now       func() time.Time

	failures    int
	lockedUntil time.Time
}

func newPINLockout(after int, lock time.Duration, hardAfter int, hard time.Duration) *pinLockout {
	return &pinLockout{
		after:     after,
		lock:      lock,
		hardAfter: hardAfter,
		hard:      hard,
		now:       time.Now,
	}
}

// locked reports whether attempts are currently refused. An expired lockout is
// cleared; the failure count stays until a success or disarm.
func (l *pinLockout) locked() bool {
	if l.lockedUntil.IsZero() {
		return false
	}
	if !l.now().Before(l.lockedUntil) {
		l.lockedUntil = time.Time{}
		return false
	}
	return true
}

// fail records one wrong PIN and applies the soft or hard lockout threshold.
// It returns whether the keypad is now locked out.
func (l *pinLockout) fail() bool {
	l.failures++
	now := l.now()
	switch {
	case l.hardAfter > 0 && l.failures >= l.hardAfter:
		l.lockedUntil = now.Add(l.hard)
	case l.after > 0 && l.failures >= l.after:
		l.lockedUntil = now.Add(l.lock)
	}
	return l.locked()
}

func (l *pinLockout) reset() {
	l.failures = 0
	l.lockedUntil = time.Time{}
}
