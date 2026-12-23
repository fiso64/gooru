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
	"strings"
	"sync"
	"time"

	core "gooru.local/gooru"
	"gooru.local/internal/query"
	"gooru.local/internal/smartsearch"
	"gooru.local/types"
)

const (
	// How long a search may wait for the model, which is loaded first if needed.
	smartSearchTimeout = time.Minute
	smartSearchTexts   = 64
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

	job *job

	mu    sync.Mutex
	wasOn bool
	texts map[string][]byte
	order []string // of texts, oldest first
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
	x.job = &job{
		BackgroundJob: core.EmbeddingJob,
		id:            "smart-search",
		title:         "Index for smart search",
		description:   "Look at files that smart search does not know yet, and try files again that could not be read.",
		icon:          "imageSearch",
		client:        x.client,
		enabled:       x.enabled,
		prepareStage:  "Downloading the model",
		prepared:      func() bool { return x.ready() },
		prepare: func(ctx context.Context, progress func(done, total int64)) error {
			return x.prepare(ctx, progress)
		},
		stage: "Indexing",
		batch: 32,
		retry: x.client.ForgetUnreadableEmbeddings,
		// Files that have been looked at are not listed again.
		pending: func(_ int64, limit int) ([]types.FileInfo, error) {
			return x.client.ListPendingEmbeddings(smartsearch.ModelName, limit)
		},
		count: func(int64) (int, error) {
			total, done, err := x.client.CountEmbeddings(smartsearch.ModelName)
			return total - done, err
		},
		process: x.learn,
	}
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
	changed := on != x.wasOn
	x.wasOn = on
	x.mu.Unlock()
	switch {
	case !changed:
	case on:
		if _, err := x.job.start(); err != nil {
			slog.Error("failed to start smart search indexing", "error", err)
		}
	default:
		x.job.interrupt("")
		go x.model.Stop()
	}
}

// learn stores what a file shows.
func (x *smartSearch) learn(ctx context.Context, file types.FileInfo) error {
	vector, err := x.look(ctx, file)
	if err != nil {
		return err
	}
	if err := x.client.PutEmbedding(file.Hash, smartsearch.ModelName, vector); err != nil {
		return err
	}
	if vector == nil {
		return unreadable(errors.New("smart search cannot look at it"))
	}
	return nil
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
func (x *smartSearch) rank(metaTag, value string) (func(hash string) (float32, bool), error) {
	if !x.enabled() {
		return nil, fmt.Errorf("%w: smart search is turned off", core.ErrInvalidQuery)
	}
	if err := x.index.Refresh(func(after int64, add func(int64, string, []byte)) error {
		return x.client.ReadEmbeddings(smartsearch.ModelName, after, add)
	}); err != nil {
		return nil, err
	}
	if metaTag == query.MetaTagSimilarToSearch {
		hashes, err := x.client.ContentHashesByQuery(value)
		if err != nil {
			return nil, err
		}
		return x.similarToAll(hashes)
	}
	if metaTag == query.MetaTagSimilarTo && strings.Contains(value, ",") {
		var hashes []string
		for id := range strings.SplitSeq(value, ",") {
			// Files that were deleted since do not spoil the rest.
			if file, err := x.client.GetFileInfoByPublicID(strings.TrimSpace(id)); err == nil {
				hashes = append(hashes, file.Hash)
			}
		}
		return x.similarToAll(hashes)
	}
	if metaTag == query.MetaTagSmart {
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

// similarToAll ranks by what several files have in common.
func (x *smartSearch) similarToAll(hashes []string) (func(hash string) (float32, bool), error) {
	scores, ok := x.index.SimilarTo(hashes)
	if !ok {
		return nil, fmt.Errorf("%w: smart search knows none of the files to compare with", core.ErrInvalidQuery)
	}
	return scores, nil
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
	if !x.ready() {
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
	x.job.running.Lock()
	defer x.job.running.Unlock()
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
	x.texts, x.order = map[string][]byte{}, nil
	x.job.setFailure(nil)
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

type SmartSearchStatusResponse struct {
	Enabled bool `json:"enabled"`
	// What the job does: "downloading", "indexing", or nothing.
	Activity        string `json:"activity,omitempty"`
	DownloadedBytes int64  `json:"downloaded_bytes,omitempty"`
	DownloadBytes   int64  `json:"download_bytes,omitempty"`
	Files           int    `json:"files"`
	IndexedFiles    int    `json:"indexed_files"`
	// What the model and the index take up.
	StoredBytes int64 `json:"stored_bytes"`
	// The same as the job shows, while it waits or runs.
	Work *BackgroundWorkDTO `json:"work,omitempty"`
	// Whether a user has canceled the job, so it does not start by itself.
	Stopped bool   `json:"stopped,omitempty"`
	Error   string `json:"error,omitempty"`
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
	operation, running, err := x.client.ActiveBackgroundJob(x.job.Kind)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal_error", "failed to inspect smart search indexing", nil)
		return
	}
	status := SmartSearchStatusResponse{Enabled: true, Files: total, IndexedFiles: done, StoredBytes: stored, Error: x.job.lastFailure()}
	if !running {
		if status.Stopped, err = x.client.BackgroundJobStopped(x.job.Kind); err != nil {
			writeError(w, http.StatusInternalServerError, "internal_error", "failed to inspect smart search indexing", nil)
			return
		}
		writeJSON(w, http.StatusOK, status)
		return
	}
	status.Activity = "indexing"
	status.Work = backgroundWorkDTO(operation.Work)
	if status.Work == nil {
		status.Work = &BackgroundWorkDTO{Stage: "Starting"}
	}
	if operation.Work.Unit == workBytes || !x.ready() {
		status.Activity, status.DownloadedBytes, status.DownloadBytes = "downloading", operation.Work.Done, operation.Work.Total
	}
	writeJSON(w, http.StatusOK, status)
}
