//go:build linux

package main

import (
	"encoding/json"
	"log/slog"
	"strconv"
	"sync"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// reader wires the keypad, the input state machine, local PIN verification,
// the signing key and MQTT together. The PIN never reaches MQTT: only a signed
// proof over a single-use challenge leaves the process.
type reader struct {
	cfg      config
	log      *slog.Logger
	client   mqtt.Client
	input    keypadInput
	pin      *pinVerifier
	lockout  *pinLockout
	key      *signingKey
	commands *commandClient

	mu           sync.Mutex
	alarmState   string
	timeoutTimer *time.Timer
}

func newReader(cfg config, key *signingKey, pin *pinVerifier) *reader {
	lockout := newPINLockout(cfg.Lockout.After, cfg.Lockout.Lock, cfg.Lockout.HardAfter, cfg.Lockout.Hard)
	return &reader{
		cfg:      cfg,
		log:      slog.Default().With("component", "reader"),
		pin:      pin,
		lockout:  lockout,
		key:      key,
		commands: newCommandClient(key),
	}
}

// startMQTT connects to the broker. A failed first connect is not fatal:
// paho retries in the background and the device loop keeps discovering the
// keypad meanwhile.
func (r *reader) startMQTT() {
	// A clean session on purpose: the reader only needs live messages, so a
	// persistent session would replay stale result messages for attempts it
	// already missed.
	opts := mqtt.NewClientOptions().
		AddBroker(r.cfg.MQTTURL).
		SetClientID(r.cfg.ClientID).
		SetCleanSession(true).
		SetAutoReconnect(true).
		SetConnectRetry(true).
		SetConnectRetryInterval(5*time.Second).
		SetWill(r.cfg.AvailableTopic, "offline", 1, true)
	if r.cfg.MQTTUser != "" {
		opts.SetUsername(r.cfg.MQTTUser)
		opts.SetPassword(r.cfg.MQTTPassword)
	}
	opts.SetOnConnectHandler(func(c mqtt.Client) {
		r.log.Info("connected to MQTT", "broker", r.cfg.MQTTURL)
		// Retained online first, then subscribe for challenges, results and the
		// alarm state. The will already covers a dead reader with retained
		// "offline".
		c.Publish(r.cfg.AvailableTopic, 1, true, "online")
		for _, sub := range []struct {
			topic   string
			qos     byte
			handler mqtt.MessageHandler
		}{
			{r.cfg.ChallengeTopic, 1, r.onChallenge},
			{r.cfg.ResultTopic, 1, r.onResult},
			{r.cfg.AlarmStateTopic, 0, r.onAlarmState},
		} {
			tok := c.Subscribe(sub.topic, sub.qos, sub.handler)
			go func(topic string, tok mqtt.Token) {
				tok.Wait()
				if tok.Error() != nil {
					r.log.Error("subscribe failed", "topic", topic, "error", tok.Error())
				}
			}(sub.topic, tok)
		}
	})

	r.client = mqtt.NewClient(opts)
	if tok := r.client.Connect(); tok.Wait() && tok.Error() != nil {
		r.log.Warn("initial MQTT connect failed; retrying", "error", tok.Error())
	}
}

// runDeviceLoop discovers, grabs and reads the keypad forever. A vanished
// device (unplug, receiver re-enumeration) is retried every RetryInterval.
func (r *reader) runDeviceLoop() {
	for {
		dev, err := openKeypad(r.cfg.Vendor, r.cfg.Product)
		if err != nil {
			r.log.Warn("keypad not found; retrying", "error", err, "retry", r.cfg.RetryInterval)
			time.Sleep(r.cfg.RetryInterval)
			continue
		}
		r.log.Info("keypad grabbed", "path", dev.Path(), "name", dev.Name())

		err = dev.readLoop(r.onKey)

		_ = dev.Close()
		r.log.Warn("keypad read ended; retrying", "error", err, "retry", r.cfg.RetryInterval)
		time.Sleep(r.cfg.RetryInterval)
	}
}

// onKey handles a single evdev event. Only key presses matter; releases and
// auto-repeat (value 0 and 2) are ignored so held keys cannot flood the buffer.
func (r *reader) onKey(ev event) {
	if ev.Type != evKey || ev.Value != 1 {
		return
	}
	action, value := mapKey(ev.Code)
	pin, command, submit := r.input.handle(action, value)
	if !submit {
		return
	}
	if command != "" {
		// Arm and channel commands need no PIN; the alarm still enforces its
		// policy on the signed action (ADR 0006, ADR 0009).
		r.request(command)
		return
	}
	if pin != "" {
		r.submitPIN(pin)
	}
}

// submitPIN starts the challenge request and verifies the PIN in the
// background. The challenge is requested concurrently with Argon2id so the
// network round trip is hidden; no proof is signed until verification
// succeeds. While the alarm is disarmed (or its state is not known yet) the
// PIN is not compared, so the keypad is not a PIN oracle while the shop is
// open.
func (r *reader) submitPIN(pin string) {
	r.mu.Lock()
	state := r.alarmState
	locked := r.lockout.locked()
	r.mu.Unlock()
	if state == "" || state == "disarmed" {
		return
	}
	if locked {
		r.mu.Lock()
		failures := r.lockout.failures
		r.mu.Unlock()
		r.publishLocalEvent("locked", state, failures)
		return
	}
	started := time.Now()
	reqID, req, ok := r.commands.startUnverified(r.cfg.Action, r.cfg.Device)
	if !ok {
		return
	}
	r.publishRaw(r.cfg.FeedbackTopic, []byte("verifying"))
	r.publishJSON(r.cfg.ChallengeRequestTopic, req)
	r.armTimeout(reqID, r.cfg.Action, started)
	go r.verifyPIN(reqID, pin, state, started)
}

func (r *reader) verifyPIN(reqID, pin, state string, started time.Time) {
	verifyStart := time.Now()
	ok := r.pin.verify(pin)
	verifyDur := time.Since(verifyStart)
	if !ok {
		r.commands.cancel(reqID)
		r.mu.Lock()
		lockedNow := r.lockout.fail()
		failures := r.lockout.failures
		r.mu.Unlock()
		result := "denied"
		if lockedNow {
			result = "locked"
		}
		r.publishLocalEvent(result, state, failures)
		r.log.Info("pin attempt", "result", result, "state", state, "failures", failures,
			"verify_ms", verifyDur.Milliseconds(), "total_ms", time.Since(started).Milliseconds())
		return
	}
	r.mu.Lock()
	r.lockout.reset()
	r.mu.Unlock()
	proof, hasProof, pending := r.commands.markVerified(reqID, verifyDur)
	if !pending {
		r.log.Warn("pin verified after attempt ended", "action", r.cfg.Action,
			"verify_ms", verifyDur.Milliseconds(), "total_ms", time.Since(started).Milliseconds())
		return
	}
	if hasProof {
		r.publishJSON(r.cfg.ProofTopic, proof)
	}
}

// request starts one challenge/proof attempt and publishes the challenge
// request. A new attempt while one is in flight is refused locally.
func (r *reader) request(action string) {
	started := time.Now()
	reqID, req, ok := r.commands.start(action, r.cfg.Device)
	if !ok {
		return
	}
	r.publishJSON(r.cfg.ChallengeRequestTopic, req)
	r.armTimeout(reqID, action, started)
}

func (r *reader) armTimeout(reqID, action string, started time.Time) {
	r.mu.Lock()
	if r.timeoutTimer != nil {
		r.timeoutTimer.Stop()
	}
	r.timeoutTimer = time.AfterFunc(r.cfg.AttemptTimeout, func() {
		if r.commands.timeout(reqID) {
			r.log.Warn("attempt timed out", "action", action, "elapsed_ms", time.Since(started).Milliseconds())
		}
	})
	r.mu.Unlock()
}

func (r *reader) publishJSON(topic string, v any) {
	payload, err := json.Marshal(v)
	if err != nil {
		r.log.Error("message marshal failed", "error", err)
		return
	}
	r.publishRaw(topic, payload)
}

// publishLocalEvent records a PIN failure in the alarm audit stream without
// publishing the PIN. The event has the same shape as shop-alarm's audit
// events so the existing keypad notifications keep working. It also publishes
// the bare result to the feedback topic for the router/blink(1) pattern.
func (r *reader) publishLocalEvent(result, state string, failures int) {
	rec := map[string]any{
		"ts":    time.Now().Format(time.RFC3339),
		"type":  "keypad",
		"state": state,
		"details": map[string]string{
			"result":   result,
			"failures": strconv.Itoa(failures),
			"key_id":   r.cfg.KeyID,
			"device":   r.cfg.Device,
		},
	}
	payload, err := json.Marshal(rec)
	if err != nil {
		r.log.Error("event marshal failed", "error", err)
		return
	}
	r.publishRaw(r.cfg.EventsTopic, payload)
	r.publishRaw(r.cfg.FeedbackTopic, []byte(result))
}

func (r *reader) publishRaw(topic string, payload []byte) {
	tok := r.client.Publish(topic, 1, false, payload)
	go func() {
		tok.Wait()
		if tok.Error() != nil {
			// Never include the payload in the log.
			r.log.Error("publish failed", "topic", topic, "error", tok.Error())
		}
	}()
}

// onChallenge signs the challenge for the pending attempt and publishes the
// proof. Challenges for another request, key or action are ignored.
func (r *reader) onChallenge(_ mqtt.Client, msg mqtt.Message) {
	var ch ChallengeMessage
	if err := json.Unmarshal(msg.Payload(), &ch); err != nil {
		r.log.Warn("unparsable challenge", "error", err)
		return
	}
	proof, ok := r.commands.handleChallenge(ch)
	if !ok {
		return
	}
	r.publishJSON(r.cfg.ProofTopic, proof)
}

// onResult tracks the alarm state carried by the result message and logs the
// per-stage timing breakdown (no PIN or key material).
func (r *reader) onResult(_ mqtt.Client, msg mqtt.Message) {
	var res CommandResult
	if err := json.Unmarshal(msg.Payload(), &res); err != nil {
		r.log.Warn("unparsable command result", "error", err)
		return
	}
	timing, matched := r.commands.handleResult(res)
	if !matched {
		return
	}
	r.mu.Lock()
	if r.timeoutTimer != nil {
		r.timeoutTimer.Stop()
		r.timeoutTimer = nil
	}
	if res.State != "" {
		r.alarmState = res.State
		if res.State == "disarmed" {
			r.lockout.reset()
		}
	}
	r.mu.Unlock()
	r.log.Info("attempt result",
		"action", timing.Action,
		"result", timing.Result,
		"state", res.State,
		"verify_ms", timing.VerifyDur.Milliseconds(),
		"challenge_ms", msBetween(timing.Started, timing.ChallengeAt),
		"result_ms", msBetween(timing.ProofAt, timing.ResultAt),
		"total_ms", msBetween(timing.Started, timing.ResultAt),
	)
}

func msBetween(start, end time.Time) int64 {
	if start.IsZero() || end.IsZero() {
		return -1
	}
	return end.Sub(start).Milliseconds()
}

// onAlarmState tracks the retained alarm state. A disarm from any front end
// clears the local lockout.
func (r *reader) onAlarmState(_ mqtt.Client, msg mqtt.Message) {
	state := string(msg.Payload())
	r.mu.Lock()
	r.alarmState = state
	if state == "disarmed" {
		r.lockout.reset()
	}
	r.mu.Unlock()
}
