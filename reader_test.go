//go:build linux

package main

import (
	"encoding/json"
	"log/slog"
	"sync"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

type publishedMessage struct {
	topic   string
	payload []byte
}

// fakeClient embeds mqtt.Client so only Publish has to be implemented for the
// reader paths under test.
type fakeClient struct {
	mqtt.Client
	mu   sync.Mutex
	pubs []publishedMessage
}

func (f *fakeClient) Publish(topic string, _ byte, _ bool, payload any) mqtt.Token {
	var b []byte

	switch v := payload.(type) {
	case []byte:
		b = append([]byte(nil), v...)
	case string:
		b = []byte(v)
	default:
		b, _ = json.Marshal(v)
	}

	f.mu.Lock()
	f.pubs = append(f.pubs, publishedMessage{topic: topic, payload: b})
	f.mu.Unlock()

	return fakeToken{}
}

type fakeToken struct{}

func (fakeToken) Wait() bool                     { return true }
func (fakeToken) WaitTimeout(time.Duration) bool { return true }
func (fakeToken) Done() <-chan struct{}          { ch := make(chan struct{}); close(ch); return ch }
func (fakeToken) Error() error                   { return nil }

func TestPublishLocalEventPublishesAuditAndFeedback(t *testing.T) {
	fc := &fakeClient{}
	r := &reader{
		cfg: config{
			EventsTopic:   "werkstatt/alarm/events",
			FeedbackTopic: "werkstatt/keypad/feedback",
			KeyID:         "shop-keypad",
			Device:        "shop",
		},
		log:    slog.Default(),
		client: fc,
	}

	r.publishLocalEvent("denied", "armed_away", 1)

	if len(fc.pubs) != 2 {
		t.Fatalf("publishLocalEvent published %d messages, want 2", len(fc.pubs))
	}

	if fc.pubs[0].topic != "werkstatt/alarm/events" {
		t.Fatalf("first topic = %q, want %q", fc.pubs[0].topic, "werkstatt/alarm/events")
	}

	var event struct {
		Type    string            `json:"type"`
		State   string            `json:"state"`
		Details map[string]string `json:"details"`
	}

	err := json.Unmarshal(fc.pubs[0].payload, &event)

	if err != nil {
		t.Fatalf("audit event is not valid JSON: %v", err)
	}

	if event.Type != "keypad" || event.State != "armed_away" || event.Details["result"] != "denied" {
		t.Fatalf("audit event = %+v, want keypad/armed_away/denied", event)
	}

	if fc.pubs[1].topic != "werkstatt/keypad/feedback" {
		t.Fatalf("second topic = %q, want %q", fc.pubs[1].topic, "werkstatt/keypad/feedback")
	}

	if string(fc.pubs[1].payload) != "denied" {
		t.Fatalf("feedback payload = %q, want %q", fc.pubs[1].payload, "denied")
	}
}

func waitForPublish(t *testing.T, fc *fakeClient, topic, payload string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		fc.mu.Lock()
		for _, p := range fc.pubs {
			if p.topic == topic && (payload == "" || string(p.payload) == payload) {
				fc.mu.Unlock()
				return
			}
		}
		fc.mu.Unlock()
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("no publish on %s with payload %q", topic, payload)
}

func TestSubmitPINOverlapsChallengeAndVerification(t *testing.T) {
	key := testClientKey(t)
	pin, err := deriveArgon2PIN("123456", 1, 64, 1)
	if err != nil {
		t.Fatalf("deriveArgon2PIN() error = %v", err)
	}
	fc := &fakeClient{}
	cfg := config{
		Action:                "disarm",
		Device:                "shop",
		FeedbackTopic:         "werkstatt/keypad/feedback",
		ChallengeRequestTopic: "werkstatt/alarm/challenge/request",
		ProofTopic:            "werkstatt/alarm/proof",
		ResultTopic:           "werkstatt/alarm/result",
		EventsTopic:           "werkstatt/alarm/events",
		AttemptTimeout:        time.Second,
		Lockout: pinLockoutConfig{
			After: 3, Lock: time.Minute, HardAfter: 6, Hard: 5 * time.Minute,
		},
	}
	r := newReader(cfg, key, pin)
	r.client = fc
	r.log = slog.Default()
	r.alarmState = "armed_away"

	r.submitPIN("123456")
	waitForPublish(t, fc, "werkstatt/keypad/feedback", "verifying")

	var req ChallengeRequest
	fc.mu.Lock()
	for _, p := range fc.pubs {
		if p.topic == "werkstatt/alarm/challenge/request" {
			if err := json.Unmarshal(p.payload, &req); err != nil {
				fc.mu.Unlock()
				t.Fatalf("challenge request invalid: %v", err)
			}
		}
	}
	fc.mu.Unlock()
	if req.RequestID == "" {
		t.Fatal("submitPIN did not request a challenge")
	}

	r.onChallenge(nil, fakeMQTTMessage{payload: mustJSON(t, ChallengeMessage{
		V: EnvelopeVersion, RequestID: req.RequestID, KeyID: key.keyID, Action: "disarm",
		Nonce: "abababababababababababababababababababababababababababababababab", Expires: 1766000000,
	})})
	waitForPublish(t, fc, "werkstatt/alarm/proof", "")
}

func TestSubmitPINWrongPINPublishesDenied(t *testing.T) {
	key := testClientKey(t)
	pin, err := deriveArgon2PIN("123456", 1, 64, 1)
	if err != nil {
		t.Fatalf("deriveArgon2PIN() error = %v", err)
	}
	fc := &fakeClient{}
	cfg := config{
		Action:                "disarm",
		Device:                "shop",
		FeedbackTopic:         "werkstatt/keypad/feedback",
		ChallengeRequestTopic: "werkstatt/alarm/challenge/request",
		ProofTopic:            "werkstatt/alarm/proof",
		ResultTopic:           "werkstatt/alarm/result",
		EventsTopic:           "werkstatt/alarm/events",
		AttemptTimeout:        time.Second,
		Lockout: pinLockoutConfig{
			After: 3, Lock: time.Minute, HardAfter: 6, Hard: 5 * time.Minute,
		},
	}
	r := newReader(cfg, key, pin)
	r.client = fc
	r.log = slog.Default()
	r.alarmState = "armed_away"

	r.submitPIN("000000")
	waitForPublish(t, fc, "werkstatt/keypad/feedback", "denied")
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}
	return b
}

type fakeMQTTMessage struct{ payload []byte }

func (m fakeMQTTMessage) Duplicate() bool   { return false }
func (m fakeMQTTMessage) Qos() byte         { return 0 }
func (m fakeMQTTMessage) Retained() bool    { return false }
func (m fakeMQTTMessage) Topic() string     { return "" }
func (m fakeMQTTMessage) MessageID() uint16 { return 0 }
func (m fakeMQTTMessage) Payload() []byte   { return m.payload }
func (m fakeMQTTMessage) Ack()              {}
