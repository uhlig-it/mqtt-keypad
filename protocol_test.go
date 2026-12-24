package main

import (
	"crypto/ed25519"
	"strings"
	"testing"
)

func testClientKey(t *testing.T) *signingKey {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	return newSigningKey("shop-keypad", seed)
}

func TestCommandClientChallengeProof(t *testing.T) {
	key := testClientKey(t)
	c := newCommandClient(key)

	id, req, ok := c.start("disarm", "shop")
	if !ok {
		t.Fatal("start() refused a fresh attempt")
	}
	if req.V != EnvelopeVersion || req.RequestID != id || req.KeyID != "shop-keypad" || req.Action != "disarm" {
		t.Fatalf("request = %+v", req)
	}
	// One attempt at a time.
	if _, _, ok := c.start("cmd:0", "shop"); ok {
		t.Fatal("start() accepted a second attempt while one is in flight")
	}

	nonce := strings.Repeat("ab", 32)
	proof, ok := c.handleChallenge(ChallengeMessage{
		V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "disarm", Nonce: nonce, Expires: 1766000000,
	})
	if !ok {
		t.Fatal("handleChallenge() rejected the matching challenge")
	}
	env, err := DecodeBase64URL(proof.Envelope)
	if err != nil {
		t.Fatalf("proof envelope not base64url: %v", err)
	}
	sig, err := DecodeBase64URL(proof.Signature)
	if err != nil {
		t.Fatalf("proof signature not base64url: %v", err)
	}
	if !ed25519.Verify(key.pub, env, sig) {
		t.Fatal("proof signature does not verify")
	}
	parsed, err := ParseEnvelope(env)
	if err != nil {
		t.Fatalf("proof envelope invalid: %v", err)
	}
	if parsed.Action != "disarm" || parsed.KeyID != "shop-keypad" || parsed.Nonce != nonce || parsed.Expires != 1766000000 {
		t.Fatalf("parsed envelope = %+v", parsed)
	}
	if proof.Device != "shop" {
		t.Fatalf("proof device = %q, want shop", proof.Device)
	}

	// A mismatched challenge is ignored.
	for _, bad := range []ChallengeMessage{
		{V: EnvelopeVersion, RequestID: "other", KeyID: "shop-keypad", Action: "disarm", Nonce: nonce, Expires: 1},
		{V: EnvelopeVersion, RequestID: id, KeyID: "other-key", Action: "disarm", Nonce: nonce, Expires: 1},
		{V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "cmd:0", Nonce: nonce, Expires: 1},
		{V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "disarm", Nonce: "short", Expires: 1},
		{V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "disarm", Nonce: nonce, Expires: 0},
	} {
		if _, ok := c.handleChallenge(bad); ok {
			t.Errorf("handleChallenge() accepted %+v", bad)
		}
	}

	// A result for another request does not clear the attempt.
	if _, matched := c.handleResult(CommandResult{V: EnvelopeVersion, RequestID: "other", Result: "ok"}); matched {
		t.Fatal("handleResult() matched another request")
	}
	timing, matched := c.handleResult(CommandResult{
		V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "disarm", Result: "ok", State: "disarmed",
	})
	if !matched || timing.Action != "disarm" || timing.Result != "ok" {
		t.Fatalf("handleResult() = %+v, %v", timing, matched)
	}
	// The attempt is cleared, so a new one can start.
	if _, _, ok := c.start("cmd:0", "shop"); !ok {
		t.Fatal("start() refused after the previous attempt completed")
	}
}

func TestCommandClientUnverifiedChallengeWaitsForVerification(t *testing.T) {
	key := testClientKey(t)
	c := newCommandClient(key)

	id, _, ok := c.startUnverified("disarm", "shop")
	if !ok {
		t.Fatal("startUnverified() refused a fresh attempt")
	}
	ch := ChallengeMessage{
		V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "disarm",
		Nonce: strings.Repeat("cd", 32), Expires: 1766000000,
	}
	if _, ok := c.handleChallenge(ch); ok {
		t.Fatal("handleChallenge() signed before local PIN verification")
	}
	proof, hasProof, pending := c.markVerified(id, 0)
	if !pending || !hasProof {
		t.Fatalf("markVerified() = proof=%v hasProof=%v pending=%v, want proof", proof, hasProof, pending)
	}
	env, err := DecodeBase64URL(proof.Envelope)
	if err != nil {
		t.Fatalf("proof envelope not base64url: %v", err)
	}
	sig, err := DecodeBase64URL(proof.Signature)
	if err != nil {
		t.Fatalf("proof signature not base64url: %v", err)
	}
	if !ed25519.Verify(key.pub, env, sig) {
		t.Fatal("proof signature does not verify")
	}
	// A second challenge for the same attempt is ignored.
	if _, ok := c.handleChallenge(ch); ok {
		t.Fatal("handleChallenge() accepted a duplicate challenge")
	}
	// The verified attempt still completes normally.
	if _, matched := c.handleResult(CommandResult{V: EnvelopeVersion, RequestID: id, Result: "ok"}); !matched {
		t.Fatal("handleResult() did not match the verified attempt")
	}
}

func TestCommandClientUnverifiedChallengeAfterVerification(t *testing.T) {
	key := testClientKey(t)
	c := newCommandClient(key)

	id, _, ok := c.startUnverified("disarm", "shop")
	if !ok {
		t.Fatal("startUnverified() refused a fresh attempt")
	}
	proof, hasProof, pending := c.markVerified(id, 0)
	if !pending || hasProof {
		t.Fatalf("markVerified() before challenge = proof=%v hasProof=%v pending=%v", proof, hasProof, pending)
	}
	proof, ok = c.handleChallenge(ChallengeMessage{
		V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "disarm",
		Nonce: strings.Repeat("ef", 32), Expires: 1766000000,
	})
	if !ok {
		t.Fatal("handleChallenge() did not sign after verification")
	}
	env, err := DecodeBase64URL(proof.Envelope)
	if err != nil {
		t.Fatalf("proof envelope not base64url: %v", err)
	}
	sig, err := DecodeBase64URL(proof.Signature)
	if err != nil {
		t.Fatalf("proof signature not base64url: %v", err)
	}
	if !ed25519.Verify(key.pub, env, sig) {
		t.Fatal("proof signature does not verify")
	}
}

func TestCommandClientCancelAndTimeoutDropUnverifiedAttempt(t *testing.T) {
	key := testClientKey(t)
	c := newCommandClient(key)
	id, _, ok := c.startUnverified("disarm", "shop")
	if !ok {
		t.Fatal("startUnverified() refused a fresh attempt")
	}
	if !c.cancel(id) {
		t.Fatal("cancel() did not clear the pending attempt")
	}
	if _, hasProof, pending := c.markVerified(id, 0); pending || hasProof {
		t.Fatal("markVerified() released a cancelled attempt")
	}
	if _, ok := c.handleChallenge(ChallengeMessage{
		V: EnvelopeVersion, RequestID: id, KeyID: "shop-keypad", Action: "disarm",
		Nonce: strings.Repeat("ab", 32), Expires: 1766000000,
	}); ok {
		t.Fatal("handleChallenge() accepted a challenge for a cancelled attempt")
	}
}

func TestCommandClientTimeout(t *testing.T) {
	key := testClientKey(t)
	c := newCommandClient(key)
	id, _, ok := c.start("disarm", "shop")
	if !ok {
		t.Fatal("start() failed")
	}
	if c.timeout("other") {
		t.Fatal("timeout() cleared another request")
	}
	if !c.timeout(id) {
		t.Fatal("timeout() did not clear the pending request")
	}
	if c.timeout(id) {
		t.Fatal("timeout() cleared an already cleared request")
	}
}
