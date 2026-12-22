package cmd

import (
	"fmt"
	"os"

	"gooru.local/internal/database"
	"gooru.local/internal/encryptionkeys"
	"gooru.local/internal/serve"
)

// loadLayeredConfig resolves the config file with the settings changed in the
// web interface. Everything that opens managed storage must use it, because
// those settings can name the upload folders.
func loadLayeredConfig(overrides serve.Overrides) (*serve.Configuration, serve.Config, error) {
	dbPath, err := defaultDatabasePath()
	if err != nil {
		return nil, serve.Config{}, fmt.Errorf("failed to get db path: %w", err)
	}
	return serve.LoadConfiguration(configPath, dbPath, overrides, readStoredSettings)
}

// readStoredSettings reads settings from the database in whatever state it is
// on disk. It runs before protected storage is turned on or off, since that
// needs the upload folders, so it first settles an interrupted database swap and
// otherwise leaves the transition to openConfiguredClient.
func readStoredSettings(cfg serve.Config) (serve.StoredSettings, error) {
	var databaseKey []byte
	if cfg.Encryption.Enabled {
		keys, err := configuredEncryptionKeys(cfg)
		if err != nil {
			return serve.StoredSettings{}, err
		}
		databaseKey = keys.Database
		if err := database.RecoverPlaintextDatabaseEncryptionMigration(cfg.Database.Path, databaseKey); err != nil {
			return serve.StoredSettings{}, fmt.Errorf("recover interrupted database encryption migration: %w", err)
		}
		if err := ensureConfiguredDatabaseKey(cfg, databaseKey); err != nil {
			return serve.StoredSettings{}, err
		}
	} else {
		if err := recoverDisabledDatabaseMigrations(cfg); err != nil {
			return serve.StoredSettings{}, err
		}
		if err := database.RecoverEncryptedDatabaseToPlaintextMigration(cfg.Database.Path); err != nil {
			return serve.StoredSettings{}, fmt.Errorf("recover interrupted protected-storage disable: %w", err)
		}
	}

	if _, err := os.Stat(cfg.Database.Path); err != nil {
		if os.IsNotExist(err) {
			return serve.StoredSettings{}, nil
		}
		return serve.StoredSettings{}, fmt.Errorf("inspect database before reading settings: %w", err)
	}
	plain, err := database.IsPlaintextDatabase(cfg.Database.Path)
	if err != nil {
		return serve.StoredSettings{}, fmt.Errorf("inspect database before reading settings: %w", err)
	}

	var store *database.Store
	if plain {
		store, err = database.NewStore(cfg.Database.Path, verbose)
		if err != nil {
			return serve.StoredSettings{}, fmt.Errorf("open database to read settings: %w", err)
		}
	} else {
		if !cfg.Encryption.Enabled {
			master, err := loadEncryptionDisableRecoveryKey(cfg)
			if err != nil {
				return serve.StoredSettings{}, err
			}
			keys, err := encryptionkeys.Derive(master)
			if err != nil {
				return serve.StoredSettings{}, fmt.Errorf("derive protected-storage subkeys: %w", err)
			}
			if err := ensureRecoveryDatabaseSubkey(cfg.Database.Path, master, keys.Database); err != nil {
				return serve.StoredSettings{}, err
			}
			databaseKey = keys.Database
		}
		store, err = database.NewEncryptedStore(cfg.Database.Path, verbose, databaseKey)
		if err != nil {
			return serve.StoredSettings{}, fmt.Errorf("open protected database with configured key: verify the recovery-critical encryption key matches this database; automatic key rotation/re-key is not supported: %w", err)
		}
	}
	values, err := store.ServerSettings()
	if closeErr := store.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return serve.StoredSettings{}, err
	}
	return serve.StoredSettings{Values: values, DatabaseEncrypted: !plain}, nil
}
