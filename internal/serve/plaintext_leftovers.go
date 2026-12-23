package serve

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gooru.local/internal/encryptedfile"
)

// ownTempName matches the working files that are named after the file they are
// for. Everything else of Gooru's in an upload folder starts with .gooru-, and
// has to: files that are not recognized are taken for the user's.
var ownTempName = regexp.MustCompile(`^\..+\.(tmp|plaintext|replacement-backup)-\d+$`)

func isOwnUploadPath(rel string) bool {
	for part := range strings.SplitSeq(rel, string(filepath.Separator)) {
		if strings.HasPrefix(part, ".gooru-") || ownTempName.MatchString(part) {
			return true
		}
	}
	return false
}

type leftoverFile struct {
	path string
	info fs.FileInfo
	own  bool
}

// EncryptLeftovers encrypts what Gooru's own unfinished work, such as uploads
// and deletions, left unencrypted in an upload folder. It deletes nothing: the
// work may still be continued. Files of the library must be encrypted already.
//
// It returns how many other unencrypted files there are. Those are not
// Gooru's to change.
func EncryptLeftovers(target UploadTarget, key []byte) (unknown int, err error) {
	if strings.TrimSpace(target.Path) == "" {
		return 0, nil
	}
	root, err := filepath.EvalSymlinks(target.Path)
	if err != nil {
		return 0, ignoreMissing(err)
	}
	files, err := unencryptedFiles(root)
	if err != nil {
		return 0, fmt.Errorf("look for unencrypted files in upload target %q: %w", target.ID, err)
	}
	groups, unknown := groupLinks(files)
	for _, links := range groups {
		if err := encryptLinks(links, key); err != nil {
			return unknown, fmt.Errorf("encrypt unfinished work in upload target %q: %w", target.ID, err)
		}
	}
	return unknown, nil
}

func unencryptedFiles(root string) ([]leftoverFile, error) {
	var files []leftoverFile
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		own := isOwnUploadPath(rel)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if own || path == root {
				return err
			}
			// A folder of the user's that Gooru may not read.
			if entry != nil && entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if entry.IsDir() {
			// Its files have been checked against the library one by one.
			if rel == protectedManagedNamespace {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil || info.Size() == 0 {
			return ignoreMissing(err)
		}
		encrypted, err := encryptedfile.IsEncryptedFile(path)
		if err != nil && own {
			return ignoreMissing(err)
		}
		if !encrypted {
			files = append(files, leftoverFile{path: path, info: info, own: own})
		}
		return nil
	})
	return files, err
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// groupLinks puts the names of each of Gooru's own files together, and counts
// the files that are not its own. An upload that is being finished has up to
// three names, and is recognized by them being the same file. One of them may
// look like a file of the user's.
func groupLinks(files []leftoverFile) (groups [][]leftoverFile, unknown int) {
	type identity struct {
		size    int64
		modTime int64
	}
	candidates := make(map[identity][]int)
	add := func(file leftoverFile) bool {
		id := identity{file.info.Size(), file.info.ModTime().UnixNano()}
		for _, at := range candidates[id] {
			if os.SameFile(groups[at][0].info, file.info) {
				groups[at] = append(groups[at], file)
				return true
			}
		}
		if file.own {
			candidates[id] = append(candidates[id], len(groups))
			groups = append(groups, []leftoverFile{file})
		}
		return file.own
	}
	// Own files first. The others, of which there may be very many, are only
	// compared with those.
	for _, own := range []bool{true, false} {
		for _, file := range files {
			if file.own == own && !add(file) {
				unknown++
			}
		}
	}
	return groups, unknown
}

// encryptLinks encrypts a file and points its other names to the result. If it
// is interrupted, the names left over are encrypted by the next start.
func encryptLinks(links []leftoverFile, key []byte) error {
	first := links[0].path
	if err := encryptedfile.EncryptFileInPlace(first, key); err != nil {
		return err
	}
	for _, link := range links[1:] {
		replacement := filepath.Join(filepath.Dir(link.path), ".gooru-link-"+rand.Text())
		if err := os.Link(first, replacement); err != nil {
			return err
		}
		if err := os.Rename(replacement, link.path); err != nil {
			_ = os.Remove(replacement)
			return err
		}
	}
	return nil
}
