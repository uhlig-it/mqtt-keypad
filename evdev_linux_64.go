//go:build linux && (amd64 || arm64 || riscv64 || loong64 || ppc64 || ppc64le || s390x)

package main

// Linux 64-bit input_event layout: struct timeval (two int64) followed by
// __u16 type, __u16 code, __s32 value.
const (
	eventSize   = 24
	typeOffset  = 16
	codeOffset  = 18
	valueOffset = 20
)
