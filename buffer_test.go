package main

import "testing"

func TestPinBufferDigitsAndSubmit(t *testing.T) {
	var b pinBuffer
	for _, d := range []byte("123456") {
		if !b.Digit(d) {
			t.Fatalf("Digit(%q) rejected", d)
		}
	}
	if got := b.Len(); got != 6 {
		t.Fatalf("Len() = %d, want 6", got)
	}
	if got := b.Submit(); got != "123456" {
		t.Fatalf("Submit() = %q, want 123456", got)
	}
	if b.Len() != 0 {
		t.Fatalf("buffer not cleared after Submit: %d", b.Len())
	}
	if got := b.Submit(); got != "" {
		t.Fatalf("empty Submit() = %q, want empty", got)
	}
}

func TestPinBufferBackspaceAndClear(t *testing.T) {
	var b pinBuffer
	b.Digit('1')
	b.Digit('2')
	b.Digit('3')
	b.Backspace()
	b.Backspace()
	if got := b.Submit(); got != "1" {
		t.Fatalf("after backspace Submit() = %q, want 1", got)
	}

	b.Digit('9')
	b.Digit('9')
	b.Clear()
	if got := b.Submit(); got != "" {
		t.Fatalf("after clear Submit() = %q, want empty", got)
	}
}

func TestPinBufferRejectsNonDigitsAndOverflow(t *testing.T) {
	var b pinBuffer
	if b.Digit('a') {
		t.Fatal("accepted a non-digit")
	}
	for i := 0; i < maxPINLength+5; i++ {
		b.Digit('7')
	}
	if got := b.Len(); got != maxPINLength {
		t.Fatalf("Len() = %d, want cap %d", got, maxPINLength)
	}
}
