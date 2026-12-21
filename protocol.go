package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"sync"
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
	requestID string
	action    string
	device    string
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

// start begins one attempt and returns the request to publish.
func (c *commandClient) start(action, device string) (string, ChallengeRequest, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pending != nil {
		return "", ChallengeRequest{}, false
	}
	id, err := newRequestID()
	if err != nil {
		return "", ChallengeRequest{}, false
	}
	c.pending = &pendingRequest{requestID: id, action: action, device: device}
	return id, ChallengeRequest{
		V:         EnvelopeVersion,
		RequestID: id,
		KeyID:     c.key.keyID,
		Action:    action,
	}, true
}

// handleChallenge matches the response to the pending request and signs the
// canonical envelope. A challenge for another request/key/action is ignored.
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
	env, err := CanonicalEnvelope(p.action, c.key.keyID, msg.Nonce, msg.Expires)
	if err != nil {
		return ProofMessage{}, false
	}
	sig := ed25519.Sign(c.key.priv, env)
	return ProofMessage{
		V:         EnvelopeVersion,
		Envelope:  EncodeBase64URL(env),
		Signature: EncodeBase64URL(sig),
		Device:    p.device,
	}, true
}

// handleResult clears the pending attempt when the result belongs to it.
func (c *commandClient) handleResult(msg CommandResult) (action, result string, matched bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := c.pending
	if p == nil || msg.V != EnvelopeVersion {
		return "", "", false
	}
	if msg.RequestID != "" && msg.RequestID != p.requestID {
		return "", "", false
	}
	if msg.KeyID != "" && msg.KeyID != c.key.keyID {
		return "", "", false
	}
	c.pending = nil
	return p.action, msg.Result, true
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
