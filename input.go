package main

// inputMode is the reader's current keypad mode.
type inputMode int

const (
	modePIN inputMode = iota
	modeArm
	modeChannel
)

// keypadInput turns key presses into one completed attempt. It knows the
// input grammar but not the action policy: a plain PIN is submitted as the
// configured default action, `*0` labels the arm command, and digits + `+`/`-`
// label a channel command. shop-alarm decides what each action does.
type keypadInput struct {
	buf       pinBuffer
	mode      inputMode
	armDigit  byte
	direction byte
}

// handle processes one mapped key. It returns the completed attempt when the
// key submits it: pin is set for a plain PIN, command is set for `cmd:...`.
func (k *keypadInput) handle(action keyAction, value byte) (pin, command string, submit bool) {
	switch action {
	case keyDigit:
		k.digit(value)
	case keyCommandPrefix:
		k.commandPrefix()
	case keySign:
		k.sign(value)
	case keyBackspaceAct:
		k.backspace()
	case keyClearAct:
		k.reset()
	case keySubmit:
		return k.submit()
	}
	return "", "", false
}

func (k *keypadInput) digit(d byte) {
	switch k.mode {
	case modePIN:
		k.buf.Digit(d)
	case modeArm:
		// The first digit after `*` selects the alarm command. Only `0` is
		// defined in v1; later digits are ignored until Enter or clear.
		if k.armDigit == 0 {
			k.armDigit = d
		}
	case modeChannel:
		// The sign already completed the command; extra digits are ignored.
	}
}

func (k *keypadInput) commandPrefix() {
	if k.mode != modePIN || k.buf.Len() > 0 {
		return
	}
	k.mode = modeArm
	k.armDigit = 0
	k.direction = 0
}

func (k *keypadInput) sign(sign byte) {
	if k.mode != modePIN || k.buf.Len() == 0 {
		return
	}
	k.mode = modeChannel
	k.direction = sign
}

func (k *keypadInput) backspace() {
	if k.mode == modePIN {
		k.buf.Backspace()
		return
	}
	k.reset()
}

func (k *keypadInput) submit() (string, string, bool) {
	switch k.mode {
	case modeArm:
		if k.armDigit == '0' {
			k.reset()
			return "", "cmd:0", true
		}
	case modeChannel:
		if k.direction != 0 && k.buf.Len() > 0 {
			channel := k.buf.Submit()
			direction := k.direction
			k.reset()
			return "", "cmd:" + channel + string(direction), true
		}
	default:
		if k.buf.Len() > 0 {
			pin := k.buf.Submit()
			k.reset()
			return pin, "", true
		}
	}
	k.reset()
	return "", "", false
}

func (k *keypadInput) reset() {
	k.buf.Clear()
	k.mode = modePIN
	k.armDigit = 0
	k.direction = 0
}
