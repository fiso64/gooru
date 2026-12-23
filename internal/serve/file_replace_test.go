package serve

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	core "gooru.local/gooru"
	"gooru.local/internal/securekey"
	"gooru.local/types"
)

func newReplaceTestServer(t *testing.T, encrypted bool) (*Server, *core.Client, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "gooru.db")
	writeInitializedTestDB(t, dbPath, types.StrategyFull)
	client, err := core.New(dbPath, false)
	if err != nil {
		t.Fatalf("open client: %v", err)
	}
	t.Cleanup(func() { _ = client.Close() })
	uploads := filepath.Join(dir, "uploads")
	cfg := DefaultConfig(dbPath)
	cfg.Auth.Enabled = false
	cfg.Uploads.Enabled = true
	cfg.Uploads.Targets = []UploadTarget{{ID: "default", Name: "Default", Path: uploads}}
	if encrypted {
		cfg.Encryption.Enabled = true
		cfg.Encryption.Key = bytes.Repeat([]byte{0x5a}, securekey.Size)
	}
	server := NewServerWithLibrary(cfg, NewGooruLibrary(client, false))
	startTestBackgroundRuntime(t, server, client, "test-replace")
	return server, client, uploads
}

func uploadForReplace(t *testing.T, server *Server, client *core.Client, uploads, name string, content []byte, tags ...string) FileDTO {
	t.Helper()
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, uploadBinaryRequest(t, map[string][]byte{name: content}, tags))
	if rec.Code != http.StatusOK {
		t.Fatalf("upload %s: %d %s", name, rec.Code, rec.Body.String())
	}
	waitForTestBackgroundIdle(t, client)
	file, err := client.GetFileInfoByPath(filepath.Join(uploads, name))
	if err != nil {
		t.Fatalf("find %s: %v", name, err)
	}
	return getReplaceTestFile(t, server, client.PublicFileID(file.ID))
}

func getReplaceTestFile(t *testing.T, server *Server, id string) FileDTO {
	t.Helper()
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, "/api/v1/files/"+id))
	return decodeReplaceTestFile(t, rec)
}

func decodeReplaceTestFile(t *testing.T, rec *httptest.ResponseRecorder) FileDTO {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var file FileDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &file); err != nil {
		t.Fatal(err)
	}
	return file
}

func putContent(server *Server, file FileDTO, query string, content []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, "/api/v1/files/"+file.ID+"/content"+query, bytes.NewReader(content))
	req.Header.Set("If-Match", `"`+file.ContentID+`"`)
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, req)
	return rec
}

func servedContent(t *testing.T, server *Server, file FileDTO) string {
	t.Helper()
	rec := httptest.NewRecorder()
	server.Handler().ServeHTTP(rec, authedRequest(http.MethodGet, file.MediaURLs.Content))
	if rec.Code != http.StatusOK {
		t.Fatalf("content status = %d", rec.Code)
	}
	return rec.Body.String()
}

func assertReplaceError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if rec.Code != status || !strings.Contains(rec.Body.String(), `"`+code+`"`) {
		t.Fatalf("got %d %s, want %d %s", rec.Code, rec.Body.String(), status, code)
	}
}

func assertNoReplaceStaging(t *testing.T, uploads string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(uploads, fileReplaceDirName))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("staging left behind: %v", entries)
	}
}

func TestReplaceFileContent(t *testing.T) {
	for name, encrypted := range map[string]bool{"plain": false, "encrypted": true} {
		t.Run(name, func(t *testing.T) {
			server, client, uploads := newReplaceTestServer(t, encrypted)
			red := tinyPNG(t, 7, 5, color.RGBA{R: 200, A: 255})
			before := uploadForReplace(t, server, client, uploads, "cat.png", red, "cat", "artist:someone")
			oldFile, err := server.getFileByPublicID(context.Background(), before.ID)
			if err != nil {
				t.Fatal(err)
			}

			blue := tinyPNG(t, 9, 4, color.RGBA{B: 200, A: 255})
			after := decodeReplaceTestFile(t, putContent(server, before, "?extension=.png", blue))
			if after.ID != before.ID || after.Name != "cat.png" || after.ContentID == before.ContentID {
				t.Fatalf("unexpected file after replacing: %+v", after)
			}
			if got := strings.Join(after.Tags, " "); !strings.Contains(got, "cat") || !strings.Contains(got, "artist:someone") {
				t.Fatalf("tags = %q", got)
			}
			if after.Metadata.ImageWidth == nil || *after.Metadata.ImageWidth != 9 || after.AddedAt != before.AddedAt {
				t.Fatalf("metadata was not refreshed: %+v", after)
			}
			if after.MediaURLs.Thumbnail == before.MediaURLs.Thumbnail || after.MediaURLs.Content == before.MediaURLs.Content {
				t.Fatal("media addresses must change with the content")
			}
			if servedContent(t, server, after) != string(blue) {
				t.Fatal("the new content is not served")
			}
			if encrypted {
				if _, err := os.Stat(fileStoragePath(oldFile)); !os.IsNotExist(err) {
					t.Fatalf("old encrypted content was kept: %v", err)
				}
			}

			// Another type takes over the extension.
			text := []byte("now a note\n")
			note := decodeReplaceTestFile(t, putContent(server, after, "?extension=.txt", text))
			if note.ID != before.ID || note.Name != "cat.txt" || note.MediaKind != "text" || note.Metadata.ImageWidth != nil {
				t.Fatalf("unexpected file after changing the type: %+v", note)
			}
			if servedContent(t, server, note) != string(text) {
				t.Fatal("the text is not served")
			}
			if _, err := os.Stat(filepath.Join(uploads, "cat.png")); !os.IsNotExist(err) {
				t.Fatalf("old file was kept: %v", err)
			}
			if _, err := os.Stat(filepath.Join(uploads, "cat.txt")); os.IsNotExist(err) != encrypted {
				t.Fatalf("plain file under the logical name: %v", err)
			}
			assertNoReplaceStaging(t, uploads)
		})
	}
}

func TestReplaceFileContentRefusals(t *testing.T) {
	for name, encrypted := range map[string]bool{"plain": false, "encrypted": true} {
		t.Run(name, func(t *testing.T) {
			server, client, uploads := newReplaceTestServer(t, encrypted)
			a := uploadForReplace(t, server, client, uploads, "a.txt", []byte("a"), "first")
			b := uploadForReplace(t, server, client, uploads, "b.txt", []byte("b"), "second")
			uploadForReplace(t, server, client, uploads, "a.md", []byte("markdown"))

			stale := a
			stale.ContentID = b.ContentID
			assertReplaceError(t, putContent(server, stale, "", []byte("x")), http.StatusPreconditionFailed, "content_changed")
			assertReplaceError(t, putContent(server, a, "?extension=.md", []byte("x")), http.StatusConflict, "name_conflict")
			assertReplaceError(t, putContent(server, a, "?extension=../x", []byte("x")), http.StatusBadRequest, "invalid_request")
			assertReplaceError(t, putContent(server, a, "", []byte("b")), http.StatusConflict, "duplicate_content")
			missing := a
			missing.ContentID = ""
			assertReplaceError(t, putContent(server, missing, "", []byte("x")), http.StatusBadRequest, "invalid_request")

			server.cfg.Uploads.MaxFileSizeBytes = 4
			assertReplaceError(t, putContent(server, a, "", []byte("too large")), http.StatusRequestEntityTooLarge, "upload_too_large")
			server.cfg.Uploads.MaxFileSizeBytes = 0

			if servedContent(t, server, a) != "a" || getReplaceTestFile(t, server, a.ID).ContentID != a.ContentID {
				t.Fatal("a refused replacement changed the file")
			}
			assertNoReplaceStaging(t, uploads)

			both := decodeReplaceTestFile(t, putContent(server, a, "?allow_duplicate=true", []byte("b")))
			if got := strings.Join(both.Tags, " "); !strings.Contains(got, "first") || !strings.Contains(got, "second") {
				t.Fatalf("tags of equal content must combine, got %q", got)
			}
		})
	}
}

func TestReplaceFileContentOutsideUploadFolders(t *testing.T) {
	server, cleanup := newTestBrowseServer(t)
	defer cleanup()
	file := listTestFiles(t, server, "kind:text", 1).Files[0]
	assertReplaceError(t, putContent(server, file, "", []byte("x")), http.StatusConflict, "file_not_managed")
}

func TestReplaceFileContentAcceptsBodiesAboveTheRequestLimits(t *testing.T) {
	server, client, uploads := newReplaceTestServer(t, false)
	server.cfg.Server.MaxRequestBodyBytes = 1024
	file := uploadForReplace(t, server, client, uploads, "a.txt", []byte("a"))
	large := bytes.Repeat([]byte("0123456789abcdef"), 512*1024)
	after := decodeReplaceTestFile(t, putContent(server, file, "", large))
	if after.Size != int64(len(large)) {
		t.Fatalf("size = %d", after.Size)
	}
}

func TestReplaceDoesNotOverwriteUntrackedFile(t *testing.T) {
	server, client, uploads := newReplaceTestServer(t, false)
	file := uploadForReplace(t, server, client, uploads, "a.txt", []byte("a"))
	other := filepath.Join(uploads, "a.md")
	if err := os.WriteFile(other, []byte("not in the library"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertReplaceError(t, putContent(server, file, "?extension=.md", []byte("x")), http.StatusConflict, "name_conflict")
	if got, _ := os.ReadFile(other); string(got) != "not in the library" {
		t.Fatalf("untracked file now has %q", got)
	}
	if servedContent(t, server, file) != "a" {
		t.Fatal("file changed")
	}
}

func TestReplacementPath(t *testing.T) {
	for _, tc := range [][3]string{
		{"/x/a.jpg", ".JPEG", "/x/a.jpg"},
		{"/x/a.jpg", ".PNG", "/x/a.png"},
		{"/x/a.jpg", "", "/x/a.jpg"},
		{"/x/a.foo", ".bar", "/x/a.bar"},
		{"/x/README", ".md", "/x/README.md"},
	} {
		if got := replacementPath(tc[0], tc[1]); got != tc[2] {
			t.Errorf("replacementPath(%q, %q) = %q, want %q", tc[0], tc[1], got, tc[2])
		}
	}
}

// Stops a replacement where a crash could, and starts the server again.
func TestInterruptedReplacement(t *testing.T) {
	errCrash := errors.New("crash")
	for _, tc := range []struct {
		name      string
		newName   string
		committed bool
	}{
		{name: "same name before commit", newName: "a.txt"},
		{name: "same name after commit", newName: "a.txt", committed: true},
		{name: "new name before commit", newName: "a.md"},
		{name: "new name after commit", newName: "a.md", committed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server, client, uploads := newReplaceTestServer(t, false)
			file := uploadForReplace(t, server, client, uploads, "a.txt", []byte("old"), "kept")
			req := httptest.NewRequest(http.MethodPut, "/", strings.NewReader("new"))
			staging, err := server.stageFileReplacement(req, uploads, file.ID)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(uploads, "a.txt")
			func() {
				defer func() {
					if got := recover(); got != errCrash {
						t.Fatalf("recovered %v", got)
					}
				}()
				_ = swapPlainFile(staging, path, tc.newName, func() error {
					if tc.committed {
						hash, err := client.HashContent(strings.NewReader("new"), 3)
						if err != nil {
							t.Fatal(err)
						}
						if err := client.ReplaceLocationContent(file.ContentID, path, types.LocationInfo{
							Path: filepath.Join(uploads, tc.newName), Hash: hash, Size: 3, Extension: filepath.Ext(tc.newName),
						}); err != nil {
							t.Fatal(err)
						}
					}
					panic(errCrash)
				})
			}()

			server.recoverFileReplacements()

			wantName, wantContent := "a.txt", "old"
			if tc.committed {
				wantName, wantContent = tc.newName, "new"
			}
			after := getReplaceTestFile(t, server, file.ID)
			if after.Name != wantName || servedContent(t, server, after) != wantContent || len(after.Tags) != 1 {
				t.Fatalf("after recovery: %+v", after)
			}
			files, err := filepath.Glob(filepath.Join(uploads, "a.*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 1 || filepath.Base(files[0]) != wantName {
				t.Fatalf("files after recovery: %v", files)
			}
			assertNoReplaceStaging(t, uploads)
		})
	}
}

func TestFailedReplacementRestoresTheFile(t *testing.T) {
	for _, newName := range []string{"a.txt", "a.md"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "a.txt")
		staging := filepath.Join(dir, "staging")
		for _, sub := range []string{"old", "new"} {
			if err := os.MkdirAll(filepath.Join(staging, sub), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.WriteFile(path, []byte("old"), 0o640)
		_ = os.WriteFile(filepath.Join(staging, "content"), []byte("new"), 0o600)
		failure := errors.New("no database")
		if err := swapPlainFile(staging, path, newName, func() error { return failure }); !errors.Is(err, failure) {
			t.Fatalf("error = %v", err)
		}
		if got, _ := os.ReadFile(path); string(got) != "old" {
			t.Fatalf("%s: content = %q", newName, got)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 2 {
			t.Fatalf("%s: left behind %v", newName, entries)
		}
	}
}
