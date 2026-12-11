//go:build linux

package main

import (
	"encoding/json"
	"log/slog"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"
)

// reader wires the keypad, the input state machine and MQTT together. It
// never holds or logs the configured alarm PIN: it only forwards completed
// attempts and command labels.
type reader struct {
	cfg    config
	log    *slog.Logger
	client mqtt.Client
	input  keypadInput
	led    *led
}

func newReader(cfg config) *reader {
	return &reader{
		cfg: cfg,
		log: slog.Default().With("component", "reader"),
		led: newLED(),
	}
}

// startMQTT connects to the broker. A failed first connect is not fatal:
// paho retries in the background and the device loop keeps discovering the
// keypad meanwhile.
func (r *reader) startMQTT() {
	// A clean session on purpose: the reader only needs live feedback, so a
	// persistent session would replay stale keypad/result messages (and blink
	// the LED for attempts it already missed).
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
		// Retained online first, then subscribe for LED feedback. The will
		// already covers a dead reader with retained "offline".
		c.Publish(r.cfg.AvailableTopic, 1, true, "online")
		for _, sub := range []struct {
			topic   string
			qos     byte
			handler mqtt.MessageHandler
		}{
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
		r.led.Attach(dev)

		err = dev.readLoop(r.onKey)

		r.led.Detach()
		_ = dev.Close()
		r.log.Warn("keypad read ended; retrying", "error", err, "retry", r.cfg.RetryInterval)
		time.Sleep(r.cfg.RetryInterval)
	}
}

// onKey handles a single evdev event. Only key presses matter; releases and
// auto-repeat (value 0 and 2) are ignored so held keys cannot flood the buffer.
// The input state machine turns the keys into a plain PIN or a command; the
// reader only publishes the completed result.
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
		r.publish("", command)
		return
	}
	if pin != "" {
		r.publish(pin, r.cfg.Action)
	}
}

// attempt is the input message. `action` is mandatory: a plain PIN carries the
// configured default action, while a command carries `cmd:0` or
// `cmd:<channel><sign>`. The reader labels it but never interprets it.
type attempt struct {
	PIN    string `json:"pin"`
	Device string `json:"device"`
	Action string `json:"action"`
}

func (r *reader) publish(pin, action string) {
	payload, err := json.Marshal(attempt{PIN: pin, Device: r.cfg.Device, Action: action})
	if err != nil {
		r.log.Error("attempt marshal failed", "error", err)
		return
	}
	tok := r.client.Publish(r.cfg.InputTopic, 1, false, payload)
	go func() {
		tok.Wait()
		if tok.Error() != nil {
			// Never include the payload: it carries the PIN.
			r.log.Error("attempt publish failed", "error", tok.Error())
		}
	}()
}

// onResult drives the LED from the app's result message.
func (r *reader) onResult(_ mqtt.Client, msg mqtt.Message) {
	var res struct {
		Result string `json:"result"`
	}
	if err := json.Unmarshal(msg.Payload(), &res); err != nil {
		r.log.Warn("unparsable keypad result", "error", err)
		return
	}
	switch res.Result {
	case "ok":
		r.led.Solid(1500 * time.Millisecond)
	case "denied":
		r.led.Pulse(3, 120*time.Millisecond)
	case "locked":
		r.led.Pulse(6, 120*time.Millisecond)
	case "blocked":
		r.led.Pulse(4, 200*time.Millisecond)
	case "invalid":
		r.led.Pulse(2, 200*time.Millisecond)
	case "ignored":
		// A command while armed, or a PIN typo labelled as a channel command,
		// would otherwise be silent.
		r.led.Pulse(1, 150*time.Millisecond)
	}
}

// onAlarmState blinks while the alarm is waiting for a PIN and stops once it
// leaves that window. The LED is best-effort; the alarm never depends on it.
func (r *reader) onAlarmState(_ mqtt.Client, msg mqtt.Message) {
	switch string(msg.Payload()) {
	case "pending", "arming":
		r.led.Blink(400 * time.Millisecond)
	default:
		r.led.Off()
	}
}
