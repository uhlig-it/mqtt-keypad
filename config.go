package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// config is the reader's runtime configuration. The MQTT credential is read
// from the environment only (systemd's root-readable EnvironmentFile). The
// alarm PIN, if provided for first-run verifier derivation or rotation, is
// read from KEYPAD_PIN and never logged or published.
type config struct {
	MQTTURL      string
	MQTTUser     string
	MQTTPassword string
	ClientID     string

	TopicPrefix string

	// Signed command topics (ADR 0009).
	ChallengeRequestTopic string // reader -> alarm: challenge request
	ChallengeTopic        string // alarm -> reader: nonce and expiry
	ProofTopic            string // reader -> alarm: signed proof
	ResultTopic           string // alarm -> reader: command result

	AvailableTopic  string // reader -> alarm: retained online/offline
	AlarmStateTopic string // alarm -> reader: alarm state (PIN gating and lockout reset)
	EventsTopic     string // reader -> alarm: local audit events (no PIN)
	FeedbackTopic   string // reader -> router: local result feedback (denied/locked)

	Action string // action label for a plain PIN (default disarm)
	Device string // device label carried in the proof (audit only)

	// Signing key and local PIN verification (ADR 0009).
	KeyID          string
	KeyFile        string
	PINFile        string
	PIN            string // optional initial/rotation PIN; never logged
	Lockout        pinLockoutConfig
	AttemptTimeout time.Duration

	Vendor  uint16 // USB vendor id to match, 0 = any
	Product uint16 // USB product id to match, 0 = any

	RetryInterval time.Duration
}

type pinLockoutConfig struct {
	After     int
	Lock      time.Duration
	HardAfter int
	Hard      time.Duration
}

func loadConfig() (config, error) {
	prefix := env("TOPIC_PREFIX", "werkstatt")
	device, err := os.Hostname()
	if err != nil || device == "" {
		device = "mqtt-keypad"
	}

	cfg := config{
		MQTTURL:               env("MQTT_URL", "tcp://localhost:1883"),
		MQTTUser:              os.Getenv("MQTT_USER"),
		MQTTPassword:          os.Getenv("MQTT_PASSWORD"),
		ClientID:              env("MQTT_CLIENT_ID", "mqtt-keypad"),
		TopicPrefix:           prefix,
		ChallengeRequestTopic: env("CHALLENGE_REQUEST_TOPIC", prefix+"/alarm/challenge/request"),
		ChallengeTopic:        env("CHALLENGE_TOPIC", prefix+"/alarm/challenge"),
		ProofTopic:            env("PROOF_TOPIC", prefix+"/alarm/proof"),
		ResultTopic:           env("RESULT_TOPIC", prefix+"/alarm/result"),
		AvailableTopic:        env("KEYPAD_AVAILABLE_TOPIC", prefix+"/keypad/available"),
		AlarmStateTopic:       env("ALARM_STATE_TOPIC", prefix+"/alarm/state"),
		EventsTopic:           env("ALARM_EVENTS_TOPIC", prefix+"/alarm/events"),
		FeedbackTopic:         env("KEYPAD_FEEDBACK_TOPIC", prefix+"/keypad/feedback"),
		Action:                env("KEYPAD_ACTION", "disarm"),
		Device:                env("KEYPAD_DEVICE", device),
		KeyID:                 env("KEYPAD_KEY_ID", "shop-keypad"),
		KeyFile:               env("KEYPAD_KEY_FILE", "/var/lib/mqtt-keypad/keypair.json"),
		PINFile:               env("KEYPAD_PIN_FILE", "/var/lib/mqtt-keypad/pin.json"),
		PIN:                   os.Getenv("KEYPAD_PIN"),
		AttemptTimeout:        10 * time.Second,
		RetryInterval:         3 * time.Second,
		Lockout: pinLockoutConfig{
			After:     3,
			Lock:      60 * time.Second,
			HardAfter: 6,
			Hard:      5 * time.Minute,
		},
	}

	if cfg.MQTTURL == "" {
		return config{}, fmt.Errorf("MQTT_URL must not be empty")
	}
	if cfg.Action == "" {
		return config{}, fmt.Errorf("KEYPAD_ACTION must not be empty")
	}
	if !validKeyID(cfg.KeyID) {
		return config{}, fmt.Errorf("KEYPAD_KEY_ID must match [A-Za-z0-9._-]{1,64}")
	}

	vid, err := parseID("KEYPAD_VID", "062a")
	if err != nil {
		return config{}, err
	}
	pid, err := parseID("KEYPAD_PID", "4101")
	if err != nil {
		return config{}, err
	}
	cfg.Vendor, cfg.Product = vid, pid

	if v := os.Getenv("KEYPAD_RETRY_INTERVAL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return config{}, fmt.Errorf("KEYPAD_RETRY_INTERVAL: %w", err)
		}
		cfg.RetryInterval = d
	}
	if v := os.Getenv("KEYPAD_CHALLENGE_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return config{}, fmt.Errorf("KEYPAD_CHALLENGE_TIMEOUT: %w", err)
		}
		cfg.AttemptTimeout = d
	}
	if cfg.Lockout.After, err = intEnv("KEYPAD_LOCKOUT_AFTER", 3); err != nil {
		return config{}, err
	}
	if cfg.Lockout.Lock, err = durEnv("KEYPAD_LOCKOUT", 60*time.Second); err != nil {
		return config{}, err
	}
	if cfg.Lockout.HardAfter, err = intEnv("KEYPAD_LOCKOUT_HARD_AFTER", 6); err != nil {
		return config{}, err
	}
	if cfg.Lockout.Hard, err = durEnv("KEYPAD_LOCKOUT_HARD", 5*time.Minute); err != nil {
		return config{}, err
	}

	return cfg, nil
}

func env(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

func durEnv(name string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(name)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return d, nil
}

func intEnv(name string, def int) (int, error) {
	v := os.Getenv(name)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s: must be a positive integer", name)
	}
	return n, nil
}

// parseID parses a USB id in hex; "0" disables the match on that field.
func parseID(name, def string) (uint16, error) {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		raw = def
	}
	raw = strings.TrimPrefix(strings.ToLower(raw), "0x")
	n, err := strconv.ParseUint(raw, 16, 16)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", name, err)
	}
	return uint16(n), nil
}
