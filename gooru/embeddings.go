package gooru

import (
	"fmt"

	"gooru.local/types"
)

const (
	// BackgroundEmbeddingOperationKind is the job that prepares the library for
	// smart search.
	BackgroundEmbeddingOperationKind = "media.embed"
	// BackgroundEmbeddingTaskKind handles one batch of files.
	BackgroundEmbeddingTaskKind      = "media.embed"
	BackgroundEmbeddingResourceClass = "smart-search"
)

func embeddingTask(key string) BackgroundTaskRequest {
	return BackgroundTaskRequest{
		DedupeKey:     BackgroundEmbeddingTaskKind + ":" + key,
		Kind:          BackgroundEmbeddingTaskKind,
		SubjectKind:   "library",
		SubjectID:     "embeddings",
		InputKey:      key,
		ResourceClass: BackgroundEmbeddingResourceClass,
		MaxAttempts:   5,
	}
}

// EmbeddingRunning reports whether the job is waiting or running.
func (c *Client) EmbeddingRunning() (bool, error) {
	_, found, err := c.store.FindActiveBackgroundOperationIDByKind(c.store.DB, BackgroundEmbeddingOperationKind)
	return found, err
}

// StartEmbedding starts the job unless it is already there.
func (c *Client) StartEmbedding() (bool, error) {
	id, err := newBackgroundWorkID("embedding")
	if err != nil {
		return false, err
	}
	_, _, created, err := c.createBackgroundOperationWithTasksSingleFlight(BackgroundOperationRequest{
		Kind:    BackgroundEmbeddingOperationKind,
		Visible: true,
	}, []BackgroundTaskRequest{embeddingTask(id)})
	if err != nil {
		return false, fmt.Errorf("start embedding job: %w", err)
	}
	return created, nil
}

// ContinueEmbedding queues the next batch of a running job. It must be called
// before the current batch ends, or the job would count as finished.
func (c *Client) ContinueEmbedding(current BackgroundTask) error {
	request := embeddingTask("after:" + current.ID)
	request.OperationID = current.OperationID
	_, _, err := c.EnqueueBackgroundTask(request)
	return err
}

func (c *Client) ListPendingEmbeddings(model string, limit int) ([]types.FileInfo, error) {
	return c.store.ListPendingEmbeddings(model, limit)
}

func (c *Client) CountEmbeddings(model string) (total, done int, err error) {
	return c.store.CountEmbeddings(model)
}

func (c *Client) PutEmbedding(hash, model string, vector []byte) error {
	return c.store.PutEmbedding(hash, model, vector)
}

func (c *Client) ForgetUnreadableEmbeddings() error { return c.store.ForgetUnreadableEmbeddings() }

func (c *Client) DeleteEmbeddings() error { return c.store.DeleteEmbeddings() }

func (c *Client) ReadEmbeddings(model string, after int64, add func(id int64, hash string, vector []byte)) error {
	return c.store.ReadEmbeddings(model, after, add)
}
