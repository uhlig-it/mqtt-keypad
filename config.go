package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// config is the reader's runtime configuration. The MQTT credential is read
// from the environment only (systemd's root-readable EnvironmentFile); the
// reader never holds the alarm PIN.
type config struct {
	MQTTURL      string
	MQTTUser     string
	MQTTPassword string
	ClientID     string

	TopicPrefix     string
	InputTopic      string // reader -> opus: completed attempt
	ResultTopic     string // opus -> reader: attempt result
	AvailableTopic  string // reader -> opus: retained online/offline
	AlarmStateTopic string // opus -> reader: alarm state (LED)

	Action string // mandatory action field; the reader labels it, never interprets it
	Device string // device label carried in the attempt

	Vendor  uint16 // USB vendor id to match, 0 = any
	Product uint16 // USB product id to match, 0 = any

	RetryInterval time.Duration
}

func loadConfig() (config, error) {
	prefix := env("TOPIC_PREFIX", "werkstatt")
	device, err := os.Hostname()
	if err != nil || device == "" {
		device = "mqtt-keypad"
	}

	cfg := config{
		MQTTURL:         env("MQTT_URL", "tcp://localhost:1883"),
		MQTTUser:        os.Getenv("MQTT_USER"),
		MQTTPassword:    os.Getenv("MQTT_PASSWORD"),
		ClientID:        env("MQTT_CLIENT_ID", "mqtt-keypad"),
		TopicPrefix:     prefix,
		InputTopic:      env("KEYPAD_TOPIC", prefix+"/keypad/input"),
		ResultTopic:     env("KEYPAD_RESULT_TOPIC", prefix+"/keypad/result"),
		AvailableTopic:  env("KEYPAD_AVAILABLE_TOPIC", prefix+"/keypad/available"),
		AlarmStateTopic: env("ALARM_STATE_TOPIC", prefix+"/alarm/state"),
		Action:          env("KEYPAD_ACTION", "disarm"),
		Device:          env("KEYPAD_DEVICE", device),
		RetryInterval:   3 * time.Second,
	}

	if cfg.MQTTURL == "" {
		return config{}, fmt.Errorf("MQTT_URL must not be empty")
	}
	if cfg.Action == "" {
		return config{}, fmt.Errorf("KEYPAD_ACTION must not be empty")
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

	return cfg, nil
}

func env(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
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
