package serve

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	core "gooru.local/gooru"
	"gooru.local/internal/smartsearch"
	"gooru.local/types"
)

const (
	smartSearchBatch = 32
	// How long a search may wait for the model, which is loaded first if needed.
	smartSearchTimeout = time.Minute
	smartSearchTexts   = 64
	// Files can arrive while the job looks for the last time.
	smartSearchRecheck = 2 * time.Second
)

var errSmartSearchUnavailable = errors.New("smart search is not available")

type embedder interface {
	Image(ctx context.Context, data []byte) ([]float32, error)
	Text(ctx context.Context, text string) ([]float32, error)
	Stop()
}

// smartSearch keeps a vector of what each file shows, and ranks files with them.
type smartSearch struct {
	s       *Server
	client  *core.Client // nil if the server has no library of its own
	model   embedder
	dir     string
	prepare func(ctx context.Context, progress func(done, total int64)) error
	ready   func() bool // whether the model is downloaded
	index   smartsearch.Index

	working sync.Mutex // held while the job or a deletion uses the model's folder

	mu         sync.Mutex
	wasOn      bool
	cancel     context.CancelFunc // stops the running task
	downloaded int64              // of size, while the model is downloaded
	size       int64
	failure    string
	texts      map[string][]byte
	order      []string // of texts, oldest first
}

func newSmartSearch(s *Server) *smartSearch {
	x := &smartSearch{s: s, texts: map[string][]byte{}, wasOn: s.cfg.SmartSearch.Enabled}
	library, ok := s.backgroundContent.(*GooruLibrary)
	if !ok || library.client == nil {
		return x
	}
	root, err := mediaCacheRoot(s.cfg.Media)
	if err != nil {
		slog.Error("smart search has no folder for its model", "error", err)
		return x
	}
	x.dir = filepath.Join(root, "smart-search-model")
	x.model = smartsearch.NewHelper(ownProgram(), x.dir)
	x.ready = func() bool { return smartsearch.ModelReady(x.dir) }
	x.prepare = func(ctx context.Context, progress func(done, total int64)) error {
		return smartsearch.PrepareModel(ctx, x.dir, progress)
	}
	x.client = library.client
	library.smartSearch = x
	library.client.SetRanker(x.rank)
	return x
}

func ownProgram() string {
	if runtime.GOOS == "linux" {
		// Still this version after an update has replaced the file.
		return "/proc/self/exe"
	}
	path, err := os.Executable()
	if err != nil {
		return os.Args[0]
	}
	return path
}

func (x *smartSearch) enabled() bool {
	return x.available() && x.s.config().SmartSearch.Enabled
}

func (x *smartSearch) available() bool {
	return x != nil && x.client != nil
}

// configure reacts to a change of the settings.
func (x *smartSearch) configure() {
	if x.client == nil {
		return
	}
	on := x.enabled()
	x.mu.Lock()
	changed, cancel := on != x.wasOn, x.cancel
	x.wasOn = on
	x.mu.Unlock()
	switch {
	case !changed:
	case on:
		if _, err := x.run(); err != nil {
			slog.Error("failed to start smart search indexing", "error", err)
		}
	default:
		if cancel != nil {
			cancel()
		}
		go x.model.Stop()
	}
}

// run starts indexing, and gives files that could not be read another chance.
func (x *smartSearch) run() (bool, error) {
	x.setFailure(nil)
	if err := x.client.ForgetUnreadableEmbeddings(); err != nil {
		return false, err
	}
	return x.client.StartEmbedding()
}

// recover continues after a restart.
func (x *smartSearch) recover() error {
	if err := x.client.ForgetUnreadableEmbeddings(); err != nil {
		return err
	}
	return x.startIfPending()
}

func (x *smartSearch) startIfPending() error {
	pending, err := x.client.ListPendingEmbeddings(smartsearch.ModelName, 1)
	if err != nil {
		return err
	}
	if len(pending) == 0 && x.ready() {
		return nil
	}
	_, err = x.client.StartEmbedding()
	return err
}

// wake indexes new files.
func (x *smartSearch) wake() {
	if !x.enabled() {
		return
	}
	if err := x.startIfPending(); err != nil {
		slog.Error("failed to start smart search indexing", "error", err)
	}
}

func (x *smartSearch) handleTask(ctx context.Context, task core.BackgroundTask) error {
	x.working.Lock()
	defer x.working.Unlock()
	if !x.enabled() {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	x.mu.Lock()
	x.cancel = cancel
	x.mu.Unlock()
	err := x.indexBatch(ctx, task)
	if !x.enabled() {
		return nil // turned off meanwhile
	}
	if ctx.Err() == nil {
		x.setFailure(err)
	}
	return err
}

func (x *smartSearch) indexBatch(ctx context.Context, task core.BackgroundTask) error {
	err := x.prepare(ctx, func(done, total int64) {
		x.mu.Lock()
		x.downloaded, x.size = done, total
		x.mu.Unlock()
	})
	x.mu.Lock()
	x.downloaded, x.size = 0, 0
	x.mu.Unlock()
	if err != nil {
		return err
	}
	files, err := x.client.ListPendingEmbeddings(smartsearch.ModelName, smartSearchBatch)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		time.AfterFunc(smartSearchRecheck, x.wake)
		return nil
	}
	for _, file := range files {
		vector, err := x.look(ctx, file)
		if err != nil {
			return err
		}
		if err := x.client.PutEmbedding(file.Hash, smartsearch.ModelName, vector); err != nil {
			return err
		}
	}
	return x.client.ContinueEmbedding(task)
}

// look returns the vector of a file, or nil if the file cannot be read. An error
// means that no file could be looked at.
func (x *smartSearch) look(ctx context.Context, file types.FileInfo) ([]byte, error) {
	picture, err := x.picture(file)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		slog.Debug("smart search has no picture of a file", "file_id", file.PublicID, "error", err)
		return nil, nil
	}
	vector, err := x.model.Image(ctx, picture)
	if err != nil && ctx.Err() == nil && !errors.Is(err, smartsearch.ErrUnreadable) {
		if vector, err = x.model.Image(ctx, picture); err != nil && ctx.Err() == nil && !errors.Is(err, smartsearch.ErrUnreadable) {
			// Is it this picture, or does the model not work at all?
			if _, broken := x.model.Image(ctx, blankPicture()); broken != nil {
				return nil, broken
			}
			slog.Warn("smart search cannot look at a file", "file_id", file.PublicID, "error", err)
			return nil, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, nil
	}
	return smartsearch.Quantize(vector), nil
}

func blankPicture() []byte {
	var out bytes.Buffer
	_ = png.Encode(&out, image.NewGray(image.Rect(0, 0, 8, 8)))
	return out.Bytes()
}

// picture returns the thumbnail that the grid shows.
func (x *smartSearch) picture(file types.FileInfo) ([]byte, error) {
	library := x.s.backgroundContent.(*GooruLibrary)
	file, err := library.client.ResolveManagedStorage(file)
	if err != nil {
		return nil, err
	}
	artifact, err := x.s.media.browsingThumbnail(file)
	if err != nil {
		return nil, err
	}
	defer artifact.Close()
	return io.ReadAll(artifact.Reader)
}

// rank implements core.Ranker.
func (x *smartSearch) rank(value string, similar bool) (func(hash string) (float32, bool), error) {
	if !x.enabled() {
		return nil, fmt.Errorf("%w: smart search is turned off", core.ErrInvalidQuery)
	}
	if err := x.index.Refresh(func(after int64, add func(int64, string, []byte)) error {
		return x.client.ReadEmbeddings(smartsearch.ModelName, after, add)
	}); err != nil {
		return nil, err
	}
	if !similar {
		vector, err := x.text(value)
		if err != nil {
			return nil, err
		}
		return x.index.Scores(vector), nil
	}
	file, err := x.client.GetFileInfoByPublicID(value)
	if err != nil {
		return nil, fmt.Errorf("%w: the file to compare with is not in the library", core.ErrInvalidQuery)
	}
	vector, ok := x.index.Vector(file.Hash)
	if !ok {
		return nil, fmt.Errorf("%w: smart search has not looked at this file, or cannot read it", core.ErrInvalidQuery)
	}
	return x.index.Scores(vector), nil
}

// text returns the vector of a description. A search asks for the same one
// several times: for each page, the counts and the viewer.
func (x *smartSearch) text(value string) ([]byte, error) {
	x.mu.Lock()
	vector, ok := x.texts[value]
	x.mu.Unlock()
	if ok {
		return vector, nil
	}
	if !smartsearch.ModelReady(x.dir) {
		return nil, fmt.Errorf("%w yet: the model is still being downloaded", errSmartSearchUnavailable)
	}
	ctx, cancel := context.WithTimeout(context.Background(), smartSearchTimeout)
	defer cancel()
	numbers, err := x.model.Text(ctx, value)
	if err != nil {
		// Without the description, which is private.
		slog.Error("smart search failed", "error", err)
		return nil, fmt.Errorf("%w: the model does not run, see the server log", errSmartSearchUnavailable)
	}
	vector = smartsearch.Quantize(numbers)
	x.mu.Lock()
	defer x.mu.Unlock()
	if _, ok := x.texts[value]; !ok {
		x.texts[value] = vector
		x.order = append(x.order, value)
		if len(x.order) > smartSearchTexts {
			delete(x.texts, x.order[0])
			x.order = x.order[1:]
		}
	}
	return vector, nil
}

var errSmartSearchOn = errors.New("smart search is turned on")

// discard deletes the model and everything it has learned.
func (x *smartSearch) discard() error {
	if !x.available() {
		return nil
	}
	// A task that was running when smart search was turned off ends first.
	x.working.Lock()
	defer x.working.Unlock()
	if x.enabled() {
		return errSmartSearchOn
	}
	x.model.Stop()
	if err := os.RemoveAll(x.dir); err != nil {
		return err
	}
	if err := x.client.DeleteEmbeddings(); err != nil {
		return err
	}
	x.index.Clear()
	x.mu.Lock()
	defer x.mu.Unlock()
	x.texts, x.order, x.failure = map[string][]byte{}, nil, ""
	return nil
}

// modelBytes is the size of the model on disk, complete or not.
func (x *smartSearch) modelBytes() int64 {
	var size int64
	entries, _ := os.ReadDir(x.dir)
	for _, entry := range entries {
		if info, err := entry.Info(); err == nil && info.Mode().IsRegular() {
			size += info.Size()
		}
	}
	return size
}

func (x *smartSearch) setFailure(err error) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.failure = ""
	if err != nil {
		x.failure = err.Error()
	}
}

type SmartSearchStatusResponse struct {
	Enabled bool `json:"enabled"`
	// What the job does: "downloading", "indexing", or nothing.
	Activity        string `json:"activity,omitempty"`
	DownloadedBytes int64  `json:"downloaded_bytes,omitempty"`
	DownloadBytes   int64  `json:"download_bytes,omitempty"`
	Files           int    `json:"files"`
	IndexedFiles    int    `json:"indexed_files"`
	// What the model and the index take up.
	StoredBytes int64  `json:"stored_bytes"`
	Error       string `json:"error,omitempty"`
}

func (s *Server) handleSmartSearch(w http.ResponseWriter, r *http.Request) {
	x := s.smartSearch
	switch r.Method {
	case http.MethodGet:
	case http.MethodDelete:
		if err := x.discard(); errors.Is(err, errSmartSearchOn) {
			writeError(w, http.StatusConflict, "smart_search_enabled", "turn smart search off before deleting its data", nil)
			return
		} else if err != nil {
			slog.Error("failed to delete the data of smart search", "error", err)
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to delete the data of smart search", nil)
			return
		}
	default:
		w.Header().Set("Allow", "GET, DELETE")
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "method not allowed", nil)
		return
	}
	if !x.available() {
		writeJSON(w, http.StatusOK, SmartSearchStatusResponse{})
		return
	}
	total, done, err := x.client.CountEmbeddings(smartsearch.ModelName)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to read the smart search index", nil)
		return
	}
	stored := x.modelBytes() + int64(done)*smartsearch.VectorLen
	if !x.enabled() {
		writeJSON(w, http.StatusOK, SmartSearchStatusResponse{Files: total, IndexedFiles: done, StoredBytes: stored})
		return
	}
	running, err := x.client.EmbeddingRunning()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to inspect smart search indexing", nil)
		return
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	status := SmartSearchStatusResponse{Enabled: true, Files: total, IndexedFiles: done, StoredBytes: stored, Error: x.failure}
	switch {
	case !running:
	case x.size > 0 && x.downloaded < x.size:
		status.Activity, status.DownloadedBytes, status.DownloadBytes = "downloading", x.downloaded, x.size
	case !x.ready():
		status.Activity = "downloading" // about to start
	default:
		status.Activity = "indexing"
	}
	writeJSON(w, http.StatusOK, status)
}
