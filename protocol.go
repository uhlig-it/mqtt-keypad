package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"
)

// Wire messages for ADR 0009. JSON is transport only; the signature is over
// the canonical envelope bytes.

type ChallengeRequest struct {
	V         int    `json:"v"`
	RequestID string `json:"request_id"`
	KeyID     string `json:"key_id"`
	Action    string `json:"action"`
}

type ChallengeMessage struct {
	V         int    `json:"v"`
	RequestID string `json:"request_id,omitempty"`
	KeyID     string `json:"key_id,omitempty"`
	Action    string `json:"action,omitempty"`
	Nonce     string `json:"nonce,omitempty"`
	Expires   int64  `json:"expires,omitempty"`
}

type ProofMessage struct {
	V         int    `json:"v"`
	Envelope  string `json:"envelope"`
	Signature string `json:"signature"`
	Device    string `json:"device,omitempty"`
}

type CommandResult struct {
	V         int    `json:"v"`
	RequestID string `json:"request_id,omitempty"`
	KeyID     string `json:"key_id,omitempty"`
	Action    string `json:"action,omitempty"`
	Result    string `json:"result"`
	State     string `json:"state,omitempty"`
}

type pendingRequest struct {
	requestID   string
	action      string
	device      string
	started     time.Time
	verified    bool
	challenge   *ChallengeMessage
	challengeAt time.Time
	verifiedAt  time.Time
	verifyDur   time.Duration
	proofAt     time.Time
}

// attemptTiming is the non-secret timing breakdown of one attempt. It is used
// for the per-stage logs; it never carries the PIN.
type attemptTiming struct {
	Action      string
	Result      string
	Started     time.Time
	ChallengeAt time.Time
	VerifiedAt  time.Time
	VerifyDur   time.Duration
	ProofAt     time.Time
	ResultAt    time.Time
}

// commandClient tracks the one in-flight challenge/proof attempt. The keypad
// serialises attempts: a new key press while one is in flight is refused
// locally instead of racing the challenge registry.
type commandClient struct {
	key *signingKey

	mu      sync.Mutex
	pending *pendingRequest
}

func newCommandClient(key *signingKey) *commandClient {
	return &commandClient{key: key}
}

// start begins one attempt that is already authorized (arm and channel
// commands need no PIN) and returns the request to publish.
func (c *commandClient) start(action, device string) (string, ChallengeRequest, bool) {
	return c.startRequest(action, device, true)
}

// startUnverified begins a PIN-gated attempt. The challenge may be requested
// immediately, but no proof is signed until markVerified is called after the
// local PIN check succeeds.
func (c *commandClient) startUnverified(action, device string) (string, ChallengeRequest, bool) {
	return c.startRequest(action, device, false)
}

func (c *commandClient) startRequest(action, device string, verified bool) (string, ChallengeRequest, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending != nil {
		return "", ChallengeRequest{}, false
	}
	id, err := newRequestID()
	if err != nil {
		return "", ChallengeRequest{}, false
	}
	c.pending = &pendingRequest{
		requestID: id, action: action, device: device, started: time.Now(), verified: verified,
	}
	return id, ChallengeRequest{
		V:         EnvelopeVersion,
		RequestID: id,
		KeyID:     c.key.keyID,
		Action:    action,
	}, true
}

// handleChallenge matches the response to the pending request. For a verified
// attempt it signs the canonical envelope immediately; for a PIN-gated attempt
// it stores the challenge and returns no proof until markVerified runs.
func (c *commandClient) handleChallenge(msg ChallengeMessage) (ProofMessage, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pending
	if p == nil || msg.V != EnvelopeVersion || msg.RequestID != p.requestID ||
		msg.KeyID != c.key.keyID || msg.Action != p.action {
		return ProofMessage{}, false
	}
	if !validNonce(msg.Nonce) || msg.Expires <= 0 {
		return ProofMessage{}, false
	}
	if p.challenge != nil || !p.proofAt.IsZero() {
		return ProofMessage{}, false
	}
	ch := msg
	p.challenge = &ch
	p.challengeAt = time.Now()
	if !p.verified {
		return ProofMessage{}, false
	}
	return c.signLocked(p)
}

func (c *commandClient) signLocked(p *pendingRequest) (ProofMessage, bool) {
	if p.challenge == nil {
		return ProofMessage{}, false
	}
	env, err := CanonicalEnvelope(p.action, c.key.keyID, p.challenge.Nonce, p.challenge.Expires)
	if err != nil {
		return ProofMessage{}, false
	}
	sig := ed25519.Sign(c.key.priv, env)
	p.proofAt = time.Now()
	return ProofMessage{
		V:         EnvelopeVersion,
		Envelope:  EncodeBase64URL(env),
		Signature: EncodeBase64URL(sig),
		Device:    p.device,
	}, true
}

// markVerified releases a PIN-gated attempt after local verification. It
// returns (proof, hasProof, pending): when the challenge has already arrived
// the proof is ready to publish; otherwise onChallenge signs it when it lands.
// pending is false when the attempt was cancelled or timed out meanwhile.
func (c *commandClient) markVerified(requestID string, verifyDur time.Duration) (ProofMessage, bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pending
	if p == nil || p.requestID != requestID {
		return ProofMessage{}, false, false
	}
	p.verified = true
	p.verifiedAt = time.Now()
	p.verifyDur = verifyDur
	if p.challenge == nil {
		return ProofMessage{}, false, true
	}
	proof, ok := c.signLocked(p)
	return proof, ok, true
}

// cancel clears the pending attempt (for example after a wrong PIN) so a late
// challenge cannot be signed.
func (c *commandClient) cancel(requestID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil || c.pending.requestID != requestID {
		return false
	}
	c.pending = nil
	return true
}

// handleResult clears the pending attempt when the result belongs to it and
// returns the non-secret timing breakdown.
func (c *commandClient) handleResult(msg CommandResult) (attemptTiming, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pending
	if p == nil || msg.V != EnvelopeVersion {
		return attemptTiming{}, false
	}
	if msg.RequestID != "" && msg.RequestID != p.requestID {
		return attemptTiming{}, false
	}
	if msg.KeyID != "" && msg.KeyID != c.key.keyID {
		return attemptTiming{}, false
	}
	c.pending = nil
	return attemptTiming{
		Action:      p.action,
		Result:      msg.Result,
		Started:     p.started,
		ChallengeAt: p.challengeAt,
		VerifiedAt:  p.verifiedAt,
		VerifyDur:   p.verifyDur,
		ProofAt:     p.proofAt,
		ResultAt:    time.Now(),
	}, true
}

// timeout clears the pending attempt if it is still the given request.
func (c *commandClient) timeout(requestID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending == nil || c.pending.requestID != requestID {
		return false
	}
	c.pending = nil
	return true
}

func newRequestID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}
