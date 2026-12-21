package main

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadOrCreateKeyGeneratesAndReloads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keypair.json")

	k1, err := loadOrCreateKey(path, "shop-keypad")
	if err != nil {
		t.Fatalf("loadOrCreateKey() error = %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat keypair file: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("keypair file mode = %o, want 600", fi.Mode().Perm())
	}
	if k1.enrollmentLine() != "shop-keypad="+EncodeBase64URL(k1.pub) {
		t.Fatalf("enrollment line = %q", k1.enrollmentLine())
	}

	k2, err := loadOrCreateKey(path, "shop-keypad")
	if err != nil {
		t.Fatalf("reload error = %v", err)
	}
	if !k1.pub.Equal(k2.pub) {
		t.Fatal("reloaded key has a different public key")
	}

	// A key file enrolled under another key id must not be silently reused.
	if _, err := loadOrCreateKey(path, "other-keypad"); err == nil {
		t.Fatal("loadOrCreateKey() error = nil, want key-id mismatch error")
	}
}

func TestSigningKeyProducesVerifiableSignature(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	k := newSigningKey("shop-keypad", seed)
	env, err := CanonicalEnvelope("disarm", "shop-keypad", strings.Repeat("ab", 32), 1766000000)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(k.priv, env)
	if !ed25519.Verify(k.pub, env, sig) {
		t.Fatal("signature does not verify with the public key")
	}
}

func TestInvalidKeyIDRejected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keypair.json")
	if _, err := loadOrCreateKey(path, "bad key id"); err == nil {
		t.Fatal("loadOrCreateKey() error = nil, want invalid key id error")
	}
}
