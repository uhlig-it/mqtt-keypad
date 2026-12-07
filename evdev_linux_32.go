//go:build linux && (386 || arm || mips || mipsle)

package main

// Linux 32-bit input_event layout: struct timeval (two int32) followed by
// __u16 type, __u16 code, __s32 value.
const (
	eventSize   = 16
	typeOffset  = 8
	codeOffset  = 10
	valueOffset = 12
)
