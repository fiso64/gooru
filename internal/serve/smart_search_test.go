package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	core "gooru.local/gooru"
	"gooru.local/internal/smartsearch"
)

// colorModel sees nothing but the colour in the middle of a picture.
type colorModel struct {
	broken atomic.Bool
	texts  atomic.Int32
}

func colorVector(r, g, b float32) []float32 {
	v := make([]float32, smartsearch.VectorLen)
	v[0], v[1], v[2] = r, g, b
	return v
}

func (m *colorModel) Image(_ context.Context, data []byte) ([]float32, error) {
	if m.broken.Load() {
		return nil, errors.New("crashed")
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, smartsearch.ErrUnreadable
	}
	bounds := picture.Bounds()
	r, g, b, _ := picture.At(bounds.Dx()/2, bounds.Dy()/2).RGBA()
	return colorVector(float32(r)/65535, float32(g)/65535, float32(b)/65535), nil
}

func (m *colorModel) Text(_ context.Context, text string) ([]float32, error) {
	m.texts.Add(1)
	switch text {
	case "a red thing":
		return colorVector(1, 0, 0), nil
	case "a blue thing":
		return colorVector(0, 0, 1), nil
	}
	return nil, errors.New("crashed")
}

func (m *colorModel) Stop() {}

func newSmartSearchTestServer(t *testing.T, encrypted bool) (*Server, *core.Client, string, *colorModel) {
	t.Helper()
	server, client, uploads := newReplaceTestServer(t, encrypted)
	model := &colorModel{}
	x := server.smartSearch
	x.model, x.dir = model, t.TempDir()
	x.ready = func() bool { return true }
	x.prepare = func(context.Context, func(int64, int64)) error {
		return os.WriteFile(filepath.Join(x.dir, "ready"), nil, 0o600)
	}
	return server, client, uploads, model
}

func turnSmartSearch(server *Server, on bool) {
	cfg := *server.config()
	cfg.SmartSearch.Enabled = on
	server.live.Store(&cfg)
	server.smartSearch.configure()
}

func smartSearchStatus(t *testing.T, server *Server) SmartSearchStatusResponse {
	t.Helper()
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, "/api/v1/smart-search"))
	var status SmartSearchStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	return status
}

func waitForSmartSearch(t *testing.T, server *Server, what string, done func(SmartSearchStatusResponse) bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for {
		status := smartSearchStatus(t, server)
		if done(status) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("smart search never was %s: %+v", what, status)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func indexed(files int) func(SmartSearchStatusResponse) bool {
	return func(s SmartSearchStatusResponse) bool {
		return s.IndexedFiles == files && s.Files == files && s.Activity == ""
	}
}

func searchNames(t *testing.T, server *Server, query string, limit int, token string) ([]string, FileListResponse) {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"query": query, "limit": limit, "page_token": token, "sort": "name", "order": "asc", "include_facets": true})
	rec := httptest.NewRecorder()
	request := authedRequest(http.MethodPost, "/api/v1/files/search")
	request.Body = readCloser(body)
	server.Handler().ServeHTTP(rec, request)
	var list FileListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("search %q: %d %s", query, rec.Code, rec.Body.String())
	}
	names := []string{}
	for _, file := range list.Files {
		names = append(names, file.Name)
	}
	return names, list
}

func TestSmartSearch(t *testing.T) {
	for name, encrypted := range map[string]bool{"plain": false, "encrypted": true} {
		t.Run(name, func(t *testing.T) { testSmartSearch(t, encrypted) })
	}
}

func testSmartSearch(t *testing.T, encrypted bool) {
	server, client, uploads, model := newSmartSearchTestServer(t, encrypted)
	upload := func(name string, c color.Color, tags ...string) FileDTO {
		return uploadForReplace(t, server, client, uploads, name, tinyPNG(t, 40, 30, c), tags...)
	}
	red := upload("red.png", color.NRGBA{R: 250, A: 255}, "kind:warm")
	upload("orange.png", color.NRGBA{R: 250, G: 120, A: 255}, "kind:warm")
	upload("blue.png", color.NRGBA{B: 250, A: 255})
	uploadForReplace(t, server, client, uploads, "note.txt", []byte("red"))

	if status := smartSearchStatus(t, server); status.Enabled || status.IndexedFiles != 0 || status.StoredBytes != 0 {
		t.Fatalf("off: %+v", status)
	}
	turnSmartSearch(server, true)
	waitForSmartSearch(t, server, "ready", indexed(3))

	names, list := searchNames(t, server, `"@smart:a red thing"`, 2, "")
	if !slices.Equal(names, []string{"red.png", "orange.png"}) || list.TotalCount != 3 || list.NextPageToken == "" {
		t.Fatalf("first page = %v of %d", names, list.TotalCount)
	}
	if names, _ = searchNames(t, server, `"@smart:a red thing"`, 2, list.NextPageToken); !slices.Equal(names, []string{"blue.png"}) {
		t.Fatalf("second page = %v", names)
	}
	if names, _ = searchNames(t, server, `kind:warm "@smart:a blue thing"`, 10, ""); len(names) != 2 || slices.Contains(names, "blue.png") {
		t.Fatalf("with a tag = %v", names)
	}
	if model.texts.Load() != 2 {
		t.Fatalf("the model read %d texts", model.texts.Load())
	}
	if names, _ = searchNames(t, server, "@similar_to:"+red.ID, 10, ""); !slices.Equal(names, []string{"red.png", "orange.png", "blue.png"}) {
		t.Fatalf("similar = %v", names)
	}

	// Several files, and all results of a search, are compared by what they share.
	orange, _ := client.GetFileInfoByPath(filepath.Join(uploads, "orange.png"))
	for query, want := range map[string][]string{
		fmt.Sprintf(`"@similar_to:%s,%s,gone"`, red.ID, orange.PublicID):          {"orange.png", "red.png", "blue.png"},
		`@similar_to_search:kind:warm`:                                            {"orange.png", "red.png", "blue.png"},
		`@similar_to_search:kind:warm -kind:warm`:                                 {"blue.png"},
		`"@similar_to_search:(kind:warm | nothing) -\"@filename_contains:blue\""`: {"orange.png", "red.png", "blue.png"},
	} {
		names, _ = searchNames(t, server, query, 10, "")
		slices.Sort(names[:max(0, len(names)-1)]) // which of the two is closer does not matter
		if !slices.Equal(names, want) {
			t.Fatalf("%s = %v", query, names)
		}
	}

	// Excluding it starts with the least similar ones.
	for _, query := range []string{"-@similar_to:" + red.ID, "-(@similar_to:" + red.ID + ")"} {
		if names, _ = searchNames(t, server, query, 10, ""); !slices.Equal(names, []string{"blue.png", "orange.png", "red.png"}) {
			t.Fatalf("%s = %v", query, names)
		}
	}

	// The minus works on both sides of the name.
	outside, _ := searchNames(t, server, `-"@smart:a red thing"`, 10, "")
	inside, _ := searchNames(t, server, `"@smart:-a red thing"`, 10, "")
	if both, _ := searchNames(t, server, `-"@smart:-a red thing"`, 10, ""); !slices.Equal(inside, outside) || both[0] != "red.png" || inside[0] == "red.png" {
		t.Fatalf("minus outside = %v, inside = %v, both = %v", outside, inside, both)
	}

	// The viewer moves through the same order.
	body, _ := json.Marshal(map[string]any{"query": "@similar_to:" + red.ID, "file_id": red.ID, "sort": "name", "order": "asc", "count": 5})
	rec := httptest.NewRecorder()
	request := authedRequest(http.MethodPost, "/api/v1/files/around")
	request.Body = readCloser(body)
	server.Handler().ServeHTTP(rec, request)
	var around fileAroundResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &around); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("around: %d %s", rec.Code, rec.Body.String())
	}
	if len(around.After) != 2 || around.After[0].Name != "orange.png" || len(around.Before) != 2 || around.Before[0].Name != "blue.png" {
		t.Fatalf("around = %+v", around)
	}

	// New files are indexed without being asked for.
	upload("navy.png", color.NRGBA{B: 120, A: 255})
	waitForSmartSearch(t, server, "ready again", indexed(4))
	if names, _ = searchNames(t, server, `"@smart:a blue thing"`, 2, ""); !slices.Contains(names, "navy.png") {
		t.Fatalf("new file missing: %v", names)
	}

	for query, want := range map[string]string{
		`"@smart:a red thing" | kind:warm`:           "invalid_query",
		`@smart:-`:                                   "invalid_query",
		`-(kind:warm "@smart:a red thing")`:          "invalid_query",
		`"@smart:a red thing" "@smart:a blue thing"`: "invalid_query",
		`@similar_to:nothing`:                        "invalid_query",
		`"@similar_to:nothing,gone"`:                 "invalid_query",
		`@similar_to_search:nothing`:                 "invalid_query",
		`@similar_to_search:@smart:red`:              "invalid_query",
		`"@smart:something secret"`:                  "smart_search_unavailable",
	} {
		rec := httptest.NewRecorder()
		request := authedRequest(http.MethodPost, "/api/v1/files/search")
		body, _ := json.Marshal(map[string]any{"query": query})
		request.Body = readCloser(body)
		server.Handler().ServeHTTP(rec, request)
		if !strings.Contains(rec.Body.String(), want) || strings.Contains(rec.Body.String(), "secret") {
			t.Errorf("%s: %d %s", query, rec.Code, rec.Body.String())
		}
	}

	turnSmartSearch(server, false)
	rec = httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, "/api/v1/files?query=%22@smart:a%20red%20thing%22"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("off: %d %s", rec.Code, rec.Body.String())
	}
}

func TestSmartSearchKeepsFilesPendingWhileTheModelIsBroken(t *testing.T) {
	server, client, uploads, model := newSmartSearchTestServer(t, false)
	model.broken.Store(true)
	uploadForReplace(t, server, client, uploads, "red.png", tinyPNG(t, 40, 30, color.NRGBA{R: 250, A: 255}))
	turnSmartSearch(server, true)
	waitForSmartSearch(t, server, "failing", func(s SmartSearchStatusResponse) bool { return s.Error != "" })
	if status := smartSearchStatus(t, server); status.IndexedFiles != 0 || status.Files != 1 {
		t.Fatalf("status = %+v", status)
	}
	model.broken.Store(false)
	waitForSmartSearch(t, server, "ready after a retry", func(s SmartSearchStatusResponse) bool {
		return s.IndexedFiles == 1 && s.Error == ""
	})
}

func readCloser(data []byte) io.ReadCloser { return io.NopCloser(bytes.NewReader(data)) }

func TestSmartSearchDataIsDeletedOnlyWhileOff(t *testing.T) {
	server, client, uploads, _ := newSmartSearchTestServer(t, false)
	x := server.smartSearch
	model := filepath.Join(x.dir, "ready")
	x.ready = func() bool { _, err := os.Stat(model); return err == nil }
	x.prepare = func(context.Context, func(int64, int64)) error {
		if err := os.MkdirAll(x.dir, 0o700); err != nil {
			return err
		}
		return os.WriteFile(model, make([]byte, 5000), 0o600)
	}
	uploadForReplace(t, server, client, uploads, "red.png", tinyPNG(t, 40, 30, color.NRGBA{R: 250, A: 255}))
	uploadForReplace(t, server, client, uploads, "blue.png", tinyPNG(t, 40, 30, color.NRGBA{B: 250, A: 255}))
	turnSmartSearch(server, true)
	waitForSmartSearch(t, server, "ready", indexed(2))
	searchNames(t, server, `"@smart:a red thing"`, 2, "")
	discard := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, authedRequest(http.MethodDelete, "/api/v1/smart-search"))
		return rec
	}
	if rec := discard(); rec.Code != http.StatusConflict || !x.ready() {
		t.Fatalf("deleted while on: %d %s", rec.Code, rec.Body)
	}
	turnSmartSearch(server, false)
	if status := smartSearchStatus(t, server); status.Enabled || status.StoredBytes != 5000+int64(status.IndexedFiles)*smartsearch.VectorLen || status.IndexedFiles == 0 {
		t.Fatalf("status while off = %+v", status)
	}
	if rec := discard(); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if status := smartSearchStatus(t, server); status.StoredBytes != 0 || status.IndexedFiles != 0 {
		t.Fatalf("status after deletion = %+v", status)
	}
	turnSmartSearch(server, true)
	waitForSmartSearch(t, server, "ready again", indexed(2))
	if names, _ := searchNames(t, server, `"@smart:a blue thing"`, 2, ""); !slices.Equal(names, []string{"blue.png", "red.png"}) {
		t.Fatalf("after starting over = %v", names)
	}
}
