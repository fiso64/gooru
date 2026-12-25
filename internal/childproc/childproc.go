// Package childproc starts other programs. It is the only package that may:
// what a child process is given, above all its environment, is decided here
// once, so that no caller can hand the encryption key to another program.
package childproc

import (
	"context"
	"os"
	"os/exec"
	"strings"
)

// Cmd is a program about to be started.
type Cmd = exec.Cmd

// LookPath finds a program the way Command does.
func LookPath(program string) (string, error) { return exec.LookPath(program) }

// Command prepares a program to be started without anything of Gooru's own in
// its environment. Arguments are visible to every user of the computer, so
// secrets a program does need belong in Setenv or its input.
func Command(program string, args ...string) *Cmd {
	return CommandContext(context.Background(), program, args...)
}

// CommandContext is Command for a program that is killed when ctx ends.
func CommandContext(ctx context.Context, program string, args ...string) *Cmd {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = withoutOwn(os.Environ())
	return cmd
}

// KeepMemoryPrivate stops the system from saving the memory of Gooru, and of all
// programs it starts from then on, to disk when they crash. It cannot be undone.
func KeepMemoryPrivate() error { return limitCrashDumps() }

// withoutOwn never returns nil, which would mean the whole environment.
func withoutOwn(environ []string) []string {
	kept := make([]string, 0, len(environ))
	for _, entry := range environ {
		// Names are case-insensitive on Windows.
		if !strings.HasPrefix(strings.ToUpper(entry), "GOORU_") {
			kept = append(kept, entry)
		}
	}
	return kept
}
