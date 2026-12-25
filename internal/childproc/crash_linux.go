package childproc

import "syscall"

// Zero would only stop dumps that the system writes itself. If it hands them to
// a program, as with systemd and on Ubuntu, one is the limit that stops it.
const noCrashDump = 1

func limitCrashDumps() error {
	return syscall.Setrlimit(syscall.RLIMIT_CORE, &syscall.Rlimit{Cur: noCrashDump, Max: noCrashDump})
}
