package serve

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gooru.local/internal/encryptedfile"
	"gooru.local/internal/securekey"
)

func TestEncryptLeftovers(t *testing.T) {
	root := t.TempDir()
	key := bytes.Repeat([]byte{0x33}, securekey.Size)
	write := func(name string) string {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("content of "+name), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}

	staged := write(".gooru-upload-staging/operation-1/request-1/.gooru-upload-1")
	marker := staged + ".activated"
	destination := filepath.Join(root, "photo.jpg")
	for _, link := range []string{marker, destination} {
		if err := os.Link(staged, link); err != nil {
			t.Skipf("no hard links: %v", err)
		}
	}
	own := []string{
		staged,
		write(".gooru-url-imports/1/file"),
		write("sub/.gooru-delete-1"),
		write("sub/.photo.jpg.plaintext-123"),
		write(".photo.jpg.replacement-backup-123"),
	}
	users := []string{write("mine.jpg"), write("sub/mine.jpg"), write("sub/.hidden"), write(".notes.tmp-old")}
	if err := os.WriteFile(filepath.Join(root, "empty"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	// Many people keep their uploads behind a link to another disk.
	link := filepath.Join(t.TempDir(), "uploads")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("no symbolic links: %v", err)
	}
	for _, path := range []string{link, root} { // the second start finds nothing to do
		unknown, err := EncryptLeftovers(UploadTarget{ID: "default", Path: path}, key)
		if err != nil {
			t.Fatal(err)
		}
		if unknown != len(users) {
			t.Errorf("unknown files = %d, want %d", unknown, len(users))
		}
	}

	for _, path := range own {
		file, err := encryptedfile.Open(path, key)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		got, err := io.ReadAll(file)
		_ = file.Close()
		rel, _ := filepath.Rel(root, path)
		if err != nil || string(got) != "content of "+rel {
			t.Errorf("%s = %q, %v", rel, got, err)
		}
	}
	for _, path := range users {
		if got := mustReadFile(t, path); !bytes.HasPrefix(got, []byte("content of ")) {
			t.Errorf("%s was changed", path)
		}
	}
	// Finishing the upload depends on the three being one file.
	for _, other := range []string{marker, destination} {
		if same, err := durableUploadSameFile(staged, other); err != nil || !same {
			t.Errorf("%s is no longer the staged file (%v)", other, err)
		}
	}
}

func TestEncryptLeftoversWithoutFolder(t *testing.T) {
	if _, err := EncryptLeftovers(UploadTarget{Path: filepath.Join(t.TempDir(), "missing")}, nil); err != nil {
		t.Fatal(err)
	}
}
