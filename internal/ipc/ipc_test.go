package ipc

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"gooru.local/types"
)

type fakeView struct{ query string }

func (v *fakeView) GetCurrentQuery() string { return v.query }
func (v *fakeView) UpdateQuery(q string) error {
	if q == "(" {
		return errors.New("bad query")
	}
	v.query = q
	return nil
}
func (v *fakeView) ResolveVirtualPath(p string) (string, bool) { return "/real" + p, p != "/missing" }

func TestMountIsOnlyReachableByItsUser(t *testing.T) {
	// A short one, because the path of a socket may not be long.
	home, err := os.MkdirTemp("", "g")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	info := types.MountInfo{PID: 1, MountPoint: filepath.Join(home, "mnt"), ID: "abc"}
	runDir := filepath.Join(home, ".config", "gooru", "run")
	if err := os.MkdirAll(runDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// As a mount that was killed leaves it.
	if err := os.WriteFile(filepath.Join(runDir, "abc.sock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	registration, err := Register(info)
	if err != nil {
		t.Fatal(err)
	}
	go registration.Serve(&fakeView{query: "cat"})

	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{"": 0o700, "abc.sock": 0o600, "abc.json": 0o600} {
			stat, err := os.Stat(filepath.Join(runDir, path))
			if err != nil {
				t.Fatal(err)
			}
			if stat.Mode().Perm() != want {
				t.Errorf("%q has mode %o, want %o", path, stat.Mode().Perm(), want)
			}
		}
	}

	found, err := FindMountByPath(info.MountPoint)
	if err != nil || found != info {
		t.Fatalf("found %+v, %v", found, err)
	}
	for _, step := range [][2]string{
		{"GET_QUERY", "OK cat"},
		{"SET_QUERY dog and cat", "OK"},
		{"GET_QUERY", "OK dog and cat"},
		{"SET_QUERY (", "ERROR bad query"},
		{"SET_QUERY", "ERROR missing query expression"},
		{"RESOLVE /a b.jpg", "OK /real/a b.jpg"},
		{"RESOLVE /missing", "ERROR not found"},
		{"WHAT", "ERROR unknown command"},
	} {
		if got, err := SendIPCCommand(info.ID, step[0]+"\n"); err != nil || got != step[1] {
			t.Errorf("%s = %q, %v; want %q", step[0], got, err, step[1])
		}
	}

	registration.Close()
	if mounts, err := FindActiveMounts(); err != nil || len(mounts) != 0 {
		t.Errorf("after closing: %v, %v", mounts, err)
	}
	if left, _ := os.ReadDir(runDir); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
