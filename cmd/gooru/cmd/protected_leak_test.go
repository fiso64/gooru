package cmd

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"io/fs"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/image/bmp"
	"gooru.local/gooru"
	"gooru.local/internal/encryptedfile"
	"gooru.local/internal/serve"
	"gooru.local/types"
)

// leakMarker is in everything the test gives to Gooru: names, tags, contents
// and searches. It must not be readable anywhere outside of Gooru.
const leakMarker = "zzleakmarker"

// TestProtectedModeLeavesNothingReadable uses a protected library the way a
// person does and then looks at what an outsider could: the files, the log and
// the programs that were started. It knows nothing about how the features work,
// so it also holds for those added later, as long as they are used here.
func TestProtectedModeLeavesNothingReadable(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe unavailable")
	}

	root, tools := t.TempDir(), t.TempDir()
	video := makeLeakVideo(t, ffmpeg, filepath.Join(tools, "clip.mkv"))
	calls := filepath.Join(tools, "calls")
	if err := os.Mkdir(calls, 0o700); err != nil {
		t.Fatal(err)
	}

	cfg := serve.DefaultConfig(filepath.Join(root, "gooru.db"))
	uploads, second := filepath.Join(root, "uploads"), filepath.Join(root, "second")
	cfg.Auth.Enabled = false
	cfg.Encryption.Enabled = true
	cfg.Encryption.Key = bytes.Repeat([]byte{0x5a}, 32)
	cfg.Media.CacheDir = filepath.Join(root, "cache")
	cfg.Uploads.Enabled = true
	cfg.Uploads.Targets = []serve.UploadTarget{{ID: "default", Name: "Default", Path: uploads}, {ID: "second", Name: "Second", Path: second}}
	cfg.Tools.FFmpegPath = recordCalls(t, tools, calls, "ffmpeg", ffmpeg)
	cfg.Tools.FFprobePath = recordCalls(t, tools, calls, "ffprobe", ffprobe)

	// What a library that was not protected so far may have lying around.
	if err := gooru.Init(cfg.Database.Path, types.StrategyFull, false); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"uploads/.gooru-upload-staging/operation-1/request-1/.gooru-upload-1",
		"uploads/.gooru-url-imports/1/file",
		"cache/ec/.gooru-derivative-123",
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("left over "+leakMarker), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.Mkdir(second, 0o700); err != nil {
		t.Fatal(err)
	}
	newNames := map[string]func() []string{uploads: watchNames(t, uploads), second: watchNames(t, second)}
	routes := newRouteCoverage(t)
	printed := captureOutput(t)
	key := base64.StdEncoding.EncodeToString(cfg.Encryption.Key)
	t.Setenv("GOORU_ENCRYPTION_KEY", key)
	// Whatever needs the computer's temporary folder fails from here on.
	t.Setenv("TMPDIR", filepath.Join(root, "no-temp-folder"))

	// ImageMagick, which libvips asks about formats it does not know, uses files
	// for pictures above its limits. Here that is every picture.
	for _, limit := range []string{"AREA", "MEMORY", "MAP"} {
		t.Setenv("MAGICK_"+limit+"_LIMIT", "1KB")
	}

	server, stop := startLeakServer(t, cfg)

	request := func(method, target, contentType string, body []byte, header ...string) []byte {
		t.Helper()
		req := httptest.NewRequest(method, target, bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		routes.use(req)
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		if rec.Code < 200 || rec.Code > 299 {
			t.Fatalf("%s %s: status %d: %s", method, target, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	search := func(query string) []serve.FileDTO {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"query": query, "limit": 50})
		var page struct {
			Files []serve.FileDTO `json:"files"`
		}
		if err := json.Unmarshal(request(http.MethodPost, "/api/v1/files/search", "application/json", body), &page); err != nil {
			t.Fatal(err)
		}
		return page.Files
	}

	picture := leakPicture(t, 40)
	contents := map[string][]byte{
		".png": picture,
		".mkv": video,
		".cbz": leakComic(t, leakPicture(t, 50)),
		".txt": []byte("a text about " + leakMarker),
		".jpg": leakBitmap(t), // the content counts, not the name
	}
	for ext, content := range contents {
		body, contentType := leakUpload(t, leakMarker+ext, "default", content)
		request(http.MethodPost, "/api/v1/uploads", contentType, body)
	}
	// Again, which adds nothing, and the same name for something else, which
	// gets another name, in both folders.
	again, contentType := leakUpload(t, leakMarker+".png", "default", picture)
	request(http.MethodPost, "/api/v1/uploads", contentType, again)
	for i, target := range []string{"default", "second", "second"} {
		body, contentType := leakUpload(t, leakMarker+".png", target, leakPicture(t, 70+i))
		request(http.MethodPost, "/api/v1/uploads", contentType, body)
	}
	files := search(leakMarker + "_tag")
	uploaded := len(contents) + 3
	if len(files) != uploaded {
		t.Fatalf("%d of %d uploads found", len(files), uploaded)
	}
	replaced := 0
	for _, file := range files {
		base := "/api/v1/files/" + file.ID
		ext := filepath.Ext(file.Name)
		if got := request(http.MethodGet, base+"/content", "", nil); file.Name == leakMarker+ext && file.Size == int64(len(contents[ext])) && !bytes.Equal(got, contents[ext]) {
			t.Errorf("%s: served content differs", ext)
		}
		switch ext {
		case ".txt":
			request(http.MethodPut, base+"/content", "text/plain", []byte("changed "+leakMarker), "If-Match", `"`+file.ContentID+`"`)
		case ".png":
			request(http.MethodGet, base+"/thumbnail", "", nil)
			request(http.MethodGet, base+"/preview", "", nil)
			replaced++
			request(http.MethodPut, base+"/content", "image/png", leakPicture(t, 80+replaced), "If-Match", `"`+file.ContentID+`"`)
		default:
			request(http.MethodGet, base+"/thumbnail", "", nil)
			request(http.MethodGet, base+"/preview", "", nil)
		}
		if ext == ".cbz" {
			request(http.MethodGet, "/api/v1/comics/"+file.ID, "", nil)
			request(http.MethodGet, "/api/v1/comics/"+file.ID+"/0", "", nil)
		}
	}
	post := func(target string, body any) []byte {
		t.Helper()
		encoded, _ := json.Marshal(body)
		return request(http.MethodPost, target, "application/json", encoded)
	}
	id := files[0].ID
	post("/api/v1/files/around", map[string]any{"query": leakMarker + "_tag", "file_id": id, "count": 2})
	post("/api/v1/files/tags", map[string]any{"file_ids": []string{id}, "tags": []string{leakMarker + "_other"}})
	post("/api/v1/tags/rename", map[string]any{"from": leakMarker + "_other", "to": leakMarker + "_new"})
	post("/api/v1/upload-matches", map[string]any{"sizes": []int64{1}, "hashes": []string{leakMarker}})
	var selection struct{ ID string }
	if err := json.Unmarshal(post("/api/v1/file-selections", map[string]any{"query": leakMarker + "_tag"}), &selection); err != nil {
		t.Fatal(err)
	}
	post("/api/v1/file-selections/"+selection.ID+"/members", map[string]any{"file_ids": []string{id}})
	var download struct{ URL string }
	if err := json.Unmarshal(post("/api/v1/file-downloads", map[string]any{"selection_id": selection.ID}), &download); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{
		download.URL, "/api/v1/files?query=" + leakMarker + "_tag", "/api/v1/tags?q=" + leakMarker, "/api/v1/tags/namespaces",
		"/api/v1/search/suggestions?q=" + leakMarker, "/api/v1/external-links", "/api/v1/upload-targets",
		"/api/v1/smart-search", "/api/v1/maintenance-jobs", "/api/v1/operations", "/api/v1/build", "/api/v1/health", "/api/v1/ui-config",
	} {
		request(http.MethodGet, target, "", nil)
	}
	var operations struct{ Items []struct{ ID string } }
	if err := json.Unmarshal(request(http.MethodGet, "/api/v1/operations", "", nil), &operations); err != nil {
		t.Fatal(err)
	}
	if len(operations.Items) == 0 {
		t.Fatal("no operations")
	}
	request(http.MethodGet, "/api/v1/operations/"+operations.Items[0].ID, "", nil)

	request(http.MethodDelete, "/api/v1/files/"+files[0].ID, "application/json", []byte(`{"mode":"delete"}`))
	for deadline := time.Now().Add(10 * time.Second); len(search(leakMarker+"_tag")) != uploaded-1; {
		if time.Now().After(deadline) {
			t.Fatal("the file was not deleted")
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()

	checkDisk(t, root)
	for dir, names := range newNames {
		for _, name := range names() {
			if !strings.HasPrefix(name, ".gooru-") {
				t.Errorf("%s was in the %s folder for a while", name, filepath.Base(dir))
			}
		}
	}
	shown := map[string]bool{}
	for line := range strings.Lines(printed()) {
		// Once per kind of line is enough.
		if kind := strings.SplitN(line, ":", 2)[0]; strings.Contains(line, leakMarker) && !shown[kind] {
			shown[kind] = true
			t.Errorf("the log has a marker: %.300s", line)
		}
	}
	routes.check(t)
	checkCalls(t, calls, key)
	checkInherited(t, calls)
}

// startLeakServer starts a protected library the way serve does, without a port.
func startLeakServer(t *testing.T, cfg serve.Config) (server *serve.Server, stop func()) {
	t.Helper()
	client, err := openConfiguredClient(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := ensureStorageEncryptionReady(cfg, client); err != nil {
		t.Fatal(err)
	}
	keys, err := configuredEncryptionKeys(cfg)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Encryption.Key = keys.Media
	server = serve.NewServerWithLibrary(cfg, serve.NewGooruLibrary(client, true))
	runtime, err := server.NewBackgroundRuntime(client, "test-leaks")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { defer close(stopped); _ = runtime.Run(ctx) }()
	stop = sync.OnceFunc(func() {
		cancel()
		<-stopped
		_ = client.Close()
	})
	t.Cleanup(stop)
	return server, stop
}

// captureOutput returns what is logged or printed from now on.
func captureOutput(t *testing.T) func() string {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "output"))
	if err != nil {
		t.Fatal(err)
	}
	stdout, stderr, logger := os.Stdout, os.Stderr, slog.Default()
	os.Stdout, os.Stderr = out, out
	slog.SetDefault(slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	restore := func() {
		os.Stdout, os.Stderr = stdout, stderr
		slog.SetDefault(logger)
	}
	t.Cleanup(func() { restore(); _ = out.Close() })
	return func() string {
		restore()
		data, err := os.ReadFile(out.Name())
		if err != nil || len(data) == 0 {
			t.Fatalf("nothing was printed, not even by the test's own requests (%v)", err)
		}
		return string(data)
	}
}

// mayBeOnDisk is everything a protected library may consist of once it is
// idle. What is not listed fails the test, so that something new on disk is
// looked at by a person before it ships.
var mayBeOnDisk = []struct {
	path      *regexp.Regexp
	encrypted bool // as a file of its own, rather than page by page
}{
	{regexp.MustCompile(`^gooru\.db(-wal|-shm|-journal)?$`), false},
	{regexp.MustCompile(`^(uploads|second)/\.gooru-protected-v1/[0-9a-f]{2}/[0-9a-f]{48}$`), true},
	{regexp.MustCompile(`^cache/protected-v2/[0-9a-f]{2}/[0-9a-f]{64}\.(jpg|png)$`), true},
	// Put there by the test, as unfinished work of an earlier version. The
	// web server removes the downloads when it starts to listen.
	{regexp.MustCompile(`^uploads/\.gooru-url-imports/1/file$`), true},
	{regexp.MustCompile(`^uploads/\.gooru-upload-staging/operation-1/request-1/\.gooru-upload-1$`), true},
}

// mayBeEmpty are folders that stay for the next file. They are the same for
// every library, or say no more than the number of files does.
var mayBeEmpty = regexp.MustCompile(`^(uploads|second)/\.gooru-(replace|upload-staging|protected-v1/[0-9a-f]{2})$`)

// checkDisk wants every file to be one that is expected, and encrypted. Looking
// for markers is not enough: a thumbnail shows the picture without having any
// of its bytes. Folders have to have something in them.
func checkDisk(t *testing.T, root string) {
	t.Helper()
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			children, err := os.ReadDir(path)
			if err == nil && len(children) == 0 && !mayBeEmpty.MatchString(rel) {
				t.Errorf("%s is an empty folder that was left behind", rel)
			}
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		if bytes.Contains(data, []byte(leakMarker)) {
			t.Errorf("%s has a marker in it", rel)
		}
		if bytes.HasPrefix(data, []byte("SQLite format 3")) {
			t.Errorf("%s is a database that is not encrypted", rel)
		}
		for _, may := range mayBeOnDisk {
			if !may.path.MatchString(rel) {
				continue
			}
			if encrypted, err := encryptedfile.IsEncryptedFile(path); may.encrypted && (err != nil || !encrypted) {
				t.Errorf("%s is not encrypted (%v)", rel, err)
			}
			return nil
		}
		t.Errorf("%s is not something a protected library should have", rel)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 10 {
		t.Errorf("only %d files to check, the test does not do what it should", checked)
	}
}

// recordCalls makes a program that notes its arguments and environment before
// it becomes the real one.
func recordCalls(t *testing.T, dir, calls, name, real string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + calls + "'/" + name + ".$$.args\nenv > '" + calls + "'/" + name + ".$$.env\n" +
		// Only Linux tells.
		"if [ -r /proc/$$/limits ]; then\n" +
		"cat /proc/$$/limits > '" + calls + "'/" + name + ".$$.limits\n" +
		"for file in /proc/$$/fd/*; do case \"${file##*/}\" in [012]) ;; *) readlink \"$file\" ;; esac; done | grep -vxF \"$0\" > '" + calls + "'/" + name + ".$$.open\n" +
		"fi\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func checkCalls(t *testing.T, calls, key string) {
	t.Helper()
	entries, err := os.ReadDir(calls)
	if err != nil {
		t.Fatal(err)
	}
	videos := 0
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(calls, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		call := string(data)
		if strings.Contains(call, key) || strings.Contains(call, "GOORU_") {
			t.Errorf("%s: a program was given Gooru's own settings", entry.Name())
		}
		if !strings.HasSuffix(entry.Name(), ".args") {
			continue
		}
		if strings.Contains(call, leakMarker) || strings.Contains(call, "127.0.0.1") || strings.Contains(call, "@") {
			t.Errorf("%s: arguments give something away:\n%s", entry.Name(), call)
		}
		if strings.Contains(call, "-i\n") {
			videos++
		}
	}
	if videos == 0 {
		t.Error("ffmpeg was never given a video")
	}
}

// checkInherited looks at what programs get from Gooru without anybody asking
// for it: files that are still open, and leave to save their memory in a crash.
func checkInherited(t *testing.T, calls string) {
	t.Helper()
	if goruntime.GOOS != "linux" {
		return
	}
	limits, err := filepath.Glob(filepath.Join(calls, "*.limits"))
	if err != nil || len(limits) == 0 {
		t.Fatalf("no program was looked at: %v", err)
	}
	failed := map[string]bool{}
	for _, path := range limits {
		program, _, _ := strings.Cut(filepath.Base(path), ".")
		if failed[program] {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		// A limit of 0 is not enough: Linux ignores it if crashes go to a program.
		if !coreLimitOfOne.Match(data) {
			failed[program] = true
			t.Errorf("if %s crashes, its memory is saved to disk", program)
		}
		open, err := os.ReadFile(strings.TrimSuffix(path, ".limits") + ".open")
		if err != nil {
			t.Fatal(err)
		}
		files := slices.DeleteFunc(strings.Split(strings.TrimSpace(string(open)), "\n"), func(file string) bool {
			return file == "" || slices.Contains(openAtStart, file)
		})
		if len(files) > 0 {
			failed[program] = true
			t.Errorf("%s can use files that Gooru has open:\n%s", program, strings.Join(files, "\n"))
		}
	}
}

var coreLimitOfOne = regexp.MustCompile(`(?m)^Max core file size +1 +1 `)

func makeLeakVideo(t *testing.T, ffmpeg, path string) []byte {
	t.Helper()
	out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc=size=64x48:rate=5:duration=2",
		"-metadata", "title="+leakMarker, "-c:v", "mpeg4", path).CombinedOutput()
	if err != nil {
		t.Fatalf("make video: %v: %s", err, out)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func leakPicture(t *testing.T, size int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, size, size))); err != nil {
		t.Fatal(err)
	}
	return append(out.Bytes(), leakMarker...)
}

// leakBitmap is in a format that libvips itself cannot read.
func leakBitmap(t *testing.T) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := bmp.Encode(&out, image.NewGray(image.Rect(0, 0, 300, 300))); err != nil {
		t.Fatal(err)
	}
	return append(out.Bytes(), leakMarker...)
}

func leakComic(t *testing.T, page []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	entry, err := archive.Create(leakMarker + "1.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(page); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func leakUpload(t *testing.T, name, target string, content []byte) ([]byte, string) {
	t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, err := form.CreateFormFile("files", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]string{"tags": leakMarker + "_tag", "target_id": target} {
		if err := form.WriteField(field, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := form.Close(); err != nil {
		t.Fatal(err)
	}
	return body.Bytes(), form.FormDataContentType()
}
