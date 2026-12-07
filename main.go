//go:build linux

// mqtt-keypad reads a USB numeric keypad directly with evdev, keeps the
// buffered digits in memory, and publishes one completed attempt to opus on
// Enter. It deliberately does not hold or check the alarm PIN; see ADR 0003 in
// github.com/uhlig-it/infrastructure.
package main

import (
	"flag"
	"fmt"
	"log/slog"
	"os"
)

var version = "0.1.0"

func main() {
	showVersion := flag.Bool("version", false, "print the version and exit")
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

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	r := newReader(cfg)
	r.startMQTT()

	slog.Info("mqtt-keypad started",
		"version", version,
		"input_topic", cfg.InputTopic,
		"result_topic", cfg.ResultTopic,
		"device", cfg.Device,
		"action", cfg.Action,
	)
	r.runDeviceLoop() // never returns
}
