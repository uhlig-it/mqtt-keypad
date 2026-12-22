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
	defer l.mu.Unlock()
	l.dev = d
	l.token++
	if d != nil {
		_ = d.writeLED(false)
	}
}

// Detach stops animations and forgets the device.
func (l *led) Detach() {
	l.mu.Lock()
	defer l.mu.Unlock()
	d := l.dev
	l.dev = nil
	l.token++
	if d != nil {
		_ = d.writeLED(false)
	}
}

// Off cancels any animation and turns the LED off.
func (l *led) Off() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.token++
	if l.dev != nil {
		_ = l.dev.writeLED(false)
	}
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
			on = !on
			if !l.set(token, on) {
				return
			}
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
			if !l.set(token, i%2 == 0) {
				return
			}
			time.Sleep(interval)
		}
		l.set(token, false)
	}()
}

// Solid holds the LED on for d, then turns it off.
func (l *led) Solid(d time.Duration) {
	_, token := l.begin()
	if !l.set(token, true) {
		return
	}
	go func() {
		time.Sleep(d)
		l.set(token, false)
	}()
}

func (l *led) begin() (*inputDevice, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.token++
	return l.dev, l.token
}

// set writes the LED for an animation only while it is still the current one.
// The token check and the write happen under l.mu, so a cancel (Off, Attach,
// Detach or another animation) cannot be overtaken by a late write.
func (l *led) set(token int, on bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.dev == nil || l.token != token {
		return false
	}
	_ = l.dev.writeLED(on)
	return true
}
