package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	// Legacy v1 PBKDF2 verifier. Kept so an existing pin.json still verifies
	// during the one-time migration to Argon2id.
	pinIterations = 600000

	// Argon2id v2 parameters, calibrated on the shop Pi (ARMv7 1.2 GHz, 4
	// cores): 32 MiB, t=3, p=4 measured ~0.48 s. Memory-hard and uses the
	// available cores, so online verification is fast without lowering the
	// offline guessing cost.
	pinArgonTime    = 3
	pinArgonMemory  = 32 * 1024 // KiB
	pinArgonThreads = 4

	pinSaltBytes = 16
	pinHashBytes = 32
)

// pinVerifier is a PIN hash. Version 2 is Argon2id; version 1 is the legacy
// PBKDF2-HMAC-SHA256 verifier, accepted for migration only. The keypad checks
// the PIN locally; the PIN is never published, logged or written to the
// verifier file.
type pinVerifier struct {
	version    int
	iterations int
	time       uint32
	memory     uint32
	threads    uint8
	salt       []byte
	hash       []byte
}

type pinFile struct {
	Version    int    `json:"version"`
	Algo       string `json:"algo"`
	Iterations int    `json:"iterations,omitempty"`
	Time       uint32 `json:"time,omitempty"`
	Memory     uint32 `json:"memory_kib,omitempty"`
	Threads    uint8  `json:"threads,omitempty"`
	Salt       string `json:"salt"` // base64url
	Hash       string `json:"hash"` // base64url
}

// loadOrCreatePIN loads the verifier from path. When pin is non-empty (from
// KEYPAD_PIN) it is the source of truth: a matching v2 verifier is reused, a
// matching v1 PBKDF2 verifier is migrated to v2, otherwise a new v2 verifier
// is derived and written (rotation).
func loadOrCreatePIN(path, pin string) (*pinVerifier, error) {
	if pin != "" {
		if !validPIN(pin) {
			return nil, errors.New("KEYPAD_PIN: must be at least six digits")
		}
		if existing, err := loadPINFile(path); err == nil && existing.verify(pin) {
			if existing.version == 2 {
				return existing, nil
			}
			v, err := derivePIN(pin)
			if err != nil {
				return nil, err
			}
			if err := savePINFile(path, v); err != nil {
				return nil, err
			}
			slog.Info("migrated PIN verifier", "from", "pbkdf2-sha256", "to", "argon2id")
			return v, nil
		}
		v, err := derivePIN(pin)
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
	if v.version == 1 {
		slog.Warn("PIN verifier uses legacy pbkdf2-sha256; set KEYPAD_PIN to migrate to argon2id")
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
	salt, err := DecodeBase64URL(pf.Salt)
	if err != nil || len(salt) < 8 {
		return nil, errors.New("PIN verifier file: invalid salt")
	}
	hash, err := DecodeBase64URL(pf.Hash)
	if err != nil || len(hash) < 16 {
		return nil, errors.New("PIN verifier file: invalid hash")
	}
	switch pf.Version {
	case 1:
		if pf.Algo != "pbkdf2-sha256" || pf.Iterations <= 0 {
			return nil, errors.New("PIN verifier file: unsupported format")
		}
		return &pinVerifier{version: 1, iterations: pf.Iterations, salt: salt, hash: hash}, nil
	case 2:
		if pf.Algo != "argon2id" || pf.Time == 0 || pf.Memory == 0 || pf.Threads == 0 {
			return nil, errors.New("PIN verifier file: unsupported format")
		}
		if pf.Memory > 1024*1024 {
			return nil, errors.New("PIN verifier file: memory parameter too large")
		}
		return &pinVerifier{
			version: 2, time: pf.Time, memory: pf.Memory, threads: pf.Threads, salt: salt, hash: hash,
		}, nil
	default:
		return nil, errors.New("PIN verifier file: unsupported format")
	}
}

func savePINFile(path string, v *pinVerifier) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("PIN verifier directory: %w", err)
	}
	pf := pinFile{
		Version: v.version,
		Salt:    EncodeBase64URL(v.salt),
		Hash:    EncodeBase64URL(v.hash),
	}
	switch v.version {
	case 1:
		pf.Algo = "pbkdf2-sha256"
		pf.Iterations = v.iterations
	case 2:
		pf.Algo = "argon2id"
		pf.Time = v.time
		pf.Memory = v.memory
		pf.Threads = v.threads
	default:
		return errors.New("PIN verifier file: unsupported version")
	}
	b, err := json.MarshalIndent(pf, "", "  ")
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

// derivePIN creates a new v2 Argon2id verifier.
func derivePIN(pin string) (*pinVerifier, error) {
	return deriveArgon2PIN(pin, pinArgonTime, pinArgonMemory, pinArgonThreads)
}

func deriveArgon2PIN(pin string, timeCost, memory uint32, threads uint8) (*pinVerifier, error) {
	salt := make([]byte, pinSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	hash := argon2.IDKey([]byte(pin), salt, timeCost, memory, threads, pinHashBytes)
	return &pinVerifier{
		version: 2, time: timeCost, memory: memory, threads: threads, salt: salt, hash: hash,
	}, nil
}

// derivePBKDF2PIN creates a legacy v1 verifier; used by migration tests.
func derivePBKDF2PIN(pin string, iterations int) (*pinVerifier, error) {
	salt := make([]byte, pinSaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	hash, err := pbkdf2.Key(sha256.New, pin, salt, iterations, pinHashBytes)
	if err != nil {
		return nil, err
	}
	return &pinVerifier{version: 1, iterations: iterations, salt: salt, hash: hash}, nil
}

func (v *pinVerifier) verify(pin string) bool {
	if v == nil || len(v.hash) == 0 {
		return false
	}
	var got []byte
	switch v.version {
	case 1:
		if v.iterations <= 0 {
			return false
		}
		var err error
		got, err = pbkdf2.Key(sha256.New, pin, v.salt, v.iterations, len(v.hash))
		if err != nil {
			return false
		}
	case 2:
		if v.time == 0 || v.memory == 0 || v.threads == 0 {
			return false
		}
		got = argon2.IDKey([]byte(pin), v.salt, v.time, v.memory, v.threads, uint32(len(v.hash)))
	default:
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
