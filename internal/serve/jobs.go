package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	core "gooru.local/gooru"
	"gooru.local/types"
)

const (
	workFiles = "files"
	workBytes = "bytes"
	// How often a running job saves its progress.
	jobSaveInterval = time.Second
	// A job that started by itself is shown once it has taken this long.
	jobQuietTime = 3 * time.Second
	// How often a job is asked again to start if it was running.
	jobWakeRetry = 2 * time.Second
	// Files can come and go while a job runs, so they are counted again.
	jobRecount = 10 * time.Second
)

// job is a kind of background work that goes through files of the library which
// need something. Everything else is the same for all of them: batches, progress,
// retries, continuing after a restart, and stopping. To add one, define it and
// list it in newJobs.
type job struct {
	core.BackgroundJob
	id          string // in the API
	title       string
	description string
	icon        string // a name of the web interface's Icon component
	client      *core.Client

	enabled func() bool // nil if it always is

	// Something to get ready before the first file, in bytes. Optional.
	prepareStage string
	prepared     func() bool
	prepare      func(ctx context.Context, progress func(done, total int64)) error

	stage string // while it goes through files
	batch int
	// pending lists files that need work, after a location. A file that is still
	// listed after it was processed must not be listed for its own location.
	pending func(after int64, limit int) ([]types.FileInfo, error)
	count   func(after int64) (int, error)
	// process does the work for a file. An error of unreadable counts the file as
	// failed; after any other error the batch is tried again.
	process    func(ctx context.Context, file types.FileInfo) error
	retry      func() error // makes files that failed pending again. Optional.
	afterBatch func()       // optional

	running sync.Mutex // held while a batch runs

	mu        sync.Mutex
	operation string             // that runs
	cancel    context.CancelFunc // stops its batch
	report    *jobReport         // of its batch
	since     time.Time          // when its first batch started
	counted   time.Time
	failure   string
	waking    bool
}

type jobs []*job

func newJobs(s *Server) jobs {
	library, ok := s.backgroundContent.(*GooruLibrary)
	if !ok || library.client == nil {
		return nil
	}
	list := jobs{newMediaMetadataJob(s, library)}
	if s.smartSearch.job != nil {
		list = append(list, s.smartSearch.job)
	}
	return list
}

func (list jobs) byKind(kind string) *job {
	for _, j := range list {
		if j.Kind == kind {
			return j
		}
	}
	return nil
}

func (list jobs) byID(id string) *job {
	for _, j := range list {
		if j.id == id && j.on() {
			return j
		}
	}
	return nil
}

type unreadableError struct{ error }

func (e unreadableError) Unwrap() error { return e.error }

// unreadable marks an error that concerns only the file at hand.
func unreadable(err error) error { return unreadableError{err} }

func (j *job) on() bool {
	return j != nil && (j.enabled == nil || j.enabled())
}

// start runs the job because a user wants it, also after it was stopped.
func (j *job) start() (bool, error) {
	j.setFailure(nil)
	if j.retry != nil {
		if err := j.retry(); err != nil {
			return false, err
		}
	}
	started, err := j.client.StartBackgroundJob(j.BackgroundJob, false)
	if err != nil || started {
		return started, err
	}
	// It is running because of new files, maybe hidden.
	operation, found, err := j.client.ActiveBackgroundJob(j.Kind)
	if err == nil && found && !operation.Visible {
		err = j.client.SetBackgroundOperationVisible(operation.ID, true)
	}
	return false, err
}

// stop cancels the job, and keeps it from starting by itself.
func (j *job) stop(operationID string) (bool, error) {
	// First, so that a new file cannot start it in between.
	if err := j.client.SetBackgroundJobStopped(j.Kind, true); err != nil {
		return false, err
	}
	// The progress of a canceled operation cannot change any more.
	j.mu.Lock()
	report := j.report
	j.mu.Unlock()
	if report != nil && report.operation == operationID {
		report.save()
	}
	canceled, err := j.client.CancelBackgroundOperation(operationID)
	if err != nil || !canceled {
		return false, errors.Join(err, j.client.SetBackgroundJobStopped(j.Kind, false))
	}
	j.interrupt(operationID)
	return true, nil
}

// interrupt ends the running batch, if it belongs to the operation or none is given.
func (j *job) interrupt(operationID string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.cancel != nil && (operationID == "" || operationID == j.operation) {
		j.cancel()
	}
}

// recover continues after a restart of the server.
func (j *job) recover() error {
	if !j.on() {
		return nil
	}
	if j.retry != nil {
		if err := j.retry(); err != nil {
			return err
		}
	}
	return j.startIfNeeded()
}

// wake starts the job if there is something to do.
func (j *job) wake() {
	if !j.on() {
		return
	}
	if err := j.startIfNeeded(); err != nil {
		slog.Error("failed to start background job", "job", j.id, "error", err)
	}
}

func (j *job) startIfNeeded() error {
	if stopped, err := j.client.BackgroundJobStopped(j.Kind); err != nil || stopped {
		return err
	}
	_, active, err := j.client.ActiveBackgroundJob(j.Kind)
	if err != nil {
		return err
	}
	if active {
		// It may have looked for files for the last time.
		j.wakeLater()
		return nil
	}
	if j.prepare == nil || j.prepared() {
		files, err := j.pending(0, 1)
		if err != nil || len(files) == 0 {
			return err
		}
	}
	_, err = j.client.StartBackgroundJob(j.BackgroundJob, true)
	return err
}

func (j *job) wakeLater() {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.waking {
		return
	}
	j.waking = true
	time.AfterFunc(jobWakeRetry, func() {
		j.mu.Lock()
		j.waking = false
		j.mu.Unlock()
		j.wake()
	})
}

func (j *job) setFailure(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.failure = ""
	if err != nil {
		j.failure = err.Error()
	}
}

// lastFailure says why the last batch failed, if it did.
func (j *job) lastFailure() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.failure
}

// handle runs one batch.
func (j *job) handle(ctx context.Context, task core.BackgroundTask) error {
	j.running.Lock()
	defer j.running.Unlock()
	if !j.on() {
		return nil
	}
	after, err := core.BackgroundJobCursor(task)
	if err != nil {
		return err
	}
	operation, found, err := j.client.GetBackgroundOperation(task.OperationID)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("job %s has no operation", j.id)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	j.mu.Lock()
	first := j.operation != operation.ID
	if first {
		j.operation, j.since, j.counted = operation.ID, time.Now(), time.Time{}
	}
	j.cancel = cancel
	since := j.since
	j.mu.Unlock()
	if first {
		if err := j.client.DeleteHiddenFinishedBackgroundOperations(j.Kind); err != nil {
			return err
		}
	}

	report := newJobReport(j.client, operation, since)
	j.mu.Lock()
	j.report = report
	j.mu.Unlock()
	more, err := j.runBatch(ctx, task, after, report)
	report.close()
	if !more && err == nil {
		j.mu.Lock()
		j.operation = ""
		j.mu.Unlock()
	}
	switch {
	case !j.on():
		return nil // turned off meanwhile
	case ctx.Err() != nil:
		return ctx.Err()
	}
	j.setFailure(err)
	if err != nil {
		report.show()
		return err
	}
	if j.afterBatch != nil {
		j.afterBatch()
	}
	return nil
}

func (j *job) runBatch(ctx context.Context, task core.BackgroundTask, after int64, report *jobReport) (more bool, err error) {
	work := report.work
	if work.Stage != j.stage {
		work = core.BackgroundWork{Stage: j.stage, Unit: workFiles}
	}
	if j.prepare != nil && !j.prepared() {
		report.set(core.BackgroundWork{Stage: j.prepareStage, Unit: workBytes})
		if err := j.prepare(ctx, func(done, total int64) {
			report.set(core.BackgroundWork{Stage: j.prepareStage, Unit: workBytes, Done: done, Total: total})
		}); err != nil {
			return false, err
		}
	}
	// One more tells whether there is another batch.
	files, err := j.pending(after, j.batch+1)
	if err != nil {
		return false, err
	}
	if after == 0 {
		work.Failed = 0 // they are tried again
	}
	known := work.Done + work.Failed + int64(len(files))
	if after == 0 || time.Since(j.counted) > jobRecount {
		left, err := j.count(after)
		if err != nil {
			return false, err
		}
		j.counted = time.Now()
		work.Total = work.Done + work.Failed + int64(left)
	}
	work.Total = max(work.Total, known)
	report.set(work)

	more = len(files) > j.batch
	files = files[:min(len(files), j.batch)]
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		err := j.process(ctx, file)
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		if errors.As(err, &unreadableError{}) {
			// The error can hold a path, which is private.
			slog.Warn("background job skipped a file", "job", j.id, "file_id", file.PublicID)
			slog.Debug("background job skipped a file", "file_id", file.PublicID, "error", err)
			work.Failed++
		} else if err != nil {
			return false, err
		} else {
			work.Done++
		}
		report.set(work)
	}
	if !more {
		work.Total = work.Done + work.Failed
		report.set(work)
		return false, nil
	}
	return true, j.client.ContinueBackgroundJob(j.BackgroundJob, task, files[len(files)-1].ID)
}

// jobReport saves the progress of a batch now and then.
type jobReport struct {
	client    *core.Client
	operation string
	since     time.Time

	mu    sync.Mutex
	work  core.BackgroundWork
	saved core.BackgroundWork

	visible bool // not used at the same time by the ticker and the batch

	end  chan struct{}
	done chan struct{}
}

func newJobReport(client *core.Client, operation core.BackgroundOperationState, since time.Time) *jobReport {
	r := &jobReport{
		client: client, operation: operation.ID, since: since,
		work: operation.Work, saved: operation.Work, visible: operation.Visible,
		end: make(chan struct{}), done: make(chan struct{}),
	}
	go func() {
		defer close(r.done)
		ticker := time.NewTicker(jobSaveInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				r.save()
				if time.Since(r.since) >= jobQuietTime {
					r.show()
				}
			case <-r.end:
				r.save()
				return
			}
		}
	}()
	return r
}

func (r *jobReport) set(work core.BackgroundWork) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.work = work
}

func (r *jobReport) close() {
	close(r.end)
	<-r.done
}

func (r *jobReport) save() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.work == r.saved {
		return
	}
	if err := r.client.SetBackgroundWork(r.operation, r.work); err != nil {
		slog.Warn("failed to save the progress of a background job", "error", err)
		return
	}
	r.saved = r.work
}

// show lists an operation that was hidden so far.
func (r *jobReport) show() {
	if r.visible {
		return
	}
	if err := r.client.SetBackgroundOperationVisible(r.operation, true); err != nil {
		slog.Warn("failed to show a background job", "error", err)
		return
	}
	r.visible = true
}
