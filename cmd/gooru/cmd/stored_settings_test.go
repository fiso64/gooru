package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"gooru.local/gooru"
	"gooru.local/internal/database"
	"gooru.local/internal/encryptedfile"
	"gooru.local/internal/encryptionkeys"
	"gooru.local/internal/serve"
	"gooru.local/types"
)

// Upload folders set only in the web interface decide which files protected mode
// encrypts and restores, so they must be known in both transitions.
func TestStoredUploadFoldersSurviveEncryptionTransitions(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gooru.db")
	if err := gooru.Init(dbPath, types.StrategyFull, false); err != nil {
		t.Fatal(err)
	}
	uploads := filepath.Join(dir, "ui-uploads")
	if err := os.MkdirAll(uploads, 0o700); err != nil {
		t.Fatal(err)
	}
	mediaPath := filepath.Join(uploads, "secret.jpg")
	plaintext := []byte("managed plaintext")
	if err := os.WriteFile(mediaPath, plaintext, 0o600); err != nil {
		t.Fatal(err)
	}
	registerManagedPath(t, dbPath, "hash-secret", mediaPath, int64(len(plaintext)))
	targets, err := json.Marshal([]serve.UploadTarget{{ID: "ui", Name: "From the UI", Path: uploads}})
	if err != nil {
		t.Fatal(err)
	}
	store, err := database.NewStore(dbPath, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateServerSettings(map[string]string{"uploads.targets": string(targets), "ui.hidden_tags": `["very-private-tag"]`}, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}

	master := bytes.Repeat([]byte{0x5a}, 32)
	keyFile := writeRecoveryKeyFile(t, dir, master)
	previousConfig, previousDatabase := configPath, databasePath
	t.Cleanup(func() { configPath, databasePath = previousConfig, previousDatabase })
	configPath, databasePath = filepath.Join(dir, "serve.yaml"), ""
	start := func(encrypted string) serve.Config {
		t.Helper()
		data := "database: {path: " + dbPath + "}\nmedia: {cache_dir: " + filepath.Join(dir, "cache") + "}\n" +
			"encryption: {enabled: " + encrypted + ", key_file: " + keyFile + "}\nuploads: {enabled: true}\n"
		if err := os.WriteFile(configPath, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_DATA_HOME", filepath.Join(dir, "data"))
		_, cfg, err := loadLayeredConfig(serve.Overrides{})
		if err != nil {
			t.Fatal(err)
		}
		if len(cfg.Uploads.Targets) != 1 || cfg.Uploads.Targets[0].ID != "ui" || len(cfg.UI.HiddenTags) != 1 {
			t.Fatalf("stored settings are not in effect: %+v", cfg.Uploads)
		}
		client, err := openConfiguredClient(cfg, false)
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		if err := ensureStorageEncryptionReady(cfg, client); err != nil {
			t.Fatal(err)
		}
		return cfg
	}

	// Interrupt turning it on after the plaintext original was set aside.
	if err := os.Rename(dbPath, dbPath+".gooru-enable-plaintext-backup"); err != nil {
		t.Fatal(err)
	}
	start("true")
	for _, suffix := range []string{"", "-wal"} {
		raw, err := os.ReadFile(dbPath + suffix)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if bytes.Contains(raw, []byte("very-private-tag")) {
			t.Fatalf("stored settings are readable in %q", dbPath+suffix)
		}
	}
	if data, err := os.ReadFile(mediaPath); err == nil && bytes.Equal(data, plaintext) {
		t.Fatal("a file in a folder set in the web interface was left unencrypted")
	}
	start("true")

	// Interrupt turning it off at the same point of the swap.
	keys, err := encryptionkeys.Derive(master)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dbPath, dbPath+".gooru-disable-encrypted-backup"); err != nil {
		t.Fatal(err)
	}
	start("false")
	if data, err := os.ReadFile(mediaPath); err != nil || !bytes.Equal(data, plaintext) {
		t.Fatalf("managed file was not restored: %v", err)
	}
	if plain, err := database.IsPlaintextDatabase(dbPath); err != nil || !plain {
		t.Fatalf("database plaintext = %t, %v", plain, err)
	}
	if err := encryptedfile.DecryptFileInPlace(mediaPath, keys.Media); err == nil {
		t.Fatal("restored file is still encrypted")
	}
	start("false")
}
