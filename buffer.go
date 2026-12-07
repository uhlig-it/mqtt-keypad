package main

// maxPINLength caps the in-memory buffer. Longer input is ignored until the
// buffer is submitted or cleared, so a stuck key cannot grow it without bound.
const maxPINLength = 32

// pinBuffer accumulates keypad digits in memory only. It is never written to
// disk and its contents are never logged.
type pinBuffer struct {
	digits []byte
}

// Digit appends a digit unless the buffer is full. It reports whether the
// digit was accepted, so callers can drive feedback if they want to.
func (b *pinBuffer) Digit(d byte) bool {
	if d < '0' || d > '9' || len(b.digits) >= maxPINLength {
		return false
	}
	b.digits = append(b.digits, d)
	return true
}

// Backspace removes the last digit, if any.
func (b *pinBuffer) Backspace() {
	if len(b.digits) > 0 {
		b.digits = b.digits[:len(b.digits)-1]
	}
}

// Clear empties the buffer.
func (b *pinBuffer) Clear() {
	b.digits = b.digits[:0]
}

// Submit returns a copy of the buffered digits and clears the buffer. The
// caller owns the returned string; the reader must not log it.
func (b *pinBuffer) Submit() string {
	if len(b.digits) == 0 {
		return ""
	}
	out := string(b.digits)
	b.Clear()
	return out
}

// Len reports the number of buffered digits. Callers must not log this next
// to anything that could identify the attempt.
func (b *pinBuffer) Len() int {
	return len(b.digits)
}
