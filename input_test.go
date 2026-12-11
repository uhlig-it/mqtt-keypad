package main

import "testing"

// press feeds one key code through the mapped action into the input state.
func press(k *keypadInput, code uint16) (string, string, bool) {
	action, value := mapKey(code)
	return k.handle(action, value)
}

func TestInputPlainPIN(t *testing.T) {
	var k keypadInput
	for _, code := range []uint16{keyKP1, keyKP2, keyKP3, keyKP4, keyKP5, keyKP6} {
		if _, _, submit := press(&k, code); submit {
			t.Fatal("submitted before Enter")
		}
	}
	pin, command, submit := press(&k, keyKPEnter)
	if !submit || pin != "123456" || command != "" {
		t.Fatalf("submit = %q/%q/%v, want 123456/empty/true", pin, command, submit)
	}
	if k.mode != modePIN || k.buf.Len() != 0 {
		t.Fatalf("state after submit = mode %v, len %d; want PIN/0", k.mode, k.buf.Len())
	}
}

func TestInputArmCommand(t *testing.T) {
	var k keypadInput
	press(&k, keyKPAsterisk)
	press(&k, keyKP0)
	pin, command, submit := press(&k, keyKPEnter)
	if !submit || pin != "" || command != "cmd:0" {
		t.Fatalf("submit = %q/%q/%v, want empty/cmd:0/true", pin, command, submit)
	}
}

func TestInputArmCommandNeedsZero(t *testing.T) {
	var k keypadInput
	press(&k, keyKPAsterisk)
	press(&k, keyKP1)
	if _, _, submit := press(&k, keyKPEnter); submit {
		t.Fatal("submitted an undefined alarm command")
	}
	if k.mode != modePIN {
		t.Fatalf("mode after undefined command = %v, want PIN", k.mode)
	}
}

func TestInputArmExtraDigitsIgnored(t *testing.T) {
	var k keypadInput
	press(&k, keyKPAsterisk)
	press(&k, keyKP0)
	press(&k, keyKP1) // first digit wins; this one is ignored
	_, command, submit := press(&k, keyKPEnter)
	if !submit || command != "cmd:0" {
		t.Fatalf("submit = %q/%v, want cmd:0/true", command, submit)
	}
}

func TestInputChannelCommands(t *testing.T) {
	cases := []struct {
		name  string
		codes []uint16
		want  string
	}{
		{"lights off", []uint16{keyKP1, keyKPMinus}, "cmd:1-"},
		{"lights on", []uint16{keyKP1, keyKPPlus}, "cmd:1+"},
		{"radio on", []uint16{keyKP2, keyKPPlus}, "cmd:2+"},
		{"radio off", []uint16{keyKP2, keyKPMinus}, "cmd:2-"},
		{"power on", []uint16{keyKP3, keyKPPlus}, "cmd:3+"},
		{"power off", []uint16{keyKP3, keyKPMinus}, "cmd:3-"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var k keypadInput
			for _, code := range tc.codes {
				press(&k, code)
			}
			pin, command, submit := press(&k, keyKPEnter)
			if !submit || pin != "" || command != tc.want {
				t.Fatalf("submit = %q/%q/%v, want empty/%s/true", pin, command, submit, tc.want)
			}
		})
	}
}

func TestInputSignNeedsChannel(t *testing.T) {
	var k keypadInput
	if _, _, submit := press(&k, keyKPPlus); submit {
		t.Fatal("submitted a sign without a channel")
	}
	if _, _, submit := press(&k, keyKPEnter); submit {
		t.Fatal("submitted an empty attempt")
	}
}

func TestInputFirstSignWins(t *testing.T) {
	var k keypadInput
	press(&k, keyKP1)
	press(&k, keyKPPlus)
	press(&k, keyKP2)     // ignored in channel mode
	press(&k, keyKPMinus) // ignored: the first sign already completed the command
	_, command, submit := press(&k, keyKPEnter)
	if !submit || command != "cmd:1+" {
		t.Fatalf("submit = %q/%v, want cmd:1+/true", command, submit)
	}
}

func TestInputStarOnlyWhenBufferEmpty(t *testing.T) {
	var k keypadInput
	press(&k, keyKP1)
	press(&k, keyKPAsterisk) // ignored: a PIN is already being typed
	press(&k, keyKP2)
	pin, command, submit := press(&k, keyKPEnter)
	if !submit || pin != "12" || command != "" {
		t.Fatalf("submit = %q/%q/%v, want 12/empty/true", pin, command, submit)
	}
}

func TestInputBackspaceResetsCommand(t *testing.T) {
	var k keypadInput
	press(&k, keyKP1)
	press(&k, keyKPPlus)
	press(&k, keyBackspace)
	if k.mode != modePIN || k.buf.Len() != 0 {
		t.Fatalf("state after backspace = mode %v, len %d; want PIN/0", k.mode, k.buf.Len())
	}
	press(&k, keyKP2)
	pin, command, submit := press(&k, keyKPEnter)
	if !submit || pin != "2" || command != "" {
		t.Fatalf("submit = %q/%q/%v, want 2/empty/true", pin, command, submit)
	}
}

func TestInputClearResetsCommand(t *testing.T) {
	var k keypadInput
	press(&k, keyKP1)
	press(&k, keyKPPlus)
	press(&k, keyEsc)
	if k.mode != modePIN || k.buf.Len() != 0 {
		t.Fatalf("state after clear = mode %v, len %d; want PIN/0", k.mode, k.buf.Len())
	}
	if _, _, submit := press(&k, keyKPEnter); submit {
		t.Fatal("submitted an empty attempt after clear")
	}
}

func TestInputEmptyEnter(t *testing.T) {
	var k keypadInput
	if _, _, submit := press(&k, keyKPEnter); submit {
		t.Fatal("submitted an empty attempt")
	}
}
