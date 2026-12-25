//go:build unix && !linux

package childproc

import "syscall"

func limitCrashDumps() error {
	return syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{})
}
