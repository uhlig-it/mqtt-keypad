# mqtt-keypad

A small Go reader for a USB numeric keypad. It grabs the keypad exclusively with evdev, keeps the entered digits in memory, and publishes one completed attempt to MQTT when Enter is pressed. It is the Pi-side half of the local keypad disarm path described in [ADR 0003](https://github.com/uhlig-it/infrastructure/blob/main/docs/adr/0003-keypad-pin-entry.md).

The reader deliberately does **not** hold or compare the alarm PIN. The PIN lives in `shop-alarm` on the trusted host (opus); this program only forwards a completed attempt and drives the NumLock LED from the result.

## Design

- **Device discovery by id and capability.** The receiver is matched by USB vendor/product (`062a:4101` by default) and by the presence of the keypad key codes, not by `/dev/input/eventN`, because the receiver re-enumerates and the event number changes.
- **Exclusive grab.** The device is opened read/write and grabbed with `EVIOCGRAB`, so no other reader receives events. `triggerhappy` must be masked on the host (the Ansible role does this).
- **Memory-only buffer.** Digits are accumulated in memory, capped at 32, and cleared on submission. Partial attempts are never written to disk. `Backspace` deletes one digit; `Esc`/`Delete` clears the buffer.
- **One publish per attempt.** On Enter the reader publishes `{"pin":"…","device":"…","action":"disarm"}` at QoS 1, not retained, then clears the buffer. It never publishes individual digits and never logs the PIN or its length.
- **LED feedback, best-effort.** It subscribes to `werkstatt/alarm/state` (blinks while `arming`/`pending`) and `werkstatt/keypad/result` (solid on `ok`, quick blink on `denied`/`locked`/`invalid`). If the keypad does not honor LED writes, nothing else changes.
- **Supervision.** The reader publishes `online` retained on connect and configures `offline` as its MQTT will, so `shop-alarm` can expose the reader as a `keypad` attribute and raise `keypad_offline`.

## Configuration

The systemd unit reads a root-owned environment file (rendered by the Ansible role). All variables are optional except `MQTT_URL` in a real deployment.

| Variable | Default | Meaning |
|---|---|---|
| `MQTT_URL` | `tcp://localhost:1883` | broker; in this fleet it is opus over Tailscale |
| `MQTT_USER`, `MQTT_PASSWORD` | – | the dedicated `keypad` broker credential |
| `MQTT_CLIENT_ID` | `mqtt-keypad` | MQTT client id |
| `TOPIC_PREFIX` | `werkstatt` | root of the topics |
| `KEYPAD_TOPIC` | `<prefix>/keypad/input` | reader → opus completed attempt |
| `KEYPAD_RESULT_TOPIC` | `<prefix>/keypad/result` | opus → reader attempt result |
| `KEYPAD_AVAILABLE_TOPIC` | `<prefix>/keypad/available` | reader retained availability / LWT |
| `ALARM_STATE_TOPIC` | `<prefix>/alarm/state` | retained alarm state (LED) |
| `KEYPAD_ACTION` | `disarm` | mandatory `action` field; the reader labels it, never interprets it |
| `KEYPAD_DEVICE` | hostname | `device` label carried in the attempt |
| `KEYPAD_VID`, `KEYPAD_PID` | `062a`, `4101` | USB id to match; `0` matches any |
| `KEYPAD_RETRY_INTERVAL` | `3s` | retry cadence when the device is absent |

## Build

```sh
make build GOOS=linux GOARCH=arm64
make build GOOS=linux GOARCH=arm GOARM=7
make output-path GOOS=linux GOARCH=arm GOARM=7   # prints dist/mqtt-keypad-linux-armv7
make test
```

The binary is static (`CGO_ENABLED=0`), so the Pis need no runtime. The deploy playbook builds it on the controller from this checkout and installs it with `uhlig-it.simple_systemd_service`, running as the `keypad` user in the `input` group.

## Deployment

`uhlig-it/infrastructure` owns the Ansible role and playbook:

- `roles/mqtt-keypad` builds the binary and installs the systemd unit.
- `playbooks/services/keypad.yml` targets the `keypads` inventory group (pi5 during development; the shop Pi once the receiver moves).
- The role masks `triggerhappy.service` and `triggerhappy.socket`, and asserts the `keypad` broker user exists in the vault's `mosquitto_users`.

The reader connects **directly to opus**, not through the shop broker. That is the deliberate v1 exception in ADR 0003; ADR 0004 owns whether it later moves behind the shop broker and narrows the credential.

## Label

`label.typ` is the 5 × 9 cm portrait keypad label for the workshop alarm. It lists the disarm, arm and channel commands in German, with `PIN` as a placeholder; the actual PIN is never printed. Render it with Typst and print at 100% scale, without "fit to page":

```sh
typst compile label.typ label.pdf
```

The command table is owned by ADR 0006 in `uhlig-it/infrastructure` and the `mqtt-router` route file; update the label when the channel table changes.

## Security

- The PIN never reaches this process. A compromised host can withhold or forge attempts, but it cannot learn the PIN from the reader.
- The broker credential on the Pi is scoped by ADR 0004; until that lands it is a normal broker credential.
- The reader logs connection state, device discovery and message results, but never the buffer, the PIN or its length.

## License

Licensed under the EUPL-1.2 (see `LICENSE`).
