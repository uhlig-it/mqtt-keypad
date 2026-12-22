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
