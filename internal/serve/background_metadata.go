package serve

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	core "gooru.local/gooru"
	"gooru.local/types"
)

const (
	// backgroundMediaMetadataTaskKind is retained for persisted
	// upload.metadata-finalize tasks created by older versions. New uploads use
	// the library-wide metadata sweep instead.
	backgroundMediaMetadataTaskKind = "upload.metadata-finalize"
)

type deferUploadMediaMetadataContextKey struct{}

func withDeferredUploadMediaMetadata(ctx context.Context) context.Context {
	return context.WithValue(ctx, deferUploadMediaMetadataContextKey{}, true)
}

func uploadMediaMetadataDeferred(ctx context.Context) bool {
	deferred, _ := ctx.Value(deferUploadMediaMetadataContextKey{}).(bool)
	return deferred
}

func (l *GooruLibrary) mediaMetadataForFile(ctx context.Context, file types.FileInfo, analysisPath string) (types.MediaMetadata, error) {
	provider := l.metadata
	if provider == nil {
		provider = BasicMediaMetadataProvider{}
	}
	mediaType := mediaTypeForPath(file.Path)
	mediaKind := mediaKindForType(mediaType)
	metadata, err := l.importedMediaMetadata(ctx, provider, file, analysisPath, mediaType, mediaKind)
	if err != nil {
		return types.MediaMetadata{}, err
	}
	return types.MediaMetadata{
		MediaKind:       mediaKind,
		MimeType:        mediaType,
		ImageWidth:      metadata.ImageWidth,
		ImageHeight:     metadata.ImageHeight,
		VideoWidth:      metadata.VideoWidth,
		VideoHeight:     metadata.VideoHeight,
		DurationSeconds: metadata.VideoDuration,
		FrameCount:      metadata.FrameCount,
		PageCount:       metadata.PageCount,
	}, nil
}

func (l *GooruLibrary) cacheMediaMetadataForFile(ctx context.Context, file types.FileInfo, analysisPath string) error {
	metadata, err := l.mediaMetadataForFile(ctx, file, analysisPath)
	if err != nil {
		return err
	}
	wrote, err := l.client.UpsertMediaMetadataForLocation(file.ID, file.Hash, file.Path, metadata)
	if err != nil {
		return err
	}
	if !wrote {
		return fmt.Errorf("media metadata location %d changed while being processed", file.ID)
	}
	return nil
}

func newMediaMetadataJob(s *Server, library *GooruLibrary) *job {
	return &job{
		BackgroundJob: core.MediaMetadataJob,
		id:            "media-metadata-sweep",
		title:         "Extract media metadata",
		description:   "Read the size, length and page count of files that have none yet.",
		icon:          "photo",
		client:        library.client,
		stage:         "Reading files",
		batch:         64,
		pending:       library.client.ListPendingMediaMetadataFiles,
		count:         library.client.CountPendingMediaMetadataFiles,
		process: func(ctx context.Context, file types.FileInfo) error {
			return processPendingMediaMetadataFile(ctx, library, file)
		},
		// Every registration of files ends here, so this also notices new files
		// that need no metadata.
		afterBatch: func() { s.smartSearch.job.wake() },
	}
}

func preferMediaMetadataCandidate(candidates []types.FileInfo, locationID int64) {
	for i := range candidates {
		if candidates[i].ID != locationID {
			continue
		}
		if i != 0 {
			candidates[0], candidates[i] = candidates[i], candidates[0]
		}
		return
	}
}

func processMediaMetadataCandidates(ctx context.Context, candidates []types.FileInfo, process func(context.Context, types.FileInfo) (bool, error)) error {
	if len(candidates) == 0 {
		return nil
	}
	var firstErr error
	for _, candidate := range candidates {
		if err := ctx.Err(); err != nil {
			return err
		}
		wrote, err := process(ctx, candidate)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if wrote {
			return nil
		}
	}
	if firstErr != nil {
		return firstErr
	}
	return unreadable(errors.New("all media metadata candidate locations changed while being processed"))
}

func processPendingMediaMetadataFile(ctx context.Context, library *GooruLibrary, file types.FileInfo) error {
	candidates, err := library.client.GetFileInfosByContentHash(file.Hash)
	if err != nil {
		return fmt.Errorf("list media metadata locations for content %q: %w", file.Hash, err)
	}
	if len(candidates) == 0 {
		// The content is no longer tracked, so this pending snapshot is obsolete.
		return nil
	}
	preferMediaMetadataCandidate(candidates, file.ID)
	return processMediaMetadataCandidates(ctx, candidates, func(ctx context.Context, candidate types.FileInfo) (bool, error) {
		resolved, err := library.client.ResolveManagedStorage(candidate)
		if err != nil {
			return false, unreadable(fmt.Errorf("resolve media metadata storage for location %d: %w", candidate.ID, err))
		}
		metadata, err := library.mediaMetadataForFile(ctx, resolved, fileStoragePath(resolved))
		if err != nil {
			return false, unreadable(fmt.Errorf("extract media metadata for location %d: %w", candidate.ID, err))
		}
		wrote, err := library.client.UpsertMediaMetadataForLocation(candidate.ID, candidate.Hash, candidate.Path, metadata)
		if err != nil {
			return false, fmt.Errorf("persist media metadata for location %d: %w", candidate.ID, err)
		}
		return wrote, nil
	})
}

// backgroundMediaMetadataHandler consumes legacy upload.metadata-finalize tasks
// that may already exist in upgraded databases. No current producer enqueues new
// tasks of this kind; removing the consumer would strand persisted recovery work.
func (s *Server) backgroundMediaMetadataHandler(ctx context.Context, task core.BackgroundTask) error {
	library, ok := s.backgroundContent.(*GooruLibrary)
	if !ok || library == nil {
		return fmt.Errorf("media metadata library is not configured")
	}
	if task.SubjectKind != "operation" || strings.TrimSpace(task.SubjectID) == "" || task.SubjectID != task.OperationID {
		return fmt.Errorf("media metadata task has invalid operation identity")
	}
	var checkpoint backgroundUploadCheckpoint
	found, err := library.client.GetBackgroundOperationCheckpoint(task.OperationID, &checkpoint)
	if err != nil {
		return err
	}
	if !found || checkpoint.Phase != backgroundUploadPhaseImported || checkpoint.Response == nil {
		return fmt.Errorf("media metadata task is missing imported upload checkpoint")
	}
	for _, uploaded := range checkpoint.Response.Files {
		if uploaded.Status != "imported" {
			continue
		}
		target, err := s.uploadTarget(uploaded.TargetID)
		if err != nil {
			return err
		}
		file, err := library.client.GetFileInfoByPath(filepath.Join(target.Path, uploaded.Name))
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return err
		}
		file, err = library.client.ResolveManagedStorage(file)
		if err != nil {
			return fmt.Errorf("resolve media metadata storage: %w", err)
		}
		if err := library.cacheMediaMetadataForFile(ctx, file, fileStoragePath(file)); err != nil {
			return err
		}
	}
	return nil
}
