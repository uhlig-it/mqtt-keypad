# mqtt-keypad

A small Go reader for a USB numeric keypad. It grabs the keypad exclusively with evdev, keeps the entered digits in memory, verifies the alarm PIN locally, and publishes a signed command to MQTT when Enter is pressed. It is the Pi-side authenticator described in [ADR 0003](https://github.com/uhlig-it/infrastructure/blob/main/docs/adr/0003-keypad-pin-entry.md), [ADR 0006](https://github.com/uhlig-it/infrastructure/blob/main/docs/adr/0006-keypad-commands-while-disarmed.md) and [ADR 0009](https://github.com/uhlig-it/infrastructure/blob/main/docs/adr/0009-signed-alarm-commands.md): a plain PIN gates a signed disarm, while `*0` and channel commands are signed without a PIN.

The reader holds a random Ed25519 keypair and an Argon2id PIN verifier on the shop Pi (legacy PBKDF2-SHA256 verifiers are migrated on the next deploy with `KEYPAD_PIN`). The alarm service on opus stores only the public key and issues a fresh single-use challenge for each attempt; the PIN never leaves the process and is never published, logged or written to the verifier file.

## Design

- **Device discovery by id and capability.** The receiver is matched by USB vendor/product (`062a:4101` by default) and by the presence of the keypad key codes, not by `/dev/input/eventN`, because the receiver re-enumerates and the event number changes.
- **Exclusive grab.** The device is opened read/write and grabbed with `EVIOCGRAB`, so no other reader receives events. `triggerhappy` must be masked on the host (the Ansible role does this).
- **Memory-only buffer.** Digits are accumulated in memory, capped at 32, and cleared on submission. Partial attempts are never written to disk. `Backspace` deletes one digit; `Esc`/`Delete` clears the buffer.
- **One signed attempt per Enter.** A plain PIN is verified locally in a background goroutine (while the alarm is armed); the challenge request is published concurrently so the network round trip overlaps the PIN verification. No proof is signed or published until verification succeeds. `*0` and channel commands start a challenge directly. The reader publishes a challenge request, receives the nonce/expiry, signs the canonical envelope (`shop-alarm-signed-command-v1`) with its Ed25519 key, and publishes the proof. It never publishes individual digits or the PIN.
- **Local PIN verifier and lockout.** The PIN is checked against an Argon2id verifier (32 MiB, t=3, p=4, random salt, 0600 file; calibrated on the shop Pi to ~0.48 s). Legacy v1 PBKDF2-SHA256 verifiers still verify and are migrated when `KEYPAD_PIN` is provided. Wrong PINs increment the in-memory failure counter and apply the soft/hard lockout locally. A failed attempt is published to the alarm audit stream as a `keypad` event (`denied`/`locked`, with the failure count, never the PIN) and the bare result to `<prefix>/keypad/feedback` for `mqtt-router`. A disarm from any front end clears the lockout.
- **No keypad LED feedback.** The wireless keypad ignores LED writes while it is asleep (it only honors them for roughly 400 ms after a key press), so the reader does not drive its NumLock LED. Physical feedback lives on the blink(1): `shop-alarm` drives arm/disarm/triggered colours and `mqtt-router` maps `<prefix>/keypad/feedback` (`verifying`, `denied`, `locked`) to a blink pattern. The reader still subscribes to `<prefix>/alarm/state` for PIN gating and lockout reset.
- **Per-stage timing.** Successful and failed attempts log `verify_ms`, `challenge_ms`, `result_ms` and `total_ms` (never the PIN) so latency can be attributed without guessing.
- **Supervision.** The reader publishes `online` retained on connect and configures `offline` as its MQTT will, so `shop-alarm` can expose the reader as a `keypad` attribute and raise `keypad_offline`.

## Commands

The reader labels the action but does not interpret it. A plain digit sequence + `Enter` verifies the PIN locally and signs `KEYPAD_ACTION` (default `disarm`); `*` `0` + `Enter` signs `cmd:0` (arm); digits + `+`/`-` + `Enter` sign `cmd:<channel><sign>` (for example `3-` for power off). `*` is accepted only when the buffer is empty, the first `+`/`-` wins, `Esc`/`Delete` clears, and `Backspace` in a command returns to PIN mode. `shop-alarm` gates the action and `mqtt-router` maps the channel to the device; the current channel table is on the keypad label (`label.typ`).

## Configuration

The systemd unit reads a root-owned environment file (rendered by the Ansible role). All variables are optional except `MQTT_URL` in a real deployment.

| Variable | Default | Meaning |
|---|---|---|
| `MQTT_URL` | `tcp://localhost:1883` | broker; in this fleet it is opus over Tailscale |
| `MQTT_USER`, `MQTT_PASSWORD` | – | the dedicated `keypad` broker credential |
| `MQTT_CLIENT_ID` | `mqtt-keypad` | MQTT client id |
| `TOPIC_PREFIX` | `werkstatt` | root of the topics |
| `CHALLENGE_REQUEST_TOPIC` | `<prefix>/alarm/challenge/request` | reader → alarm challenge request |
| `CHALLENGE_TOPIC` | `<prefix>/alarm/challenge` | alarm → reader nonce and expiry |
| `PROOF_TOPIC` | `<prefix>/alarm/proof` | reader → alarm signed proof |
| `RESULT_TOPIC` | `<prefix>/alarm/result` | alarm → reader command result |
| `KEYPAD_AVAILABLE_TOPIC` | `<prefix>/keypad/available` | reader retained availability / LWT |
| `ALARM_STATE_TOPIC` | `<prefix>/alarm/state` | retained alarm state (PIN gating and lockout reset) |
| `ALARM_EVENTS_TOPIC` | `<prefix>/alarm/events` | local PIN-denied/locked audit events (no PIN) |
| `KEYPAD_FEEDBACK_TOPIC` | `<prefix>/keypad/feedback` | local `verifying`/`denied`/`locked` feedback for `mqtt-router`/blink(1) |
| `KEYPAD_ACTION` | `disarm` | action label for a plain PIN; `cmd:` labels are fixed by the input grammar |
| `KEYPAD_DEVICE` | hostname | `device` label carried in the proof (audit only) |
| `KEYPAD_KEY_ID` | `shop-keypad` | key id enrolled in the alarm's `SIGNER_KEYS` |
| `KEYPAD_KEY_FILE` | `/var/lib/mqtt-keypad/keypair.json` | Ed25519 keypair file (0600, generated on first start) |
| `KEYPAD_PIN_FILE` | `/var/lib/mqtt-keypad/pin.json` | Argon2id PIN verifier (v2; legacy PBKDF2 v1 is migrated; 0600) |
| `KEYPAD_PIN` | – | optional initial/rotation PIN; derives or updates the verifier, never logged |
| `KEYPAD_LOCKOUT_AFTER`, `KEYPAD_LOCKOUT` | `3`, `60s` | failures before the first lockout and its duration |
| `KEYPAD_LOCKOUT_HARD_AFTER`, `KEYPAD_LOCKOUT_HARD` | `6`, `5m` | failures before the long lockout and its duration |
| `KEYPAD_CHALLENGE_TIMEOUT` | `10s` | challenge/proof round-trip timeout |
| `KEYPAD_VID`, `KEYPAD_PID` | `062a`, `4101` | USB id to match; `0` matches any |
| `KEYPAD_RETRY_INTERVAL` | `3s` | retry cadence when the device is absent |

`mqtt-keypad -pubkey` prints the `key_id=<base64url public key>` enrollment line for the alarm's `SIGNER_KEYS` without starting the reader.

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

- The PIN verifier and signing key live on the shop Pi (ADR 0009 accepted limitation); the alarm stores only the public key. The PIN is checked locally and never reaches MQTT, logs or the audit stream. The reader sees the digits you type while assembling an attempt, so a compromised host can capture an entered PIN.
- The private key is a 0600 file readable only by the keypad service; a copied key can sign without the PIN, so key custody and backup hygiene matter. Rotate by removing the keypair file and enrolling the new `-pubkey` line in the alarm.
- A leaked MQTT credential can no longer forge arm/disarm commands: proofs need the private key and a fresh single-use challenge. Challenge issuance and invalid proofs are rate-limited by the alarm.
- The reader logs connection state, device discovery and message results, but never the buffer, the PIN or its length.

## License

Licensed under the EUPL-1.2 (see `LICENSE`).
