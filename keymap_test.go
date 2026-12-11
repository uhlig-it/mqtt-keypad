package main

import "testing"

func TestMapKeyDigits(t *testing.T) {
	// Keypad block and top-row digits must both map to the same digit.
	pairs := []struct {
		a, b uint16
		want byte
	}{
		{keyKP0, key0, '0'},
		{keyKP1, key1, '1'},
		{keyKP2, key2, '2'},
		{keyKP3, key3, '3'},
		{keyKP4, key4, '4'},
		{keyKP5, key5, '5'},
		{keyKP6, key6, '6'},
		{keyKP7, key7, '7'},
		{keyKP8, key8, '8'},
		{keyKP9, key9, '9'},
	}
	for _, p := range pairs {
		for _, code := range []uint16{p.a, p.b} {
			action, digit := mapKey(code)
			if action != keyDigit || digit != p.want {
				t.Fatalf("mapKey(%d) = (%v,%q), want digit %q", code, action, digit, p.want)
			}
		}
	}
}

func TestMapKeySigns(t *testing.T) {
	if _, sign := mapKey(keyKPPlus); sign != '+' {
		t.Fatalf("keyKPPlus sign = %q, want +", sign)
	}
	if _, sign := mapKey(keyKPMinus); sign != '-' {
		t.Fatalf("keyKPMinus sign = %q, want -", sign)
	}
}

func TestMapKeyActions(t *testing.T) {
	cases := []struct {
		code uint16
		want keyAction
	}{
		{keyKPAsterisk, keyCommandPrefix},
		{keyKPPlus, keySign},
		{keyKPMinus, keySign},
		{keyKPEnter, keySubmit},
		{keyEnter, keySubmit},
		{keyBackspace, keyBackspaceAct},
		{keyEsc, keyClearAct},
		{keyDelete, keyClearAct},
		{12345, keyIgnore},
	}
	for _, tc := range cases {
		if got, _ := mapKey(tc.code); got != tc.want {
			t.Fatalf("mapKey(%d) = %v, want %v", tc.code, got, tc.want)
		}
	}
}
