package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"gooru.local/types"
)

// fileReplaceDirName holds one directory per replacement in progress, at the
// root of the upload target. Beside the new content, it keeps hard links to
// the files a replacement of plain files touches, so that one interrupted by a
// crash can be completed or undone at the next start:
//
//	<public id>.<random>/content     the new content while it arrives
//	<public id>.<random>/old/<name>  the file as it was
//	<public id>.<random>/new/<name>  the new file, only when its name changes
//
// Encrypted files need none of this: their new content gets a storage path of
// its own, and startup removes storage that the database does not refer to.
const fileReplaceDirName = ".gooru-replace"

var (
	errFileChanged      = errors.New("the file has changed since it was opened")
	errReplaceNameTaken = errors.New("another file already has the new name")
)

type duplicateContentError struct{ name string }

func (e *duplicateContentError) Error() string {
	return fmt.Sprintf("the same content is already in the library as %q", e.name)
}

type fileReplacement struct {
	publicID string
	// expectedHash is the content the client means to replace.
	expectedHash string
	// extension is the one of the new content, or empty to keep the current one.
	extension      string
	allowDuplicate bool
}

func isFileContentReplacement(r *http.Request) bool {
	return r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/api/v1/files/") && strings.HasSuffix(r.URL.Path, "/content")
}

func (s *Server) handleReplaceFileContent(w http.ResponseWriter, r *http.Request, publicID string) {
	if !s.requireAdmin(w, r) {
		return
	}
	library, ok := s.backgroundContent.(*GooruLibrary)
	if !ok || library == nil {
		writeError(w, http.StatusServiceUnavailable, "service_unavailable", "file mutation service is not configured", nil)
		return
	}
	replacement := fileReplacement{
		publicID:       publicID,
		expectedHash:   strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), `"`),
		extension:      strings.TrimSpace(r.URL.Query().Get("extension")),
		allowDuplicate: r.URL.Query().Get("allow_duplicate") == "true",
	}
	if replacement.expectedHash == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "If-Match must name the content_id being replaced", nil)
		return
	}
	if replacement.extension != "" && (filepath.Ext("x"+replacement.extension) != replacement.extension || len(replacement.extension) < 2 || strings.ContainsAny(replacement.extension, "/\\\x00")) {
		writeError(w, http.StatusBadRequest, "invalid_request", "extension must look like .png", nil)
		return
	}

	file, err := s.replaceFileContent(r, library, replacement)
	var duplicate *duplicateContentError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, s.fileDTO(r.Context(), file, true))
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "file not found", nil)
	case errors.Is(err, ErrFileNotManaged):
		writeError(w, http.StatusConflict, "file_not_managed", "only files in an upload folder can be replaced", nil)
	case errors.Is(err, errFileChanged):
		writeError(w, http.StatusPreconditionFailed, "content_changed", errFileChanged.Error(), nil)
	case errors.Is(err, errReplaceNameTaken):
		writeError(w, http.StatusConflict, "name_conflict", errReplaceNameTaken.Error(), nil)
	case errors.As(err, &duplicate):
		writeError(w, http.StatusConflict, "duplicate_content", duplicate.Error(), nil)
	case errors.Is(err, errUploadTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "the new content exceeds the configured size limit", nil)
	default:
		slog.Error("failed to replace file content", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to replace the file", nil)
	}
}

func (s *Server) replaceFileContent(r *http.Request, library *GooruLibrary, replacement fileReplacement) (types.FileInfo, error) {
	ctx := r.Context()
	// Refuse before receiving a large body; checked again once it has arrived.
	file, managedPath, err := s.replaceableFile(ctx, replacement)
	if err != nil {
		return types.FileInfo{}, err
	}
	root, ok, err := managedUploadTargetRoot(s.config().Uploads.Targets, managedPath)
	if err != nil {
		return types.FileInfo{}, err
	}
	if !ok {
		return types.FileInfo{}, ErrFileNotManaged
	}
	stagingDir, err := s.stageFileReplacement(r, root, replacement.publicID)
	if stagingDir != "" {
		defer os.RemoveAll(stagingDir)
	}
	if err != nil {
		return types.FileInfo{}, err
	}
	stagedPath := filepath.Join(stagingDir, "content")

	source, size, modTime, err := library.openUploadAnalysisSource(stagedPath)
	if err != nil {
		return types.FileInfo{}, err
	}
	hash, err := library.client.HashContent(source, size)
	_ = source.Close()
	if err != nil {
		return types.FileInfo{}, fmt.Errorf("hash new content: %w", err)
	}

	s.fileReplaceMu.Lock()
	defer s.fileReplaceMu.Unlock()
	if err := ctx.Err(); err != nil {
		return types.FileInfo{}, err
	}
	// From here on the replacement finishes even if the client disconnects.
	ctx = context.WithoutCancel(ctx)
	file, managedPath, err = s.replaceableFile(ctx, replacement)
	if err != nil {
		return types.FileInfo{}, err
	}
	next := types.LocationInfo{
		Path:      replacementPath(file.Path, replacement.extension),
		Hash:      hash,
		Size:      size,
		ModTime:   modTime,
		Extension: filepath.Ext(replacementPath(file.Path, replacement.extension)),
	}
	// An equal hash does not mean equal content: large files may be identified by
	// samples of it. So this goes on in that case too.
	if !replacement.allowDuplicate {
		others, err := library.client.GetFileInfosByContentHash(hash)
		if err != nil {
			return types.FileInfo{}, err
		}
		for _, other := range others {
			if other.ID != file.ID {
				return types.FileInfo{}, &duplicateContentError{name: filepath.Base(other.Path)}
			}
		}
	}
	if next.Path != file.Path {
		taken, err := library.client.GetFileInfosByPaths([]string{next.Path})
		if err != nil {
			return types.FileInfo{}, err
		}
		if len(taken) > 0 {
			return types.FileInfo{}, errReplaceNameTaken
		}
	}

	update := func() error {
		return library.client.ReplaceLocationContent(file.Hash, file.Path, next)
	}
	if library.encryption.Enabled {
		next.StoragePath, err = OpaqueManagedStoragePathForTargets(library.managedTargets, file.Path, "", nil)
		if err != nil {
			return types.FileInfo{}, err
		}
		err = swapStorage(stagedPath, next.StoragePath, managedPath, update)
	} else {
		err = swapPlainFile(stagingDir, managedPath, filepath.Base(next.Path), update)
	}
	if err != nil {
		return types.FileInfo{}, err
	}

	file, err = s.getFileByPublicID(ctx, replacement.publicID)
	if err != nil {
		return types.FileInfo{}, err
	}
	// The content is in place; a file whose dimensions cannot be read is only
	// missing those, as after an upload.
	if err := library.cacheMediaMetadataForFile(ctx, file, ""); err != nil {
		slog.Warn("failed to read metadata of replaced file", "error", err)
		return file, nil
	}
	return s.getFileByPublicID(ctx, replacement.publicID)
}

// replaceableFile returns the file and the path that stores it.
func (s *Server) replaceableFile(ctx context.Context, replacement fileReplacement) (types.FileInfo, string, error) {
	file, err := s.getFileByPublicID(ctx, replacement.publicID)
	if err != nil {
		return types.FileInfo{}, "", err
	}
	managedPath, ok := s.managedDeleteCandidatePath(fileStoragePath(file))
	if !ok {
		return types.FileInfo{}, "", ErrFileNotManaged
	}
	if file.Hash != replacement.expectedHash {
		return types.FileInfo{}, "", errFileChanged
	}
	return file, managedPath, nil
}

// replacementPath keeps the name of a file and takes over the extension of its
// new content, unless both stand for the same type (.jpg and .JPEG).
func replacementPath(path, extension string) string {
	current := filepath.Ext(path)
	if extension == "" || strings.EqualFold(extension, current) {
		return path
	}
	if currentType := mediaTypeForPath(path); currentType != "application/octet-stream" && currentType == mediaTypeForPath("x"+extension) {
		return path
	}
	return strings.TrimSuffix(path, current) + strings.ToLower(extension)
}

// stageFileReplacement writes the request body to a new staging directory. The
// caller removes the directory if one is returned.
func (s *Server) stageFileReplacement(r *http.Request, root, publicID string) (string, error) {
	parent := filepath.Join(root, fileReplaceDirName)
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", fmt.Errorf("prepare file replacement: %w", err)
	}
	dir, err := os.MkdirTemp(parent, publicID+".")
	if err != nil {
		return "", fmt.Errorf("prepare file replacement: %w", err)
	}
	for _, name := range []string{"old", "new"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0o700); err != nil {
			return dir, fmt.Errorf("prepare file replacement: %w", err)
		}
	}
	dst, err := os.OpenFile(filepath.Join(dir, "content"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		return dir, fmt.Errorf("prepare file replacement: %w", err)
	}
	_, err = s.persistUploadedFile(dst, r.Body)
	if err == nil {
		// The old content is removed soon, so the new one must really be on disk.
		err = dst.Sync()
	}
	return dir, errors.Join(err, dst.Close())
}

// swapStorage gives the content a new storage path and removes the old one
// once the database refers to the new one.
func swapStorage(stagedPath, newPath, oldPath string, update func() error) error {
	if err := os.Rename(stagedPath, newPath); err != nil {
		return fmt.Errorf("store new content: %w", err)
	}
	if err := update(); err != nil {
		_ = os.Remove(newPath)
		return err
	}
	if err := os.Remove(oldPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("failed to remove replaced content", "error", err)
	}
	return nil
}

// swapPlainFile puts the staged content where the file is, or beside it if the
// name changes, and undoes that if the database cannot be updated.
func swapPlainFile(stagingDir, path, newName string, update func() error) error {
	stagedPath := filepath.Join(stagingDir, "content")
	oldLink := filepath.Join(stagingDir, "old", filepath.Base(path))
	hadOld := true
	if info, err := os.Stat(path); err == nil {
		if err := os.Chmod(stagedPath, info.Mode().Perm()); err != nil {
			return fmt.Errorf("keep file permissions: %w", err)
		}
		if err := os.Link(path, oldLink); err != nil {
			return fmt.Errorf("keep old content: %w", err)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		hadOld = false
	} else {
		return err
	}

	if newName == filepath.Base(path) {
		if err := os.Rename(stagedPath, path); err != nil {
			return fmt.Errorf("store new content: %w", err)
		}
		err := update()
		if err == nil {
			return nil
		}
		restore := os.Remove
		if hadOld {
			restore = func(path string) error { return os.Rename(oldLink, path) }
		}
		if restoreErr := restore(path); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("restore old content: %w", restoreErr))
		}
		return err
	}

	newLink := filepath.Join(stagingDir, "new", newName)
	if err := os.Rename(stagedPath, newLink); err != nil {
		return fmt.Errorf("store new content: %w", err)
	}
	newPath := filepath.Join(filepath.Dir(path), newName)
	if err := os.Link(newLink, newPath); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errReplaceNameTaken
		}
		return fmt.Errorf("store new content: %w", err)
	}
	if err := update(); err != nil {
		return errors.Join(err, os.Remove(newPath))
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		slog.Warn("failed to remove replaced file", "error", err)
	}
	return nil
}

// recoverFileReplacements completes or undoes replacements that a crash
// interrupted. It runs before the server accepts requests.
func (s *Server) recoverFileReplacements() {
	library, ok := s.backgroundContent.(*GooruLibrary)
	if !ok || library == nil {
		return
	}
	for _, target := range s.config().Uploads.Targets {
		if strings.TrimSpace(target.Path) == "" {
			continue
		}
		parent := filepath.Join(target.Path, fileReplaceDirName)
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			dir := filepath.Join(parent, entry.Name())
			if !library.encryption.Enabled {
				if err := s.recoverFileReplacement(library, dir); err != nil {
					slog.Error("failed to recover an interrupted file replacement", "directory", dir, "error", err)
					continue
				}
			}
			if err := os.RemoveAll(dir); err != nil {
				slog.Warn("failed to remove file replacement staging", "error", err)
			}
		}
		_ = os.Remove(parent)
	}
}

func (s *Server) recoverFileReplacement(library *GooruLibrary, dir string) error {
	oldLink, err := onlyEntry(filepath.Join(dir, "old"))
	if err != nil || oldLink == "" {
		return err // Nothing was changed yet.
	}
	newLink, err := onlyEntry(filepath.Join(dir, "new"))
	if err != nil {
		return err
	}
	base := filepath.Base(dir)
	publicID := base
	if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
		publicID = base[:dot]
	}
	file, err := s.getFileByPublicID(context.Background(), publicID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	folder, err := canonicalExistingPath(filepath.Dir(file.Path))
	if err != nil {
		return err
	}
	if newLink != "" {
		// The database already has the new name, or still the old one. The file
		// with the other name is the one to remove.
		leftover := newLink
		if filepath.Base(file.Path) == filepath.Base(newLink) {
			leftover = oldLink
		}
		return removeIfSameFile(filepath.Join(folder, filepath.Base(leftover)), leftover)
	}

	path := filepath.Join(folder, filepath.Base(oldLink))
	source, size, _, err := library.openUploadAnalysisSource(path)
	if err == nil {
		var hash string
		hash, err = library.client.HashContent(source, size)
		_ = source.Close()
		if err == nil && hash == file.Hash {
			return nil
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(oldLink, path)
}

func onlyEntry(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) || (err == nil && len(entries) == 0) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, entries[0].Name()), nil
}

func removeIfSameFile(path, link string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	linkInfo, err := os.Lstat(link)
	if err != nil {
		return err
	}
	if !os.SameFile(info, linkInfo) {
		return nil
	}
	return os.Remove(path)
}
