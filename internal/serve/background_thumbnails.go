package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	core "gooru.local/gooru"
	"gooru.local/types"
)

const (
	backgroundThumbnailTaskKind      = "media.thumbnail"
	backgroundThumbnailResourceClass = core.BackgroundMediaMetadataResourceClass
)

type contentHashLibrary interface {
	GetFileByContentHash(context.Context, string) (types.FileInfo, error)
}

func (m *MediaService) browsingThumbnailSpec(file types.FileInfo) (size int, format string, relativePath string, ok bool) {
	if m == nil || len(m.mediaConfig().ThumbnailSizes) == 0 || m.thumbnailer == nil {
		return 0, "", "", false
	}
	mediaKind := mediaKindForType(mediaTypeForPath(file.Path))
	if mediaKind != "photo" && mediaKind != "gif" && mediaKind != "video" && !strings.EqualFold(filepath.Ext(file.Path), ".cbz") {
		return 0, "", "", false
	}
	size = m.mediaConfig().ThumbnailSizes[0]
	format = strings.ToLower(strings.TrimSpace(m.mediaConfig().ThumbnailFormat))
	if format == "" {
		format = "jpeg"
	}
	return size, format, m.derivativeRelativePath(file, "thumbnail", size, format), true
}

func (m *MediaService) backgroundTaskRequests(location types.LocationInfo) []core.BackgroundTaskRequest {
	file := types.FileInfo{Path: location.Path, Hash: location.Hash}
	_, _, inputKey, ok := m.browsingThumbnailSpec(file)
	if !ok {
		return nil
	}
	return []core.BackgroundTaskRequest{{
		DedupeKey:     "thumbnail:" + inputKey,
		Kind:          backgroundThumbnailTaskKind,
		SubjectKind:   "content",
		SubjectID:     location.Hash,
		InputKey:      inputKey,
		ResourceClass: backgroundThumbnailResourceClass,
		MaxAttempts:   5,
	}}
}

func (m *MediaService) ensureBrowsingThumbnail(file types.FileInfo) error {
	artifact, err := m.browsingThumbnail(file)
	if errors.Is(err, errNoBrowsingThumbnail) {
		return nil
	}
	if err != nil {
		return err
	}
	return artifact.Close()
}

var errNoBrowsingThumbnail = errors.New("files of this kind have no thumbnail")

// browsingThumbnail returns the thumbnail that the grid shows. The caller closes it.
func (m *MediaService) browsingThumbnail(file types.FileInfo) (*derivativeArtifact, error) {
	size, format, relativePath, ok := m.browsingThumbnailSpec(file)
	if !ok {
		return nil, errNoBrowsingThumbnail
	}
	if m.derivativeStoreErr != nil {
		return nil, m.derivativeStoreErr
	}
	if m.derivatives == nil {
		return nil, fmt.Errorf("media derivative store is not configured")
	}
	return m.derivatives.GetOrGenerate(relativePath, func(dst io.Writer) error {
		release, err := m.acquireGenerationSlot(context.Background())
		if err != nil {
			return err
		}
		defer release()
		return m.generateDerivative(file, dst, size, format, "thumbnail")
	})
}

func (s *Server) backgroundThumbnailHandler(ctx context.Context, task core.BackgroundTask) error {
	if s.backgroundContent == nil {
		return fmt.Errorf("content hash lookup is not configured")
	}
	if task.SubjectKind != "content" || strings.TrimSpace(task.SubjectID) == "" {
		return fmt.Errorf("thumbnail task has invalid content identity")
	}
	file, err := s.backgroundContent.GetFileByContentHash(ctx, task.SubjectID)
	if errors.Is(err, core.ErrContentNotTracked) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.media.ensureBrowsingThumbnail(file)
}

func (s *Server) NewBackgroundRuntime(client *core.Client, workerID string) (BackgroundRuntime, error) {
	if client == nil {
		return nil, fmt.Errorf("background client is required")
	}
	if err := recoverBackgroundOperationReservations(client, s.config().Uploads.Targets); err != nil {
		return nil, err
	}
	if _, err := client.EnsureMediaMetadataSweep(); err != nil {
		return nil, fmt.Errorf("recover media metadata sweep: %w", err)
	}
	mediaRuntime, err := client.NewBackgroundRuntime(core.BackgroundWorkerConfig{
		ResourceClass: backgroundThumbnailResourceClass,
		WorkerID:      workerID + "-media",
		Handlers: map[string]core.BackgroundTaskHandler{
			backgroundThumbnailTaskKind:                   s.backgroundThumbnailHandler,
			backgroundMediaMetadataTaskKind:               s.backgroundMediaMetadataHandler,
			core.BackgroundMediaMetadataSweepTaskKind:     s.backgroundMediaMetadataSweepHandler,
		},
	})
	if err != nil {
		return nil, err
	}
	storageRuntime, err := client.NewBackgroundRuntime(core.BackgroundWorkerConfig{
		ResourceClass: backgroundFileRemovalResourceClass,
		WorkerID:      workerID + "-storage",
		Handlers: map[string]core.BackgroundTaskHandler{
			backgroundFileRemovalTaskKind:        s.backgroundFileRemovalHandler,
			backgroundFileRemovalCleanupTaskKind: s.backgroundFileRemovalCleanupHandler(client),
		},
	})
	if err != nil {
		return nil, err
	}
	uploadRuntime, err := client.NewBackgroundRuntime(core.BackgroundWorkerConfig{
		ResourceClass: backgroundUploadResourceClass,
		WorkerID:      workerID + "-upload",
		Handlers: map[string]core.BackgroundTaskHandler{
			backgroundUploadTaskKind:        s.backgroundUploadHandler(client),
			backgroundUploadCleanupTaskKind: s.backgroundUploadCleanupHandlerV2(client),
		},
	})
	if err != nil {
		return nil, err
	}
	metadataRuntime, err := client.NewBackgroundRuntime(core.BackgroundWorkerConfig{
		ResourceClass: core.BackgroundTagMutationResourceClass,
		WorkerID:      workerID + "-metadata",
		Handlers: map[string]core.BackgroundTaskHandler{
			core.BackgroundTagMutationTaskKind: s.backgroundTagMutationHandler,
		},
	})
	if err != nil {
		return nil, err
	}
	smartRuntime, err := client.NewBackgroundRuntime(core.BackgroundWorkerConfig{
		ResourceClass: core.BackgroundEmbeddingResourceClass,
		WorkerID:      workerID + "-smart-search",
		Handlers: map[string]core.BackgroundTaskHandler{
			core.BackgroundEmbeddingTaskKind: s.smartSearch.handleTask,
		},
	})
	if err != nil {
		return nil, err
	}
	if s.smartSearch.enabled() {
		if err := s.smartSearch.recover(); err != nil {
			return nil, fmt.Errorf("resume smart search indexing: %w", err)
		}
	}
	return multiBackgroundRuntime{runtimes: []BackgroundRuntime{mediaRuntime, storageRuntime, uploadRuntime, metadataRuntime, smartRuntime}}, nil
}
