package serve

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	core "gooru.local/gooru"
	"gooru.local/types"
)

// testJob goes through five files that do not exist.
type testJob struct {
	*job
	at      atomic.Int64 // the last file that was processed
	runs    atomic.Int64
	process atomic.Pointer[func(ctx context.Context, id int64) error]
}

func newJobTestServer(t *testing.T) (*Server, *core.Client, *testJob) {
	t.Helper()
	server, client, _ := newReplaceTestServer(t, false)
	fake := &testJob{}
	fake.job = &job{
		BackgroundJob: core.BackgroundJob{Kind: "test.job", ResourceClass: "test", Subject: "files"},
		id:            "test", title: "Test the files", description: "For tests.", icon: "photo",
		client: client, stage: "Testing", batch: 2,
		pending: func(after int64, limit int) ([]types.FileInfo, error) {
			var files []types.FileInfo
			for id := max(after, fake.at.Load()) + 1; id <= 5 && len(files) < limit; id++ {
				files = append(files, types.FileInfo{ID: id})
			}
			return files, nil
		},
		count: func(after int64) (int, error) { return int(5 - max(after, fake.at.Load())), nil },
		process: func(ctx context.Context, file types.FileInfo) error {
			fake.runs.Add(1)
			if process := fake.process.Load(); process != nil {
				if err := (*process)(ctx, file.ID); err != nil {
					return err
				}
			}
			fake.at.Store(file.ID)
			return nil
		},
	}
	server.jobs = append(server.jobs, fake.job)
	runtime, err := client.NewBackgroundRuntime(core.BackgroundWorkerConfig{
		ResourceClass: "test", WorkerID: "test", PollInterval: 5 * time.Millisecond, RetryDelay: 10 * time.Millisecond,
		Handlers: map[string]core.BackgroundTaskHandler{fake.Kind: fake.handle},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = runtime.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })
	return server, client, fake
}

func callJobs(t *testing.T, server *Server, method, path string, status int, out any) {
	t.Helper()
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, authedRequest(method, path))
	if rec.Code != status {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

type shownJob struct {
	ID, Kind, Title, Icon, Status, Outcome string
	AffectedCount                          *int64 `json:"affected_count"`
	FailedCount                            *int64 `json:"failed_count"`
	Work                                   *BackgroundWorkDTO
}

// shownTestJobs lists what the Jobs page shows of the test job, newest first.
func shownTestJobs(t *testing.T, server *Server) []shownJob {
	t.Helper()
	var list struct{ Items []shownJob }
	callJobs(t, server, http.MethodGet, "/api/v1/operations", http.StatusOK, &list)
	var found []shownJob
	for _, item := range list.Items {
		if item.Kind == "test.job" {
			found = append(found, item)
		}
	}
	return found
}

func testJobMenu(t *testing.T, server *Server) MaintenanceJobDTO {
	t.Helper()
	var list MaintenanceJobListResponse
	callJobs(t, server, http.MethodGet, "/api/v1/maintenance-jobs", http.StatusOK, &list)
	for _, item := range list.Items {
		if item.ID == "test" {
			return item
		}
	}
	t.Fatalf("the job is not offered: %+v", list)
	return MaintenanceJobDTO{}
}

func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(8 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("never happened: %s", what)
		}
	}
}

func TestJobStartedByHandCountsFiles(t *testing.T) {
	server, _, job := newJobTestServer(t)
	process := func(_ context.Context, id int64) error {
		if id == 3 {
			return unreadable(errors.New("broken"))
		}
		return nil
	}
	job.process.Store(&process)
	var run MaintenanceJobRunResponse
	callJobs(t, server, http.MethodPost, "/api/v1/maintenance-jobs/test", http.StatusAccepted, &run)
	if !run.Created || !run.Job.Running || run.Job.Name != "Test the files" {
		t.Fatalf("run = %+v", run)
	}
	eventually(t, "the job is done", func() bool {
		jobs := shownTestJobs(t, server)
		return len(jobs) == 1 && jobs[0].Status == "completed"
	})
	got := shownTestJobs(t, server)[0]
	if *got.Work != (BackgroundWorkDTO{Stage: "Testing", Unit: "files", Done: 4, Total: 5, Failed: 1}) {
		t.Fatalf("work = %+v", got.Work)
	}
	if got.Title != "Test the files" || got.Icon != "photo" || got.Outcome != "partial_success" || *got.AffectedCount != 4 || *got.FailedCount != 1 {
		t.Fatalf("job = %+v", got)
	}
	callJobs(t, server, http.MethodPost, "/api/v1/maintenance-jobs/unknown", http.StatusNotFound, nil)
}

func TestQuickAutomaticJobIsNeverShown(t *testing.T) {
	server, client, job := newJobTestServer(t)
	for round := int64(1); round <= 2; round++ {
		job.at.Store(0)
		job.wake()
		eventually(t, "all files are processed", func() bool {
			_, active, err := client.ActiveBackgroundJob(job.Kind)
			return err == nil && !active && job.runs.Load() == 5*round
		})
	}
	if jobs := shownTestJobs(t, server); len(jobs) != 0 {
		t.Fatalf("shown: %+v", jobs)
	}
	all, err := client.ListBackgroundOperations(core.BackgroundOperationListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	kept := 0
	for _, operation := range all {
		if operation.Kind == job.Kind {
			kept++
		}
	}
	if kept != 1 {
		t.Fatalf("%d hidden jobs kept, want only the last", kept)
	}
	job.wake() // nothing to do
	if _, active, _ := client.ActiveBackgroundJob(job.Kind); active {
		t.Fatal("started without files")
	}
}

func TestSlowJobIsShownAndStaysStopped(t *testing.T) {
	server, client, job := newJobTestServer(t)
	var ended atomic.Bool
	goOn := make(chan struct{})
	process := func(ctx context.Context, id int64) error {
		switch id {
		case 4:
			<-goOn
			fallthrough
		case 1, 2, 3:
			return nil
		}
		<-ctx.Done()
		ended.Store(true)
		return ctx.Err()
	}
	job.process.Store(&process)
	job.wake()
	eventually(t, "the job is shown with its progress", func() bool {
		jobs := shownTestJobs(t, server)
		return len(jobs) == 1 && jobs[0].Status == "running" && *jobs[0].Work == BackgroundWorkDTO{Stage: "Testing", Unit: "files", Done: 3, Total: 5}
	})
	if menu := testJobMenu(t, server); !menu.Running || menu.Stopped {
		t.Fatalf("menu = %+v", menu)
	}
	var run MaintenanceJobRunResponse
	if callJobs(t, server, http.MethodPost, "/api/v1/maintenance-jobs/test", http.StatusOK, &run); run.Created {
		t.Fatal("a second job was created")
	}

	id := shownTestJobs(t, server)[0].ID
	close(goOn)
	eventually(t, "the last file is reached", func() bool { return job.runs.Load() == 5 })
	callJobs(t, server, http.MethodDelete, "/api/v1/operations/"+id, http.StatusAccepted, nil)
	if got := shownTestJobs(t, server)[0]; got.Status != "canceled" || got.Work.Done != 4 {
		t.Fatalf("canceled job = %+v, %+v", got, got.Work)
	}
	eventually(t, "the batch ends at once", ended.Load)
	job.process.Store(nil)
	job.wake()
	if err := job.recover(); err != nil { // as after a restart
		t.Fatal(err)
	}
	if _, active, _ := client.ActiveBackgroundJob(job.Kind); active {
		t.Fatal("the stopped job started by itself")
	}
	if menu := testJobMenu(t, server); menu.Running || !menu.Stopped {
		t.Fatalf("menu = %+v", menu)
	}
	callJobs(t, server, http.MethodDelete, "/api/v1/operations/"+id, http.StatusConflict, nil)

	callJobs(t, server, http.MethodPost, "/api/v1/maintenance-jobs/test", http.StatusAccepted, nil)
	eventually(t, "the rest is processed", func() bool { return job.at.Load() == 5 })
	if menu := testJobMenu(t, server); menu.Stopped {
		t.Fatal("still stopped")
	}
}

func TestFailingAutomaticJobIsShown(t *testing.T) {
	server, _, job := newJobTestServer(t)
	process := func(context.Context, int64) error { return errors.New("no disk") }
	job.process.Store(&process)
	job.wake()
	eventually(t, "the job is shown as failed", func() bool {
		jobs := shownTestJobs(t, server)
		return len(jobs) == 1 && jobs[0].Status == "failed"
	})
	if job.lastFailure() != "no disk" || job.runs.Load() != 5 {
		t.Fatalf("failure %q after %d tries", job.lastFailure(), job.runs.Load())
	}
}

func TestJobWokenWhileItEndsStartsAgain(t *testing.T) {
	_, _, job := newJobTestServer(t)
	hold := make(chan struct{})
	process := func(context.Context, int64) error { <-hold; return nil }
	job.process.Store(&process)
	job.wake()
	eventually(t, "the job runs", func() bool { return job.runs.Load() == 1 })
	job.wake()
	close(hold)
	eventually(t, "all files are processed", func() bool { return job.at.Load() == 5 })
	job.at.Store(3) // new files that the last batch has missed
	eventually(t, "they are processed too", func() bool { return job.at.Load() == 5 })
}
