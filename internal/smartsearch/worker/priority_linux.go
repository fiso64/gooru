package worker

import "syscall"

// lowerPriority lets everything else on the machine go first.
func lowerPriority() { _ = syscall.Setpriority(syscall.PRIO_PROCESS, 0, 10) }
