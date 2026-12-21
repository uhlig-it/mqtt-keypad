package main

import (
	"crypto/ed25519"
	"strings"
	"testing"
)

func TestCanonicalEnvelopeRoundTrip(t *testing.T) {
	nonce := strings.Repeat("ab", 32)
	raw, err := CanonicalEnvelope("disarm", "shop-keypad", nonce, 1766000000)
	if err != nil {
		t.Fatalf("CanonicalEnvelope() error = %v", err)
	}
	want := "shop-alarm-signed-command-v1\naction=disarm\nkey_id=shop-keypad\nnonce=" + nonce + "\nexpires=1766000000\n"
	if string(raw) != want {
		t.Fatalf("canonical envelope = %q, want %q", raw, want)
	}
	env, err := ParseEnvelope(raw)
	if err != nil {
		t.Fatalf("ParseEnvelope() error = %v", err)
	}
	if env.Action != "disarm" || env.KeyID != "shop-keypad" || env.Nonce != nonce || env.Expires != 1766000000 {
		t.Fatalf("parsed envelope = %+v", env)
	}
}

func FuzzParseEnvelope(f *testing.F) {
	nonce := strings.Repeat("ab", 32)
	good, _ := CanonicalEnvelope("disarm", "shop-keypad", nonce, 1766000000)
	f.Add(good)
	f.Add([]byte("shop-alarm-signed-command-v1\n"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		env, err := ParseEnvelope(raw)
		if err != nil {
			return
		}
		canon, err := CanonicalEnvelope(env.Action, env.KeyID, env.Nonce, env.Expires)
		if err != nil {
			t.Fatalf("parsed envelope does not canonicalize: %v", err)
		}
		if string(canon) != string(raw) {
			t.Fatalf("ParseEnvelope accepted non-canonical bytes: %q", raw)
		}
	})
}

func TestParseEnvelopeRejectsNonCanonical(t *testing.T) {
	nonce := strings.Repeat("ab", 32)
	good, _ := CanonicalEnvelope("disarm", "shop-keypad", nonce, 1766000000)
	bad := [][]byte{
		[]byte(strings.Replace(string(good), "expires=1766000000", "expires=01766000000", 1)),
		[]byte(strings.Replace(string(good), "disarm", "disarm\nextra=1", 1)),
		[]byte(strings.TrimSuffix(string(good), "\n")),
	}
	for i, raw := range bad {
		if _, err := ParseEnvelope(raw); err == nil {
			t.Errorf("case %d: ParseEnvelope() error = nil, want error", i)
		}
	}
}

// The same fixed vector is asserted in shop-alarm's signed_test.go; it pins
// the canonical envelope and Ed25519 signature across the two repositories.
func TestEnvelopeSharedVector(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	nonce := strings.Repeat("ab", 32)
	env, err := CanonicalEnvelope("disarm", "shop-keypad", nonce, 1766000000)
	if err != nil {
		t.Fatalf("CanonicalEnvelope() error = %v", err)
	}
	got := EncodeBase64URL(ed25519.Sign(priv, env))
	const want = "oF-NZZqQ4TGAXyaq6tBV9TZqVz7BdF48gLVpbhaMHjgSyhs4pjDH_HwibtZ_J74Jy2sK3VH0Ao9ArNsE6_E5DQ"
	if got != want {
		t.Fatalf("signature = %s, want %s", got, want)
	}
}
