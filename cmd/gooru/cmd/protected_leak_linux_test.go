package cmd

import (
	"bytes"
	"encoding/binary"
	"syscall"
	"testing"
)

// watchNames returns every name that appeared in a folder since, including
// those that are gone again. The kernel queues them, so none is missed.
func watchNames(t *testing.T, dir string) func() []string {
	t.Helper()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = syscall.Close(fd) })
	if _, err := syscall.InotifyAddWatch(fd, dir, syscall.IN_CREATE|syscall.IN_MOVED_TO); err != nil {
		t.Fatal(err)
	}
	return func() []string {
		var names []string
		buf := make([]byte, 1<<16)
		for {
			n, err := syscall.Read(fd, buf)
			if err == syscall.EAGAIN {
				return names
			}
			if err != nil {
				t.Fatal(err)
			}
			for event := buf[:n]; len(event) >= syscall.SizeofInotifyEvent; {
				if binary.NativeEndian.Uint32(event[4:])&syscall.IN_Q_OVERFLOW != 0 {
					t.Fatal("names were missed")
				}
				end := syscall.SizeofInotifyEvent + int(binary.NativeEndian.Uint32(event[12:]))
				names = append(names, string(bytes.TrimRight(event[syscall.SizeofInotifyEvent:end], "\x00")))
				event = event[end:]
			}
		}
	}
}
