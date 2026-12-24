//go:build linux

// mqtt-keypad reads a USB numeric keypad directly with evdev, verifies the
// alarm PIN locally, signs a disarm/arm/channel command over a single-use
// challenge and publishes the proof to opus. See ADR 0009 in
// github.com/uhlig-it/infrastructure.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
)

var version = "0.5.0"

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
	showPubKey := flag.Bool("pubkey", false, "print the key_id=<public key> enrollment line and exit")
	verbose := flag.Bool("verbose", false, "enable debug logging")
	flag.Parse()

	if *showVersion {
		fmt.Printf("v%s\n", version)
		return
	}

	cfg, err := loadConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	key, err := loadOrCreateKey(cfg.KeyFile, cfg.KeyID)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if *showPubKey {
		fmt.Println(key.enrollmentLine())
		return
	}
	pin, err := loadOrCreatePIN(cfg.PINFile, cfg.PIN)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	r := newReader(cfg, key, pin)
	r.startMQTT()

	slog.Info("mqtt-keypad started",
		"version", version,
		"key_id", cfg.KeyID,
		"signer_key", key.enrollmentLine(),
		"challenge_request_topic", cfg.ChallengeRequestTopic,
		"proof_topic", cfg.ProofTopic,
		"device", cfg.Device,
		"action", cfg.Action,
	)
	r.runDeviceLoop() // never returns
}
