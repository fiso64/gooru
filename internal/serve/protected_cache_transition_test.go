package serve

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gooru.local/internal/encryptedfile"
	"gooru.local/internal/securekey"
)

func TestRenameGuessableDerivativesKeepsPictures(t *testing.T) {
	root, key := t.TempDir(), bytes.Repeat([]byte{0x21}, securekey.Size)
	name := strings.Repeat("ab", 32) + ".jpg"
	shard := filepath.Join(root, guessableDerivativeNamespace, "ab")
	if err := os.MkdirAll(shard, 0o700); err != nil {
		t.Fatal(err)
	}
	var picture bytes.Buffer
	if err := encryptedfile.Encrypt(&picture, strings.NewReader("picture"), 7, key); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string][]byte{name: picture.Bytes(), derivativeTempPrefix + "encrypted-1": []byte("half")} {
		if err := os.WriteFile(filepath.Join(shard, file), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for range 2 { // the second start finds nothing to do
		if err := RenameGuessableDerivatives(MediaConfig{CacheDir: root}, key); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, guessableDerivativeNamespace)); !os.IsNotExist(err) {
		t.Fatalf("the guessable names are still there: %v", err)
	}
	artifact, err := newEncryptedDerivativeStore(root, key).GetOrGenerate(filepath.Join("ab", name), func(io.Writer) error {
		return errors.New("the picture has to be made again")
	})
	if err != nil {
		t.Fatal(err)
	}
	defer artifact.Close()
	if got, err := io.ReadAll(artifact.Reader); err != nil || string(got) != "picture" {
		t.Fatalf("picture = %q, %v", got, err)
	}
}
