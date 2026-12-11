package main

// Linux input key codes (linux/input-event-codes.h). Only the keys the reader
// understands are listed; everything else is ignored.
const (
	keyEsc        = 1
	key1          = 2
	key2          = 3
	key3          = 4
	key4          = 5
	key5          = 6
	key6          = 7
	key7          = 8
	key8          = 9
	key9          = 10
	key0          = 11
	keyBackspace  = 14
	keyEnter      = 28
	keyKPAsterisk = 55
	keyKP7        = 71
	keyKP8        = 72
	keyKP9        = 73
	keyKPMinus    = 74
	keyKP4        = 75
	keyKP5        = 76
	keyKP6        = 77
	keyKPPlus     = 78
	keyKP1        = 79
	keyKP2        = 80
	keyKP3        = 81
	keyKP0        = 82
	keyKPEnter    = 96
	keyDelete     = 111
)

// keyAction is what the reader should do with one key press.
type keyAction int

const (
	keyIgnore keyAction = iota
	keyDigit
	keySubmit
	keyBackspaceAct
	keyClearAct
	keyCommandPrefix // '*' starts an alarm command
	keySign          // '+' or '-' marks a channel command
)

// mapKey maps a key code to an action and, for digits, the digit itself.
// Both the keypad block (KEY_KP*) and the top-row digits (KEY_*) are accepted,
// so a keypad that reports either layout works.
func mapKey(code uint16) (keyAction, byte) {
	switch code {
	case keyKP0, key0:
		return keyDigit, '0'
	case keyKP1, key1:
		return keyDigit, '1'
	case keyKP2, key2:
		return keyDigit, '2'
	case keyKP3, key3:
		return keyDigit, '3'
	case keyKP4, key4:
		return keyDigit, '4'
	case keyKP5, key5:
		return keyDigit, '5'
	case keyKP6, key6:
		return keyDigit, '6'
	case keyKP7, key7:
		return keyDigit, '7'
	case keyKP8, key8:
		return keyDigit, '8'
	case keyKP9, key9:
		return keyDigit, '9'
	case keyKPAsterisk:
		return keyCommandPrefix, 0
	case keyKPPlus:
		return keySign, '+'
	case keyKPMinus:
		return keySign, '-'
	case keyKPEnter, keyEnter:
		return keySubmit, 0
	case keyBackspace:
		return keyBackspaceAct, 0
	case keyEsc, keyDelete:
		return keyClearAct, 0
	default:
		return keyIgnore, 0
	}
}
