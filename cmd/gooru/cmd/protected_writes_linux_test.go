package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var (
	openedFile = regexp.MustCompile(`\b(?:open|openat|openat2|creat)\((?:(?:AT_FDCWD|\d+)<([^>]*)>, )?"([^"]*)"(.*)`)
	forWriting = regexp.MustCompile(`O_WRONLY|O_RDWR|O_CREAT|O_TMPFILE`)
)

// TestProtectedModeWritesOnlyToItsOwnFolders runs the leak tests again and has
// the system report each file that is opened for writing, by Gooru, a library it
// uses or a program it starts. That also finds files that are deleted at once or
// never had a name, which cannot be seen afterwards.
func TestProtectedModeWritesOnlyToItsOwnFolders(t *testing.T) {
	strace, err := exec.LookPath("strace")
	if err != nil {
		t.Skip("strace unavailable")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg unavailable")
	}
	folder, report := t.TempDir(), filepath.Join(t.TempDir(), "report")
	cmd := exec.Command(strace, "-f", "--seccomp-bpf", "-qq", "-y", "-s", "4096", "-e", "signal=none", "-e", "trace=?open,openat,?openat2,?creat", "-o", report,
		os.Args[0], "-test.run", "^(TestProtectedModeLeavesNothingReadable|TestProtectedModeGivesNothingAwayWithoutTheKey)$", "-test.v")
	cmd.Env = append(os.Environ(), "TMPDIR="+folder)
	out, runErr := cmd.CombinedOutput()
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatalf("%v: %v: %s", err, runErr, out)
	}
	inside, outside := 0, map[string]bool{}
	for line := range strings.Lines(string(data)) {
		path, ok := writtenFile(line)
		switch {
		case !ok || path == "/dev/null" || path == "/dev/tty":
		// The leak test names a temporary folder that does not exist.
		case strings.HasPrefix(path, folder+"/") && !strings.Contains(path, "/no-temp-folder") && !strings.Contains(line, "O_TMPFILE"):
			inside++
		case !outside[path]:
			outside[path] = true
			t.Errorf("written outside of the library: %s", line)
		}
	}
	if inside == 0 {
		t.Error("nothing was written at all, the test does not see what it should")
	}
	if runErr != nil {
		t.Errorf("the leak tests failed: %v: %s", runErr, out)
	}
}

// writtenFile returns the file that a line of strace says was to be written.
func writtenFile(line string) (string, bool) {
	match := openedFile.FindStringSubmatch(line)
	if match == nil || !forWriting.MatchString(match[3]) && !strings.Contains(line, "creat(") {
		return "", false
	}
	if filepath.IsAbs(match[2]) {
		return filepath.Clean(match[2]), true
	}
	return filepath.Join(match[1], match[2]), true
}

func TestWrittenFile(t *testing.T) {
	for line, want := range map[string]string{
		`7 openat(AT_FDCWD</home/a>, "/tmp/x", O_RDWR|O_CREAT|O_EXCL, 0600) = 5</tmp/x>`:   "/tmp/x",
		`7 openat(AT_FDCWD</home/a>, "x", O_WRONLY|O_CREAT, 0600 <unfinished ...>`:         "/home/a/x",
		`7 openat(9</var/tmp>, "x", O_RDWR) = -1 ENOENT (No such file or directory)`:       "/var/tmp/x",
		`7 openat(AT_FDCWD</home/a>, "/var/tmp", O_RDWR|O_TMPFILE, 0600) = 5</var/tmp/#1>`: "/var/tmp",
		`7 openat(AT_FDCWD</home/a>, "/etc/passwd", O_RDONLY|O_CLOEXEC) = 5</etc/passwd>`:  "",
		`7 creat("/tmp/x", 0600) = 5</tmp/x>`:                                              "/tmp/x",
	} {
		if got, _ := writtenFile(line); got != want {
			t.Errorf("%s: got %q, want %q", line, got, want)
		}
	}
}
