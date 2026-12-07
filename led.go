//go:build linux

package main

import (
	"sync"
	"time"
)

// led drives the keypad's NumLock LED. It is best-effort: every write error is
// ignored and a missing device simply turns animations into no-ops. A token
// cancels the previous animation when a new one starts.
type led struct {
	mu    sync.Mutex
	dev   *inputDevice
	token int
}

func newLED() *led { return &led{} }

// Attach points the LED at a freshly grabbed device and turns it off.
func (l *led) Attach(d *inputDevice) {
	l.mu.Lock()
	l.dev = d
	l.token++
	l.mu.Unlock()
	_ = d.writeLED(false)
}

// Detach stops animations and forgets the device.
func (l *led) Detach() {
	l.mu.Lock()
	d := l.dev
	l.dev = nil
	l.token++
	l.mu.Unlock()
	_ = d.writeLED(false)
}

// Off cancels any animation and turns the LED off.
func (l *led) Off() {
	l.mu.Lock()
	d := l.dev
	l.token++
	l.mu.Unlock()
	_ = d.writeLED(false)
}

// Blink toggles the LED every interval until another command replaces it.
func (l *led) Blink(interval time.Duration) {
	d, token := l.begin()
	if d == nil {
		return
	}
	go func() {
		on := false
		for {
			if !l.current(token) {
				return
			}
			on = !on
			_ = d.writeLED(on)
			time.Sleep(interval)
		}
	}()
}

// Pulse toggles count times, then leaves the LED off. Used for denial,
// lockout and invalid feedback.
func (l *led) Pulse(count int, interval time.Duration) {
	d, token := l.begin()
	if d == nil {
		return
	}
	go func() {
		for i := 0; i < count; i++ {
			if !l.current(token) {
				return
			}
			_ = d.writeLED(i%2 == 0)
			time.Sleep(interval)
		}
		if l.current(token) {
			_ = d.writeLED(false)
		}
	}()
}

// Solid holds the LED on for d, then turns it off.
func (l *led) Solid(d time.Duration) {
	dev, token := l.begin()
	if dev == nil {
		return
	}
	_ = dev.writeLED(true)
	go func() {
		time.Sleep(d)
		if l.current(token) {
			_ = dev.writeLED(false)
		}
	}()
}

func (l *led) begin() (*inputDevice, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.token++
	return l.dev, l.token
}

func (l *led) current(token int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.dev != nil && l.token == token
}
