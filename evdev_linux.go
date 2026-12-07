//go:build linux

package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

// evdev event types and the LED the reader drives.
const (
	evSyn      = 0x00
	evKey      = 0x01
	evLED      = 0x11
	ledNumLock = 0x00
)

// event is the decoded part of struct input_event the reader cares about.
type event struct {
	Type  uint16
	Code  uint16
	Value int32
}

func decodeEvent(b []byte) event {
	return event{
		Type:  binary.LittleEndian.Uint16(b[typeOffset:]),
		Code:  binary.LittleEndian.Uint16(b[codeOffset:]),
		Value: int32(binary.LittleEndian.Uint32(b[valueOffset:])),
	}
}

// Linux _IOC encoding: dir<<30 | size<<16 | type<<8 | nr.
func ioc(dir, typ, nr, size uintptr) uintptr {
	return dir<<30 | size<<16 | typ<<8 | nr
}

func eviocgid() uintptr           { return ioc(2, 'E', 0x02, 8) }
func eviocgrab() uintptr          { return ioc(1, 'E', 0x90, 4) }
func eviocgname(size int) uintptr { return ioc(2, 'E', 0x06, uintptr(size)) }
func eviocgbit(ev uintptr, size int) uintptr {
	return ioc(2, 'E', 0x20+ev, uintptr(size))
}

func ioctlPtr(fd, req uintptr, arg unsafe.Pointer) (uintptr, error) {
	r1, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(arg))
	if errno != 0 {
		return r1, errno
	}
	return r1, nil
}

// inputDevice is one grabbed evdev device. Reads and LED writes are serialized
// by mu because the read loop and the LED animations share the file.
type inputDevice struct {
	path string
	name string
	f    *os.File
	mu   sync.Mutex
}

// Name is the kernel's device name, for logs only.
func (d *inputDevice) Name() string { return d.name }

// Path is the /dev/input/eventN path, for logs only.
func (d *inputDevice) Path() string { return d.path }

// Close releases the grab and closes the file.
func (d *inputDevice) Close() error {
	if d.f == nil {
		return nil
	}
	_, _ = ioctlPtr(d.f.Fd(), eviocgrab(), unsafe.Pointer(new(int32))) // 0 = ungrab
	return d.f.Close()
}

// openKeypad finds the first device matching vendor/product whose key
// capability includes the keypad keys, then grabs it exclusively. Matching by
// id and capability (not eventN) survives the receiver re-enumerating.
func openKeypad(vendor, product uint16) (*inputDevice, error) {
	paths, err := filepath.Glob("/dev/input/event*")
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	var lastErr error
	for _, path := range paths {
		dev, err := probe(path, vendor, product)
		if err != nil {
			lastErr = err
			continue
		}
		if dev == nil {
			continue // wrong device
		}
		return dev, nil
	}
	if lastErr != nil {
		return nil, fmt.Errorf("no matching keypad (%v)", lastErr)
	}
	return nil, fmt.Errorf("no matching keypad on /dev/input/event*")
}

// probe opens one device, matches it, and grabs it. A nil device with a nil
// error means the device did not match.
func probe(path string, vendor, product uint16) (*inputDevice, error) {
	// #nosec G304 -- path comes from a fixed /dev/input/event* glob.
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	closeOnErr := func(err error) (*inputDevice, error) {
		_ = f.Close()
		return nil, err
	}

	var id [8]byte
	if _, err := ioctlPtr(f.Fd(), eviocgid(), unsafe.Pointer(&id[0])); err != nil {
		return closeOnErr(err)
	}
	vid := binary.LittleEndian.Uint16(id[2:])
	pid := binary.LittleEndian.Uint16(id[4:])
	if vendor != 0 && vid != vendor {
		return closeOnErr(nil)
	}
	if product != 0 && pid != product {
		return closeOnErr(nil)
	}

	var nameBuf [256]byte
	n, err := ioctlPtr(f.Fd(), eviocgname(len(nameBuf)), unsafe.Pointer(&nameBuf[0]))
	if err != nil {
		return closeOnErr(err)
	}
	name := strings.TrimRight(string(nameBuf[:n]), "\x00")

	keyBits := make([]byte, 96) // KEY_MAX (767) bits
	if _, err := ioctlPtr(f.Fd(), eviocgbit(evKey, len(keyBits)), unsafe.Pointer(&keyBits[0])); err != nil {
		return closeOnErr(err)
	}
	if !bitSet(keyBits, keyKPEnter) || !bitSet(keyBits, keyKP5) {
		return closeOnErr(nil) // not a keypad
	}

	grab := int32(1)
	if _, err := ioctlPtr(f.Fd(), eviocgrab(), unsafe.Pointer(&grab)); err != nil {
		return closeOnErr(fmt.Errorf("grab %s: %w", path, err))
	}
	return &inputDevice{path: path, name: name, f: f}, nil
}

func bitSet(bits []byte, code uint16) bool {
	i := int(code) / 8
	if i >= len(bits) {
		return false
	}
	return bits[i]&(1<<(uint(code)%8)) != 0
}

// readLoop decodes events until the device fails or disappears.
func (d *inputDevice) readLoop(handler func(event)) error {
	buf := make([]byte, eventSize*64)
	var carry []byte
	for {
		n, err := d.f.Read(buf)
		if n > 0 {
			data := make([]byte, 0, len(carry)+n)
			data = append(data, carry...)
			data = append(data, buf[:n]...)
			for len(data) >= eventSize {
				handler(decodeEvent(data[:eventSize]))
				data = data[eventSize:]
			}
			carry = append(carry[:0], data...)
		}
		if err != nil {
			return err
		}
	}
}

// writeLED sets the NumLock LED, best-effort. A failure here never affects
// the alarm path.
func (d *inputDevice) writeLED(on bool) error {
	if d == nil || d.f == nil {
		return nil
	}
	var b [2 * eventSize]byte
	binary.LittleEndian.PutUint16(b[typeOffset:], evLED)
	binary.LittleEndian.PutUint16(b[codeOffset:], ledNumLock)
	v := int32(0)
	if on {
		v = 1
	}
	binary.LittleEndian.PutUint32(b[valueOffset:], uint32(v))
	binary.LittleEndian.PutUint16(b[eventSize+typeOffset:], evSyn)

	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.f.Write(b[:])
	return err
}
