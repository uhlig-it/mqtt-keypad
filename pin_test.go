package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPINVerifierDeriveAndVerify(t *testing.T) {
	v, err := derivePIN("123456", 1000)
	if err != nil {
		t.Fatalf("derivePIN() error = %v", err)
	}
	if !v.verify("123456") {
		t.Fatal("correct PIN rejected")
	}
	if v.verify("000000") {
		t.Fatal("wrong PIN accepted")
	}
	if v.verify("12345") {
		t.Fatal("short PIN accepted")
	}
}

func TestLoadOrCreatePINPersistsAndRotates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pin.json")

	v1, err := loadOrCreatePIN(path, "123456")
	if err != nil {
		t.Fatalf("loadOrCreatePIN() error = %v", err)
	}
	if !v1.verify("123456") {
		t.Fatal("first verifier does not accept the PIN")
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat pin file: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("pin file mode = %o, want 600", fi.Mode().Perm())
	}
	raw, _ := os.ReadFile(path)
	if string(raw) == "" || stringsContains(string(raw), "123456") {
		t.Fatalf("pin file must hold a verifier, not the PIN: %q", raw)
	}

	// Loading without KEYPAD_PIN reuses the verifier.
	v2, err := loadOrCreatePIN(path, "")
	if err != nil {
		t.Fatalf("loadOrCreatePIN() without PIN error = %v", err)
	}
	if !v2.verify("123456") {
		t.Fatal("reloaded verifier does not accept the PIN")
	}

	// A new PIN rotates the verifier.
	v3, err := loadOrCreatePIN(path, "654321")
	if err != nil {
		t.Fatalf("rotation error = %v", err)
	}
	if !v3.verify("654321") || v3.verify("123456") {
		t.Fatal("rotated verifier does not match the new PIN only")
	}
}

func TestLoadOrCreatePINRequiresSource(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pin.json")
	if _, err := loadOrCreatePIN(path, ""); err == nil {
		t.Fatal("loadOrCreatePIN() error = nil, want error with no file and no PIN")
	}
	if _, err := loadOrCreatePIN(path, "12345"); err == nil {
		t.Fatal("loadOrCreatePIN() error = nil, want error for a short PIN")
	}
	if _, err := loadOrCreatePIN(path, "12345a"); err == nil {
		t.Fatal("loadOrCreatePIN() error = nil, want error for a non-numeric PIN")
	}
}

func TestPINLockoutThresholds(t *testing.T) {
	now := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	l := newPINLockout(3, 60*time.Second, 6, 5*time.Minute)
	l.now = func() time.Time { return now }

	if l.locked() {
		t.Fatal("fresh lockout is locked")
	}
	for i := 0; i < 2; i++ {
		if l.fail() {
			t.Fatalf("locked after %d failures, want soft lockout at 3", i+1)
		}
	}
	if !l.fail() {
		t.Fatal("not locked after 3 failures")
	}
	if !l.locked() {
		t.Fatal("locked() = false after soft lockout")
	}
	now = now.Add(61 * time.Second)
	if l.locked() {
		t.Fatal("still locked after soft lockout expired")
	}
	if !l.fail() {
		t.Fatal("not re-locked on the next failure")
	}
	// Clear the soft lockout between failures to reach the hard threshold.
	for l.failures < 5 {
		now = now.Add(61 * time.Second)
		l.fail()
	}
	now = now.Add(61 * time.Second)
	if !l.fail() {
		t.Fatal("not hard-locked at 6 failures")
	}
	now = now.Add(5 * time.Minute)
	if l.locked() {
		t.Fatal("still locked after hard lockout expired")
	}
	l.reset()
	if l.failures != 0 || l.locked() {
		t.Fatalf("reset left failures=%d locked=%v", l.failures, l.locked())
	}
}

func stringsContains(haystack, needle string) bool {
	return len(needle) > 0 && len(haystack) >= len(needle) && indexOf(haystack, needle) >= 0
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
