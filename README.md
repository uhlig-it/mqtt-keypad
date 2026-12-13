# mqtt-keypad

A small Go reader for a USB numeric keypad. It grabs the keypad exclusively with evdev, keeps the entered digits in memory, and publishes one completed attempt to MQTT when Enter is pressed. It is the Pi-side half of the local keypad path described in [ADR 0003](https://github.com/uhlig-it/infrastructure/blob/main/docs/adr/0003-keypad-pin-entry.md) and [ADR 0006](https://github.com/uhlig-it/infrastructure/blob/main/docs/adr/0006-keypad-commands-while-disarmed.md): it forwards a completed disarm attempt, an arm command, or a shop-channel command.

The reader deliberately does **not** hold or compare the configured alarm PIN. The PIN lives in `shop-alarm` on the trusted host (opus); this program only forwards a completed attempt or command and drives the NumLock LED from the result.

## Design

- **Device discovery by id and capability.** The receiver is matched by USB vendor/product (`062a:4101` by default) and by the presence of the keypad key codes, not by `/dev/input/eventN`, because the receiver re-enumerates and the event number changes.
- **Exclusive grab.** The device is opened read/write and grabbed with `EVIOCGRAB`, so no other reader receives events. `triggerhappy` must be masked on the host (the Ansible role does this).
- **Memory-only buffer.** Digits are accumulated in memory, capped at 32, and cleared on submission. Partial attempts are never written to disk. `Backspace` deletes one digit; `Esc`/`Delete` clears the buffer.
- **One publish per attempt.** On Enter the reader publishes `{"pin":"…","device":"…","action":"disarm"}` for a plain PIN, `{"pin":"","device":"…","action":"cmd:0"}` for `*0`, or `{"pin":"","device":"…","action":"cmd:3-"}` for a channel command, at QoS 1, not retained. It never publishes individual digits and never logs the PIN or its length.
- **LED feedback, best-effort.** It subscribes to `werkstatt/alarm/state` (blinks while `arming`/`pending`) and `werkstatt/keypad/result` (solid on `ok`, quick blink on `denied`/`locked`/`invalid`, four slow pulses on `blocked`, a single blink on `ignored`). If the keypad does not honor LED writes, nothing else changes.
- **Supervision.** The reader publishes `online` retained on connect and configures `offline` as its MQTT will, so `shop-alarm` can expose the reader as a `keypad` attribute and raise `keypad_offline`.

## Commands

The reader labels the action but does not interpret it. A plain digit sequence + `Enter` publishes `KEYPAD_ACTION` (default `disarm`); `*` `0` + `Enter` publishes `cmd:0` (arm); digits + `+`/`-` + `Enter` publish `cmd:<channel><sign>` (for example `3-` for power off). `*` is accepted only when the buffer is empty, the first `+`/`-` wins, `Esc`/`Delete` clears, and `Backspace` in a command returns to PIN mode. `shop-alarm` gates the action and `mqtt-router` maps the channel to the device; the current channel table is on the keypad label (`label.typ`).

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
| `KEYPAD_ACTION` | `disarm` | action label for a plain PIN; `cmd:` labels are fixed by the input grammar |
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

`label.typ` holds the 5 × 9 cm portrait keypad label artwork for the workshop alarm. It lists the disarm, arm and channel commands in German, with `PIN` as a placeholder; the actual PIN is never printed.

For printing, `label-a4.typ` imports that artwork and places it on an A4 sheet with a dashed cutline and a 50 mm scale check. Print at 100 % ("Actual size", not "fit to page") and cut along the dashed line:

```sh
typst compile label-a4.typ label-a4.pdf
```

The command table is owned by ADR 0006 in `uhlig-it/infrastructure` and the `mqtt-router` route file; update the label when the channel table changes.

## Security

- The configured PIN never reaches this process. The reader sees the digits you type while assembling an attempt, so a compromised host can capture an entered PIN; it cannot learn the configured PIN from storage.
- The broker credential on the Pi is scoped by ADR 0004; until that lands it is a normal broker credential.
- The reader logs connection state, device discovery and message results, but never the buffer, the PIN or its length.

## License

Licensed under the EUPL-1.2 (see `LICENSE`).
