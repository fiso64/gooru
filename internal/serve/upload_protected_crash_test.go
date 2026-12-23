package serve

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"

	core "gooru.local/gooru"
	"gooru.local/internal/securekey"
	"gooru.local/types"
)

var errSimulatedCrash = errors.New("simulated crash")

// crashingUploadStore stops the import, as if the process was killed, right
// before or after one of the times that it saves how far it is.
type crashingUploadStore struct {
	*core.Client
	step, crashAt int
}

func (s *crashingUploadStore) pass() {
	s.step++
	if s.step == s.crashAt {
		panic(errSimulatedCrash)
	}
}

func (s *crashingUploadStore) SetBackgroundTaskCheckpoint(id string, checkpoint any) error {
	s.pass()
	defer s.pass()
	return s.Client.SetBackgroundTaskCheckpoint(id, checkpoint)
}

func (s *crashingUploadStore) SetBackgroundTaskResult(id string, result any) error {
	s.pass()
	defer s.pass()
	return s.Client.SetBackgroundTaskResult(id, result)
}

func TestProtectedUploadSurvivesBeingInterrupted(t *testing.T) {
	const steps = 6 // two saves of the progress and one of the result
	for at := 0; at <= steps; at++ {
		t.Run(fmt.Sprintf("crash at %d", at), func(t *testing.T) {
			run := newProtectedUploadRun(t)
			store := &crashingUploadStore{Client: run.client, crashAt: at}
			err := run.importWith(store)
			if at == 0 {
				if err != nil {
					t.Fatal(err)
				}
				if store.step != steps {
					t.Fatalf("the import has %d steps, the test covers %d", store.step, steps)
				}
			} else if !errors.Is(err, errSimulatedCrash) {
				t.Fatalf("import = %v", err)
			}
			run.restart()
			if at != 0 {
				if err := run.importWith(run.client); err != nil {
					t.Fatalf("continue: %v", err)
				}
			}
			run.check()
		})
	}

	// The files are at their final place by then, but the library does not
	// know yet. If the process survives, it puts them back; if not, they are
	// removed by the next start, and only the marker is left.
	for _, killed := range []bool{false, true} {
		t.Run(fmt.Sprintf("database fails, killed=%v", killed), func(t *testing.T) {
			run := newProtectedUploadRun(t)
			run.client.SetFileRegistrationHooks(func(core.FileRegistrationEvent) ([]core.BackgroundTaskRequest, error) {
				return nil, errSimulatedCrash
			})
			if err := run.importWith(run.client); err == nil {
				t.Fatal("the import did not fail")
			}
			run.client.ResetFileRegistrationHooks()
			if killed {
				landed, err := filepath.Glob(filepath.Join(run.uploads, durableUploadStagingRootName, "*", "*", "*"+durableUploadLandingSuffix))
				if err != nil || len(landed) != 2 {
					t.Fatalf("files put back: %v, %v", landed, err)
				}
				for _, path := range landed {
					if err := os.Remove(path); err != nil {
						t.Fatal(err)
					}
				}
			}
			run.restart()
			if err := run.importWith(run.client); err != nil {
				t.Fatalf("continue: %v", err)
			}
			run.check()
		})
	}
}

type protectedUploadRun struct {
	*testing.T
	server  *Server
	client  *core.Client
	uploads string
	key     []byte
	task    core.BackgroundTask
	want    map[string][]byte
}

// newProtectedUploadRun has a library with a.png, a file on disk that is not in
// it, and an upload of two more files that is about to be imported.
func newProtectedUploadRun(t *testing.T) *protectedUploadRun {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gooru.db")
	writeInitializedTestDB(t, dbPath, types.StrategyFull)
	client, err := core.New(dbPath, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	run := &protectedUploadRun{T: t, client: client, uploads: filepath.Join(dir, "uploads"), key: bytes.Repeat([]byte{0x5a}, securekey.Size)}
	cfg := DefaultConfig(filepath.Join(dir, "serve.db"))
	cfg.Auth.Enabled = false
	cfg.Encryption.Enabled = true
	cfg.Encryption.Key = run.key
	cfg.Uploads.Enabled = true
	cfg.Uploads.Targets = []UploadTarget{{ID: "default", Name: "Default", Path: run.uploads}}
	run.server = NewServerWithLibrary(cfg, NewGooruLibrary(client, false))

	first := tinyPNG(t, 2, 2, color.White)
	second, third := tinyPNG(t, 3, 2, color.White), tinyPNG(t, 4, 2, color.White)
	run.upload(map[string][]byte{"a.png": first})
	if err := run.importWith(client); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run.uploads, "a-2.png"), []byte("not in the library"), 0o600); err != nil {
		t.Fatal(err)
	}
	// a-1.png is taken by the other upload, and a-2.png by that file.
	run.upload(map[string][]byte{"a.png": second, "a-1.png": third})
	run.want = map[string][]byte{"a.png": first, "a-3.png": second, "a-1.png": third}
	return run
}

func (r *protectedUploadRun) upload(files map[string][]byte) {
	r.Helper()
	req := uploadBinaryRequest(r.T, files, nil)
	req.Header.Set("Prefer", "respond-async")
	rec := httptest.NewRecorder()
	r.server.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		r.Fatalf("upload: %d %s", rec.Code, rec.Body.String())
	}
	operations, err := r.client.ListBackgroundOperations(core.BackgroundOperationListOptions{Limit: 1})
	if err != nil || len(operations) != 1 {
		r.Fatalf("operations: %v, %v", operations, err)
	}
	task, found, err := r.client.GetBackgroundOperationTask(operations[0].ID)
	if err != nil || !found {
		r.Fatalf("task: %v, %v", found, err)
	}
	r.task = task.BackgroundTask
}

func (r *protectedUploadRun) importWith(store backgroundUploadWorkerStore) (err error) {
	defer func() {
		if crash := recover(); crash != nil {
			if crash != any(errSimulatedCrash) {
				panic(crash)
			}
			err = errSimulatedCrash
		}
	}()
	return r.server.backgroundUploadHandler(store)(context.Background(), r.task)
}

// restart does what starting the server does to the upload folder.
func (r *protectedUploadRun) restart() {
	r.Helper()
	targets := r.server.config().Uploads.Targets
	files, err := r.client.GetAllFilesInfo()
	if err != nil {
		r.Fatal(err)
	}
	var stored []string
	for _, file := range files {
		if path, ok, err := r.client.ManagedStoragePath(file.ID); err != nil {
			r.Fatal(err)
		} else if ok {
			stored = append(stored, path)
		}
	}
	if err := CleanupProtectedManagedStorageOrphans(targets, stored); err != nil {
		r.Fatal(err)
	}
	if _, err := EncryptLeftovers(targets[0], r.key); err != nil {
		r.Fatal(err)
	}
	removeEmptyUploadStaging(targets)
}

func (r *protectedUploadRun) check() {
	r.Helper()
	files, err := r.client.GetAllFilesInfo()
	if err != nil {
		r.Fatal(err)
	}
	var names []string
	for _, file := range files {
		name := filepath.Base(file.Path)
		names = append(names, name)
		rec := httptest.NewRecorder()
		r.server.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/files/"+r.client.PublicFileID(file.ID)+"/content", nil))
		if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), r.want[name]) {
			r.Errorf("%s: status %d, or not what was uploaded", name, rec.Code)
		}
	}
	slices.Sort(names)
	if want := []string{"a-1.png", "a-3.png", "a.png"}; !slices.Equal(names, want) {
		r.Errorf("library has %v, want %v", names, want)
	}
	if got := mustReadFile(r.T, filepath.Join(r.uploads, "a-2.png")); string(got) != "not in the library" {
		r.Errorf("the file outside of the library became %q", got)
	}
	stored := 0
	err = filepath.WalkDir(r.uploads, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			stored++
		}
		return err
	})
	if err != nil || stored != len(r.want)+1 {
		r.Errorf("%d files on disk, want %d (%v)", stored, len(r.want)+1, err)
	}
	if left, _ := os.ReadDir(filepath.Join(r.uploads, durableUploadStagingRootName)); len(left) != 0 {
		r.Errorf("staging folders left behind: %v", left)
	}
}

func TestProtectedUploadRefusesTakenNameIfAsked(t *testing.T) {
	run := newProtectedUploadRun(t)
	before := run.want["a.png"]
	if err := run.importWith(run.client); err != nil {
		t.Fatal(err)
	}
	req := uploadBinaryRequestWithConflict(t, map[string][]byte{"a.png": tinyPNG(t, 9, 9, color.Black)}, nil, "default", "error")
	req.Header.Set("Prefer", "respond-async")
	rec := httptest.NewRecorder()
	run.server.Handler().ServeHTTP(rec, req)
	if rec.Code == http.StatusAccepted {
		operations, err := run.client.ListBackgroundOperations(core.BackgroundOperationListOptions{Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		task, _, err := run.client.GetBackgroundOperationTask(operations[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		run.task = task.BackgroundTask
		if err := run.importWith(run.client); err != nil {
			t.Fatal(err)
		}
	}
	run.want["a.png"] = before
	run.check()
}
