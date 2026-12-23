package gooru

import (
	"fmt"
	"strconv"
	"strings"
)

// BackgroundJob is a kind of job that works through the library in batches. Each
// batch is a task, and queues the next one. One job of a kind runs at a time.
type BackgroundJob struct {
	Kind          string // of the operation and its tasks
	ResourceClass string
	Subject       string
}

const backgroundJobCursorPrefix = "after-location:"

func (j BackgroundJob) task(key string) BackgroundTaskRequest {
	return BackgroundTaskRequest{
		DedupeKey:     j.Kind + ":" + key,
		Kind:          j.Kind,
		SubjectKind:   "library",
		SubjectID:     j.Subject,
		InputKey:      key,
		ResourceClass: j.ResourceClass,
		MaxAttempts:   5,
	}
}

// StartBackgroundJob starts a job unless it is already there. An automatic start
// also does nothing after a user has stopped the job, and is hidden at first.
func (c *Client) StartBackgroundJob(job BackgroundJob, automatic bool) (started bool, err error) {
	id, err := newBackgroundWorkID("start")
	if err != nil {
		return false, err
	}
	_, _, started, err = c.createBackgroundOperationWithTasksSingleFlight(BackgroundOperationRequest{
		Kind:      job.Kind,
		Visible:   !automatic,
		Automatic: automatic,
	}, []BackgroundTaskRequest{job.task(id)})
	if err != nil {
		return false, fmt.Errorf("start background job %s: %w", job.Kind, err)
	}
	return started, nil
}

// ContinueBackgroundJob queues the next batch, for files after a location. It
// must be called before the current batch ends, or the job would count as
// finished. Calling it again for the same batch does nothing.
func (c *Client) ContinueBackgroundJob(job BackgroundJob, current BackgroundTask, afterLocationID int64) error {
	if current.OperationID == "" || afterLocationID <= 0 {
		return fmt.Errorf("background job %s cannot continue without an operation and a location", job.Kind)
	}
	cursor := backgroundJobCursorPrefix + strconv.FormatInt(afterLocationID, 10)
	request := job.task(cursor)
	request.DedupeKey = job.Kind + ":" + current.OperationID + ":" + cursor + ":" + current.ID
	request.OperationID = current.OperationID
	_, _, err := c.EnqueueBackgroundTask(request)
	return err
}

// BackgroundJobCursor returns the location after which a batch starts: 0 for the
// first one, whose input is an arbitrary key.
func BackgroundJobCursor(task BackgroundTask) (int64, error) {
	raw, ok := strings.CutPrefix(task.InputKey, backgroundJobCursorPrefix)
	if !ok {
		return 0, nil
	}
	after, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || after <= 0 {
		return 0, fmt.Errorf("invalid background job cursor %q", task.InputKey)
	}
	return after, nil
}

// ActiveBackgroundJob returns the waiting or running job of a kind.
func (c *Client) ActiveBackgroundJob(kind string) (operation BackgroundOperationState, found bool, err error) {
	id, found, err := c.store.FindActiveBackgroundOperationIDByKind(c.store.DB, kind)
	if err != nil || !found {
		return BackgroundOperationState{}, false, err
	}
	return c.GetBackgroundOperation(id)
}

// SetBackgroundJobStopped says whether jobs of a kind may start by themselves.
// Starting one by hand allows it again.
func (c *Client) SetBackgroundJobStopped(kind string, stopped bool) error {
	return c.store.SetBackgroundJobStopped(c.store.DB, kind, stopped)
}

func (c *Client) BackgroundJobStopped(kind string) (bool, error) {
	return c.store.BackgroundJobStopped(c.store.DB, kind)
}

// SetBackgroundWork stores what an active job is doing.
func (c *Client) SetBackgroundWork(operationID string, work BackgroundWork) error {
	active, err := c.store.SetBackgroundWork(operationID, work)
	if err == nil && active {
		c.notifyBackgroundOperationChange()
	}
	return err
}

// DeleteHiddenFinishedBackgroundOperations forgets finished jobs of a kind that
// were never shown.
func (c *Client) DeleteHiddenFinishedBackgroundOperations(kind string) error {
	return c.store.DeleteHiddenFinishedBackgroundOperations(kind)
}
