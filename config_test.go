package main

import "testing"

func TestFeedbackTopicDefaultsToPrefix(t *testing.T) {
	t.Setenv("TOPIC_PREFIX", "home")
	t.Setenv("KEYPAD_FEEDBACK_TOPIC", "")

	cfg, err := loadConfig()

	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}

	if cfg.FeedbackTopic != "home/keypad/feedback" {
		t.Fatalf("FeedbackTopic = %q, want %q", cfg.FeedbackTopic, "home/keypad/feedback")
	}
}

func TestFeedbackTopicCanBeOverridden(t *testing.T) {
	t.Setenv("KEYPAD_FEEDBACK_TOPIC", "custom/feedback")

	cfg, err := loadConfig()

	if err != nil {
		t.Fatalf("loadConfig() error = %v", err)
	}

	if cfg.FeedbackTopic != "custom/feedback" {
		t.Fatalf("FeedbackTopic = %q, want %q", cfg.FeedbackTopic, "custom/feedback")
	}
}
