package serve

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// CleanupProtectedMediaCache removes only Gooru's owned encrypted derivative
// namespaces when protected storage is being disabled. Derivatives are
// disposable and ordinary mode will regenerate plaintext entries lazily.
func CleanupProtectedMediaCache(cfg MediaConfig) error {
	for _, namespace := range []string{guessableDerivativeNamespace, encryptedDerivativeNamespace} {
		if err := removeDerivativeNamespace(cfg, namespace); err != nil {
			return err
		}
	}
	return nil
}

func removeDerivativeNamespace(cfg MediaConfig, namespace string) error {
	root, err := mediaCacheRoot(cfg)
	if err != nil {
		return err
	}
	protectedRoot := filepath.Join(root, namespace)
	info, err := os.Lstat(protectedRoot)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("inspect protected media cache: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(protectedRoot); err != nil {
			return fmt.Errorf("remove protected media cache symlink: %w", err)
		}
		return nil
	}
	if !info.IsDir() {
		return fmt.Errorf("protected media cache namespace is not a directory: %s", protectedRoot)
	}
	if err := os.RemoveAll(protectedRoot); err != nil {
		return fmt.Errorf("remove protected media cache: %w", err)
	}
	return nil
}

// RenameGuessableDerivatives moves the encrypted pictures of earlier versions to
// names that need the key. Their old names are what the new ones are made from,
// so none has to be generated again.
func RenameGuessableDerivatives(cfg MediaConfig, key []byte) error {
	root, err := mediaCacheRoot(cfg)
	if err != nil {
		return err
	}
	oldRoot := filepath.Join(root, guessableDerivativeNamespace)
	if info, err := os.Lstat(oldRoot); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("inspect protected media cache: %w", err)
	} else if info.IsDir() {
		store := newEncryptedDerivativeStore(root, key)
		shards, err := os.ReadDir(oldRoot)
		if err != nil {
			return fmt.Errorf("read protected media cache: %w", err)
		}
		for _, shard := range shards {
			if !shard.IsDir() || !isDerivativeShard(shard.Name()) {
				continue
			}
			files, err := os.ReadDir(filepath.Join(oldRoot, shard.Name()))
			if err != nil {
				return fmt.Errorf("read protected media cache: %w", err)
			}
			for _, file := range files {
				if !file.Type().IsRegular() || strings.HasPrefix(file.Name(), derivativeTempPrefix) || !isDerivativeCacheName(file.Name()) {
					continue
				}
				old := filepath.Join(oldRoot, shard.Name(), file.Name())
				path := store.path(filepath.Join(shard.Name(), file.Name()))
				err := os.Rename(old, path)
				if errors.Is(err, os.ErrNotExist) {
					if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
						return fmt.Errorf("prepare protected media cache: %w", err)
					}
					err = os.Rename(old, path)
				}
				if err != nil {
					return fmt.Errorf("rename protected media derivative: %w", err)
				}
			}
		}
	}
	// What is left is not worth keeping: it was half-written, or a link.
	return removeDerivativeNamespace(cfg, guessableDerivativeNamespace)
}
