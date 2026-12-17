package serve

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"gooru.local/types"
)

func TestDerivativeGenerationSkipsRequestsAbandonedWhileWaiting(t *testing.T) {
	cfg := DefaultConfig(filepath.Join(t.TempDir(), "gooru.db"))
	cfg.Media.CacheDir = t.TempDir()
	media := newComposedMediaServiceFromConfig(cfg)
	media.generationSlots = newGenerationSlots(1)
	generated := 0
	media.thumbnailGeneration = func(_ *MediaService, _ types.FileInfo, dst io.Writer, _ int, _ string) error {
		generated++
		_, err := dst.Write([]byte("jpeg"))
		return err
	}
	file := types.FileInfo{ID: 1, Path: "/library/photo.jpg", Hash: "hash-1"}

	// Another generation holds the only slot.
	release, err := media.acquireGenerationSlot(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	// A viewer request the browser aborts while it is still queued.
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan *httptest.ResponseRecorder)
	go func() {
		rec := httptest.NewRecorder()
		media.ServeDerivative(rec, httptest.NewRequest(http.MethodGet, "/api/v1/files/x/thumbnail", nil).WithContext(ctx), file, "thumbnail")
		done <- rec
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("abandoned request kept waiting for a generation slot")
	}
	if generated != 0 {
		t.Fatalf("abandoned request generated %d derivatives, want 0", generated)
	}

	// Once the slot is free, a live request generates and caches normally.
	release()
	rec := httptest.NewRecorder()
	media.ServeDerivative(rec, httptest.NewRequest(http.MethodGet, "/api/v1/files/x/thumbnail", nil), file, "thumbnail")
	if rec.Code != http.StatusOK || generated != 1 {
		t.Fatalf("live request: status=%d generated=%d, want 200 and 1", rec.Code, generated)
	}
}

func TestDerivativeGenerationLimitIsBounded(t *testing.T) {
	if limit, want := derivativeGenerationLimit(), max(2, runtime.GOMAXPROCS(0)); limit != want {
		t.Fatalf("generation limit = %d, want %d", limit, want)
	}
}
