package gooru

import (
	"testing"
)

func TestBackgroundJobContinues(t *testing.T) {
	client := newBackgroundEnqueueTestClient(t)
	if started, err := client.StartBackgroundJob(EmbeddingJob, true); err != nil || !started {
		t.Fatalf("start = %v, %v", started, err)
	}
	operation, found, err := client.ActiveBackgroundJob(EmbeddingJob.Kind)
	if err != nil || !found || operation.Visible {
		t.Fatalf("active = %+v, %v, %v", operation, found, err)
	}
	first, _, err := client.GetBackgroundOperationTask(operation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after, err := BackgroundJobCursor(first.BackgroundTask); err != nil || after != 0 {
		t.Fatalf("first cursor = %d, %v", after, err)
	}
	for range 2 { // a batch that is tried again queues the next one only once
		if err := client.ContinueBackgroundJob(EmbeddingJob, first.BackgroundTask, 64); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	var next BackgroundTask
	if err := client.store.DB.QueryRow(`SELECT count(*), max(input_key) FROM background_tasks
		WHERE operation_id = ? AND id <> ?`, operation.ID, first.ID).Scan(&count, &next.InputKey); err != nil || count != 1 {
		t.Fatalf("%d next batches, %v", count, err)
	}
	if after, err := BackgroundJobCursor(next); err != nil || after != 64 {
		t.Fatalf("next cursor = %d, %v", after, err)
	}
	if _, err := BackgroundJobCursor(BackgroundTask{InputKey: "after-location:bad"}); err == nil {
		t.Fatal("bad cursor accepted")
	}
	if err := client.ContinueBackgroundJob(EmbeddingJob, first.BackgroundTask, 0); err == nil {
		t.Fatal("batch without a location accepted")
	}
}

func TestStoppedBackgroundJobStartsOnlyByHand(t *testing.T) {
	client := newBackgroundEnqueueTestClient(t)
	register := func() bool {
		t.Helper()
		tasks, err := mediaMetadataRegistrationTasks(true)
		if err != nil {
			t.Fatal(err)
		}
		_, created, err := client.EnqueueBackgroundTask(tasks[0])
		if err != nil {
			t.Fatal(err)
		}
		return created
	}
	if err := client.SetBackgroundJobStopped(MediaMetadataJob.Kind, true); err != nil {
		t.Fatal(err)
	}
	if register() {
		t.Fatal("new files started a stopped job")
	}
	if started, err := client.StartBackgroundJob(MediaMetadataJob, true); err != nil || started {
		t.Fatalf("automatic start = %v, %v", started, err)
	}
	if started, err := client.StartBackgroundJob(EmbeddingJob, true); err != nil || !started {
		t.Fatalf("another job = %v, %v", started, err)
	}
	if started, err := client.StartBackgroundJob(MediaMetadataJob, false); err != nil || !started {
		t.Fatalf("start by hand = %v, %v", started, err)
	}
	if stopped, err := client.BackgroundJobStopped(MediaMetadataJob.Kind); err != nil || stopped {
		t.Fatalf("still stopped = %v, %v", stopped, err)
	}
	if !register() {
		t.Fatal("new files do not wake the job")
	}
}

func TestBackgroundWorkOfAFinishedJobStays(t *testing.T) {
	client := newBackgroundEnqueueTestClient(t)
	if _, err := client.StartBackgroundJob(EmbeddingJob, true); err != nil {
		t.Fatal(err)
	}
	operation, _, err := client.ActiveBackgroundJob(EmbeddingJob.Kind)
	if err != nil {
		t.Fatal(err)
	}
	want := BackgroundWork{Stage: "Indexing", Unit: "files", Done: 3, Total: 9, Failed: 1}
	if err := client.SetBackgroundWork(operation.ID, want); err != nil {
		t.Fatal(err)
	}
	if _, err := client.CancelBackgroundOperation(operation.ID); err != nil {
		t.Fatal(err)
	}
	if err := client.SetBackgroundWork(operation.ID, BackgroundWork{Stage: "Late"}); err != nil {
		t.Fatal(err)
	}
	if operation, _, _ = client.GetBackgroundOperation(operation.ID); operation.Work != want {
		t.Fatalf("work = %+v", operation.Work)
	}
	if err := client.DeleteHiddenFinishedBackgroundOperations(EmbeddingJob.Kind); err != nil {
		t.Fatal(err)
	}
	if _, found, err := client.GetBackgroundOperation(operation.ID); err != nil || found {
		t.Fatalf("hidden job kept: %v, %v", found, err)
	}
}
