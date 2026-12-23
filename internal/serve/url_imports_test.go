package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"image/color"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	core "gooru.local/gooru"
	"gooru.local/internal/securekey"
	"gooru.local/types"
)

func newURLImportTestServer(t *testing.T, encrypted bool) (*Server, *core.Client, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gooru.db")
	writeInitializedTestDB(t, dbPath, types.StrategyFull)
	client, err := core.New(dbPath, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	uploads := filepath.Join(dir, "uploads")
	cfg := DefaultConfig(filepath.Join(dir, "serve.db"))
	cfg.Auth.Enabled = false
	cfg.Uploads.Enabled = true
	cfg.Uploads.Targets = []UploadTarget{{ID: "default", Name: "Default", Path: uploads}}
	if encrypted {
		cfg.Encryption.Enabled = true
		cfg.Encryption.Key = bytes.Repeat([]byte{0x5a}, securekey.Size)
	}
	server := NewServerWithLibrary(cfg, NewGooruLibrary(client, false))
	server.urlImports.client = newURLImportClient(nil) // test sites run on this computer
	return server, client, filepath.Join(uploads, urlImportDirName)
}

func importURL(t *testing.T, server *Server, address string) (*httptest.ResponseRecorder, urlImportEvent) {
	t.Helper()
	body, _ := json.Marshal(urlImportRequest{URL: address})
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/url-imports", bytes.NewReader(body)))
	lines := strings.Split(strings.TrimSpace(recorder.Body.String()), "\n")
	var last urlImportEvent
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil {
		t.Fatalf("%v: %s", err, recorder.Body)
	}
	return recorder, last
}

func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(dir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return paths
}

func TestURLImportFromDownloadToLibrary(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		name := "plain"
		if encrypted {
			name = "encrypted"
		}
		t.Run(name, func(t *testing.T) {
			server, client, dir := newURLImportTestServer(t, encrypted)
			startTestBackgroundRuntime(t, server, client, "test-url-import-"+name)
			picture := tinyPNG(t, 7, 5, color.RGBA{R: 31, G: 101, B: 211, A: 255})
			modified := time.Date(2021, time.March, 4, 5, 6, 7, 0, time.UTC)
			site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/short" {
					http.Redirect(w, r, "/media/photo?format=png", http.StatusFound)
					return
				}
				w.Header().Set("Last-Modified", modified.Format(http.TimeFormat))
				w.Header().Set("Content-Type", "application/octet-stream")
				_, _ = w.Write(picture)
			}))
			defer site.Close()

			_, event := importURL(t, server, site.URL+"/short")
			file := event.File
			if file == nil || file.Name != "photo.png" || file.Type != "image/png" || file.Size != int64(len(picture)) || file.ModifiedMS != modified.UnixMilli() {
				t.Fatalf("event = %+v file = %+v", event, file)
			}
			if hash, err := client.HashContent(bytes.NewReader(picture), int64(len(picture))); err != nil || file.ContentID != hash {
				t.Fatalf("content id = %q, want %q (%v)", file.ContentID, hash, err)
			}
			stored := filesIn(t, dir)
			if len(stored) != 1 {
				t.Fatalf("stored = %v", stored)
			}
			if raw, _ := os.ReadFile(stored[0]); bytes.Contains(raw, picture) == encrypted {
				t.Fatalf("stored as plain content = %v", !encrypted)
			}

			content := httptest.NewRecorder()
			server.Handler().ServeHTTP(content, httptest.NewRequest(http.MethodGet, "/api/v1/url-imports/"+file.ID+"/content", nil))
			if !bytes.Equal(content.Body.Bytes(), picture) || content.Header().Get("Content-Type") != "image/png" || !strings.Contains(content.Header().Get("Content-Security-Policy"), "sandbox") {
				t.Fatalf("%d %v", content.Code, content.Header())
			}

			if response := uploadURLImport(t, server, file.ID); response.Code != http.StatusOK {
				t.Fatalf("%d %s", response.Code, response.Body)
			}
			waitForTestBackgroundIdle(t, client)
			release := httptest.NewRecorder()
			server.Handler().ServeHTTP(release, httptest.NewRequest(http.MethodDelete, "/api/v1/url-imports", strings.NewReader(`{"ids":["`+file.ID+`","unknown"]}`)))
			if release.Code != http.StatusNoContent || len(filesIn(t, dir)) != 0 {
				t.Fatalf("%d, left = %v", release.Code, filesIn(t, dir))
			}
			info, err := client.GetFileInfoByPath(filepath.Join(filepath.Dir(dir), "photo.png"))
			if err != nil || info.Size != int64(len(picture)) {
				t.Fatalf("%+v %v", info, err)
			}
			info, err = client.ResolveManagedStorage(info)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(fileStoragePath(info)); err != nil {
				t.Fatalf("library file is gone after releasing the download: %v", err)
			}

			if response := uploadURLImport(t, server, file.ID); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "paste the link again") {
				t.Fatalf("%d %s", response.Code, response.Body)
			}
		})
	}
}

func uploadURLImport(t *testing.T, server *Server, id string) *httptest.ResponseRecorder {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": {`form-data; name="files"; filename="photo.png"`},
		"Content-Type":        {urlImportPartType},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = part.Write([]byte(id))
	_ = form.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/uploads", &body)
	request.Header.Set("Content-Type", form.FormDataContentType())
	recorder := httptest.NewRecorder()
	server.Handler().ServeHTTP(recorder, request)
	return recorder
}

func TestURLImportRejections(t *testing.T) {
	server, _, dir := newURLImportTestServer(t, false)
	server.cfg.Uploads.MaxFileSizeBytes = 1000
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/page.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("<!doctype html><html><body>Log in</body></html>"))
		case "/big.png":
			_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n"))
			w.(http.Flusher).Flush() // no Content-Length
			_, _ = w.Write(make([]byte, 5000))
		case "/cut.png":
			w.Header().Set("Content-Length", "900")
			_, _ = w.Write(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 600)...))
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	for address, code := range map[string]string{
		site.URL + "/page.jpg":    "not_media",
		site.URL + "/big.png":     "payload_too_large",
		site.URL + "/cut.png":     "download_failed",
		site.URL + "/missing.png": "download_failed",
		"file:///etc/passwd":      "invalid_url",
		"example.com/a.png":       "invalid_url",
	} {
		if _, event := importURL(t, server, address); event.Error == nil || event.Error.Code != code {
			t.Errorf("%s: %+v, want %s", address, event.Error, code)
		}
	}

	server.urlImports.client = newURLImportClient(requirePublicAddress)
	if response, event := importURL(t, server, site.URL+"/missing.png"); response.Code != http.StatusForbidden || event.Error.Code != "private_address" {
		t.Errorf("private address: %d %s", response.Code, response.Body)
	}
	if left := filesIn(t, dir); len(left) != 0 {
		t.Errorf("left = %v", left)
	}
}

func TestURLImportStopsWhenThePageGoesAway(t *testing.T) {
	server, _, dir := newURLImportTestServer(t, false)
	started := make(chan struct{})
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 600)...))
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	}))
	defer site.Close()
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	request := httptest.NewRequest(http.MethodPost, "/api/v1/url-imports", strings.NewReader(`{"url":"`+site.URL+`/a.png"}`)).WithContext(ctx)
	server.Handler().ServeHTTP(httptest.NewRecorder(), request)
	if left := filesIn(t, dir); len(left) != 0 || len(server.urlImports.entries) != 0 {
		t.Fatalf("left = %v", left)
	}
}

func TestURLImportsBelongToTheirUserAndDoNotOutliveARestart(t *testing.T) {
	server, _, dir := newURLImportTestServer(t, false)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "download-1")
	if err := os.WriteFile(path, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	entry := &urlImport{ownerID: "one", path: path}
	if err := server.urlImports.add(entry); err != nil {
		t.Fatal(err)
	}
	server.urlImports.remove("two", entry.id)
	if _, ok := server.urlImports.get("two", entry.id); ok {
		t.Fatal("another user can read the download")
	}
	if _, ok := server.urlImports.get("one", entry.id); !ok {
		t.Fatal("another user could remove the download")
	}
	removeLeftoverURLImports(server.cfg.Uploads.Targets)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("leftover downloads were kept")
	}
}

func TestPublicAddresses(t *testing.T) {
	for address, public := range map[string]bool{
		"93.184.216.34": true, "2606:2800:220:1::1": true,
		"127.0.0.1": false, "10.0.0.1": false, "192.168.1.1": false, "169.254.169.254": false, "100.100.1.1": false,
		"0.0.0.0": false, "::1": false, "::ffff:127.0.0.1": false, "fe80::1": false, "fd00::1": false,
		"64:ff9b::7f00:1": false, "224.0.0.1": false,
	} {
		if got := isPublicAddress(netip.MustParseAddr(address)); got != public {
			t.Errorf("%s public = %v", address, got)
		}
	}
}

func TestURLImportTypesAndNames(t *testing.T) {
	const jpeg, zip = "\xff\xd8\xff\xe0", "PK\x03\x04"
	for _, test := range []struct{ head, declared, name, wantType, wantName string }{
		{jpeg, "text/plain", "a.jpg", "image/jpeg", "a.jpg"},
		{jpeg, "image/jpeg", "HBx7.php", "image/jpeg", "HBx7.php.jpg"},
		{jpeg, "", "/", "image/jpeg", "download.jpg"},
		{"\x1a\x45\xdf\xa3", "video/x-matroska", "clip.mkv", "video/x-matroska", "clip.mkv"},
		{"\x00\x00\x00\x1cftypavif", "image/avif", "pic", "image/avif", "pic.avif"},
		{zip, "application/zip", "book.cbz", "application/vnd.comicbook+zip", "book.cbz"},
		{zip, "application/zip", "setup.zip", "", ""},
		{"<html>", "video/mp4", "a.mp4", "", ""},
		{"hello", "text/plain", "a.txt", "", ""},
		{"%PDF-1.7", "application/pdf", "a.pdf", "", ""},
	} {
		kind, ok := urlImportType([]byte(test.head), test.declared, test.name)
		if ok != (test.wantType != "") || ok && kind != test.wantType {
			t.Errorf("%+v: type = %q %v", test, kind, ok)
		} else if ok {
			if name := urlImportNameForType(test.name, kind); name != test.wantName {
				t.Errorf("%+v: name = %q", test, name)
			}
		}
	}
	if name := urlImportNameForType(strings.Repeat("ü", 300)+".jpg", "image/jpeg"); len(name) > 160 || !strings.HasSuffix(name, "ü.jpg") {
		t.Errorf("long name = %q", name)
	}
}
