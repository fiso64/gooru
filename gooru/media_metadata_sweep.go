package gooru

import (
	"fmt"
	"strings"

	"gooru.local/types"
)

const (
	// BackgroundMediaMetadataSweepOperationKind is the job that reads the size,
	// length and so on of new files.
	BackgroundMediaMetadataSweepOperationKind = "media.metadata-sweep"
	// BackgroundMediaMetadataSweepTaskKind is handled by the server media worker.
	BackgroundMediaMetadataSweepTaskKind = "media.metadata-sweep"
	// BackgroundMediaMetadataResourceClass serializes metadata extraction with
	// other media work such as thumbnail generation.
	BackgroundMediaMetadataResourceClass = "media"
	mediaMetadataRegistrationInputKey     = "registration"
)

// MediaMetadataJob is started by the registration of files.
var MediaMetadataJob = BackgroundJob{
	Kind:          BackgroundMediaMetadataSweepOperationKind,
	ResourceClass: BackgroundMediaMetadataResourceClass,
	Subject:       "media-metadata",
}

func mediaMetadataRegistrationHook(event FileRegistrationEvent) ([]BackgroundTaskRequest, error) {
	return mediaMetadataRegistrationTasksForOperation(len(event.ContentHashes) > 0, event.OperationID)
}

func mediaMetadataRegistrationTasks(hasRegistrations bool) ([]BackgroundTaskRequest, error) {
	return mediaMetadataRegistrationTasksForOperation(hasRegistrations, "")
}

func mediaMetadataRegistrationTasksForOperation(hasRegistrations bool, operationID string) ([]BackgroundTaskRequest, error) {
	if !hasRegistrations {
		return nil, nil
	}
	wake, err := newMediaMetadataSweepTaskRequest()
	if err != nil {
		return nil, err
	}
	operationID = strings.TrimSpace(operationID)
	if operationID != "" {
		wake.OperationID = operationID
	} else {
		wake.Operation = &BackgroundOperationRequest{
			Kind:      BackgroundMediaMetadataSweepOperationKind,
			Automatic: true,
		}
		wake.OperationBinding = BackgroundOperationReuseActive
	}
	wake.CoalescePendingEquivalent = true
	wake.InputKey = mediaMetadataRegistrationInputKey
	return []BackgroundTaskRequest{wake}, nil
}

func newMediaMetadataSweepTaskRequest() (BackgroundTaskRequest, error) {
	wakeID, err := newBackgroundWorkID("media-metadata-wake")
	if err != nil {
		return BackgroundTaskRequest{}, fmt.Errorf("build media metadata sweep wake: %w", err)
	}
	return MediaMetadataJob.task(wakeID), nil
}

func (c *Client) ListPendingMediaMetadataFiles(afterLocationID int64, limit int) ([]types.FileInfo, error) {
	return c.store.ListPendingMediaMetadataFiles(afterLocationID, limit)
}

func (c *Client) CountPendingMediaMetadataFiles(afterLocationID int64) (int, error) {
	return c.store.CountPendingMediaMetadataFiles(afterLocationID)
}

func (c *Client) UpsertMediaMetadataForLocation(locationID int64, expectedHash, expectedPath string, meta types.MediaMetadata) (bool, error) {
	return c.store.UpsertMediaMetadataForLocation(locationID, expectedHash, expectedPath, meta)
}
