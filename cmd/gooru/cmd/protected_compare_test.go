package cmd

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gooru.local/gooru"
	"gooru.local/internal/database"
	"gooru.local/internal/serve"
	"gooru.local/internal/smartsearch"
	"gooru.local/types"
)

const helperCallsEnv = "LEAK_TEST_HELPER_CALLS"

// openAtStart is what whoever runs the tests left open for them, as GitHub does.
// Programs that Gooru starts get it too, but not from Gooru.
var openAtStart []string

// TestMain lets the test binary stand in for the smart search model: the server
// starts its own program for that, which is this one here.
func TestMain(m *testing.M) {
	calls := os.Getenv(helperCallsEnv)
	if calls == "" || len(os.Args) < 2 || os.Args[1] != smartsearch.Command {
		openAtStart = openFiles()
		os.Exit(m.Run())
	}
	if err := os.WriteFile(filepath.Join(calls, fmt.Sprintf("helper.%d.args", os.Getpid())), []byte(strings.Join(os.Args[1:], "\n")), 0o600); err != nil {
		os.Exit(1)
	}
	if err := noteInherited(filepath.Join(calls, fmt.Sprintf("helper.%d", os.Getpid()))); err != nil {
		os.Exit(1)
	}
	for {
		_, data, err := smartsearch.ReadMessage(os.Stdin)
		if err != nil {
			os.Exit(0)
		}
		// Like the real one, the answer depends on what was asked.
		sum := fnv.New64a()
		_, _ = sum.Write(data)
		var answer []byte
		for i := range smartsearch.VectorLen {
			answer = binary.LittleEndian.AppendUint32(answer, math.Float32bits(float32(sum.Sum64()>>(i%56)&0xff)-127))
		}
		if smartsearch.WriteMessage(os.Stdout, smartsearch.StatusOK, answer) != nil {
			os.Exit(1)
		}
	}
}

// noteInherited writes down what recordCalls does for other programs.
func noteInherited(path string) error {
	limits, err := os.ReadFile("/proc/self/limits")
	if err != nil {
		return nil // not Linux
	}
	open := strings.Join(openFiles(), "\n")
	return errors.Join(os.WriteFile(path+".limits", limits, 0o600), os.WriteFile(path+".open", []byte(open), 0o600))
}

// openFiles lists what this process has open, apart from its input and output
// and what Go opens for itself. It is empty where the system does not tell.
func openFiles() []string {
	var open []string
	entries, _ := os.ReadDir("/proc/self/fd")
	for _, entry := range entries {
		target, err := os.Readlink("/proc/self/fd/" + entry.Name())
		if err != nil || slices.Contains([]string{"0", "1", "2"}, entry.Name()) {
			continue
		}
		if !strings.HasPrefix(target, "anon_inode:") && !strings.HasPrefix(target, "/proc/") && !strings.HasPrefix(target, "/sys/") {
			open = append(open, target)
		}
	}
	return open
}

// compareLibrary is what goes into a library. Two of them only differ in what
// has to stay private.
type compareLibrary struct {
	word  string // in names, tags, texts and searches
	shade uint8
	video string // an ffmpeg source
}

// TestProtectedModeGivesNothingAwayWithoutTheKey needs no idea of what a leak
// looks like. It uses the same library with two keys, and another library that
// differs only in its contents, and compares what an outsider could see of
// each. Whatever is the same for both keys, but not for the other contents, was
// made from the contents without the key: a name, a hash, a guessable address.
// Random values differ between all of them and fixed ones never do, so neither
// has to be known here.
func TestProtectedModeGivesNothingAwayWithoutTheKey(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg unavailable")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe unavailable")
	}
	// Each run finds its library at the same place, as if it was the only one.
	place := filepath.Join(t.TempDir(), "library")
	first, second := t.TempDir(), t.TempDir()
	prepareCompareLibrary(t, ffmpeg, place, first, compareLibrary{word: "harbour", shade: 40, video: "testsrc"})
	prepareCompareLibrary(t, ffmpeg, place, second, compareLibrary{word: "orchard", shade: 90, video: "testsrc2"})

	key := byte(0)
	look := func(saved, word string) map[string]string {
		key++
		return useCompareLibrary(t, ffmpeg, ffprobe, place, saved, word, key)
	}
	var leaks map[string]string
	// Chance, such as a log line that only appears when something is slow, does
	// not strike every time.
	for round := range 3 {
		found := madeWithoutKey(look(first, "harbour"), look(first, "harbour"), look(second, "orchard"))
		if round > 0 {
			for value := range found {
				if _, before := leaks[value]; !before {
					delete(found, value)
				}
			}
		}
		if leaks = found; len(leaks) == 0 {
			return
		}
	}
	for value, where := range leaks {
		t.Errorf("%q depends on the contents of the library, but not on the key: %.300s", value, where)
	}
}

// madeWithoutKey returns what both runs with the same contents have in common,
// but not with the run with other contents.
func madeWithoutKey(same, sameOtherKey, other map[string]string) map[string]string {
	found := map[string]string{}
	for value, where := range same {
		_, again := sameOtherKey[value]
		if _, fixed := other[value]; again && !fixed {
			found[value] = where
		}
	}
	return found
}

func TestMadeWithoutKey(t *testing.T) {
	seen := func(text string) map[string]string {
		values := map[string]string{}
		addValues(values, text)
		return values
	}
	got := madeWithoutKey(seen("/files/1?v=hashA key1A random1"), seen("/files/1?v=hashA key2A random2"), seen("/files/1?v=hashB key3B random3"))
	if len(got) != 1 || got["hashA"] == "" {
		t.Fatalf("found %v, want only hashA", got)
	}
}

var valuePattern = regexp.MustCompile(`[\pL\pN_]+`)

// addValues notes each word, number and code in the text, and where it was.
func addValues(values map[string]string, text string) {
	for _, value := range valuePattern.FindAllString(text, -1) {
		if _, ok := values[value]; !ok {
			values[value] = text
		}
	}
}

// prepareCompareLibrary makes a library that is not protected yet, and saves it.
// Its files get the same IDs and times whatever they contain.
func prepareCompareLibrary(t *testing.T, ffmpeg, place, saved string, library compareLibrary) {
	t.Helper()
	uploads := filepath.Join(place, "uploads")
	model := filepath.Join(place, "cache", "smart-search-model")
	for _, dir := range []string{uploads, model} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	defer os.RemoveAll(place)
	video := filepath.Join(uploads, library.word+".mkv")
	if out, err := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", library.video+"=size=64x48:rate=5:duration=2",
		"-metadata", "title="+library.word, "-c:v", "mpeg4", video).CombinedOutput(); err != nil {
		t.Fatalf("make video: %v: %s", err, out)
	}
	picture := comparePicture(t, library.shade)
	for path, content := range map[string][]byte{
		filepath.Join(uploads, library.word+".png"): picture,
		filepath.Join(uploads, library.word+".cbz"): leakComic(t, picture),
		filepath.Join(uploads, library.word+".txt"): []byte("a text about " + library.word),
		filepath.Join(uploads, library.word+".jpg"): []byte("no picture, but " + library.word),
		filepath.Join(model, "ready"):               nil, // or it would be downloaded
	} {
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var paths []string
	for _, ext := range []string{".png", ".mkv", ".cbz", ".txt", ".jpg"} {
		path := filepath.Join(uploads, library.word+ext)
		if err := os.Chtimes(path, compareTime, compareTime); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}

	db := filepath.Join(place, "gooru.db")
	if err := gooru.Init(db, types.StrategyFull, false); err != nil {
		t.Fatal(err)
	}
	client, err := gooru.New(db, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if _, err := client.TagFiles([]string{path}, []string{library.word}, nil, false); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := database.NewStore(db, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.DB.Exec(`UPDATE locations SET public_id = printf('file_%032x', id), added_at = ?`, compareTime.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	copyCompareLibrary(t, place, saved)
}

var compareTime = time.Unix(1_700_000_000, 0)

func comparePicture(t *testing.T, shade uint8) []byte {
	t.Helper()
	picture := image.NewGray(image.Rect(0, 0, 64, 48))
	for i := range picture.Pix {
		picture.Pix[i] = shade
	}
	picture.SetGray(1, 1, color.Gray{Y: 255 - shade})
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// copyCompareLibrary keeps the times, which protected mode does not hide.
func copyCompareLibrary(t *testing.T, from, to string) {
	t.Helper()
	if err := os.CopyFS(to, os.DirFS(from)); err != nil {
		t.Fatal(err)
	}
	err := filepath.WalkDir(from, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		return os.Chtimes(filepath.Join(to, rel), info.ModTime(), info.ModTime())
	})
	if err != nil {
		t.Fatal(err)
	}
}

var (
	apiAddress = regexp.MustCompile(`/api/v1/[^"'\s<>\\]*`)
	// How long something took, and when, is not about the library.
	clockValues = regexp.MustCompile(`\b(time|duration)=\S+|\b\d\d:\d\d:\d\d\.\d+\b`)
)

// useCompareLibrary protects a saved library with a key and uses it. It returns
// what an outsider could see: addresses, the names of files, the log and the
// arguments of programs. How large files are is not hidden and left out.
func useCompareLibrary(t *testing.T, ffmpeg, ffprobe, place, saved, word string, key byte) map[string]string {
	t.Helper()
	copyCompareLibrary(t, saved, place)
	defer os.RemoveAll(place)
	tools, calls := t.TempDir(), t.TempDir()
	t.Setenv(helperCallsEnv, calls)

	uploads := filepath.Join(place, "uploads")
	cfg := serve.DefaultConfig(filepath.Join(place, "gooru.db"))
	cfg.Auth.Enabled = false
	cfg.Encryption.Enabled = true
	cfg.Encryption.Key = bytes.Repeat([]byte{key}, 32)
	cfg.Media.CacheDir = filepath.Join(place, "cache")
	cfg.Uploads.Enabled = true
	cfg.Uploads.Targets = []serve.UploadTarget{{ID: "default", Name: "Default", Path: uploads}}
	cfg.SmartSearch.Enabled = true
	cfg.UI.SearchEngines = []string{"saucenao"}
	cfg.Tools.FFmpegPath = recordCalls(t, tools, calls, "ffmpeg", ffmpeg)
	cfg.Tools.FFprobePath = recordCalls(t, tools, calls, "ffprobe", ffprobe)

	seen := map[string]string{}
	printed := captureOutput(t)
	server, stop := startLeakServer(t, cfg)
	newNames := watchNames(t, uploads)
	// try is for files that cannot be shown: what is said about them counts too.
	try := func(method, target, contentType string, body []byte, header ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, bytes.NewReader(body))
		req.Header.Set("Content-Type", contentType)
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		rec := httptest.NewRecorder()
		server.Handler().ServeHTTP(rec, req)
		addValues(seen, target)
		if location := rec.Header().Get("Location"); location != "" {
			addValues(seen, location)
		}
		if kind := rec.Header().Get("Content-Type"); strings.Contains(kind, "json") || strings.Contains(kind, "html") {
			text := strings.ReplaceAll(rec.Body.String(), `\/`, "/")
			for _, address := range apiAddress.FindAllString(text, -1) {
				addValues(seen, address)
			}
		}
		return rec
	}
	request := func(method, target, contentType string, body []byte, header ...string) []byte {
		t.Helper()
		rec := try(method, target, contentType, body, header...)
		if rec.Code < 200 || rec.Code > 299 {
			t.Fatalf("%s %s: status %d: %s", method, target, rec.Code, rec.Body.String())
		}
		return rec.Body.Bytes()
	}
	post := func(target string, body any, answer any) {
		t.Helper()
		encoded, _ := json.Marshal(body)
		got := request(http.MethodPost, target, "application/json", encoded)
		if answer != nil {
			if err := json.Unmarshal(got, answer); err != nil {
				t.Fatal(err)
			}
		}
	}
	search := func(query string) []serve.FileDTO {
		t.Helper()
		var page struct{ Files []serve.FileDTO }
		post("/api/v1/files/search", map[string]any{"query": query, "limit": 50}, &page)
		return page.Files
	}
	waitFor := func(what string, done func() bool) {
		t.Helper()
		for deadline := time.Now().Add(time.Minute); !done(); time.Sleep(20 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("%s took too long", what)
			}
		}
	}

	files := search(word)
	if len(files) != 5 {
		t.Fatalf("%d of 5 files found", len(files))
	}
	slices.SortFunc(files, func(a, b serve.FileDTO) int { return strings.Compare(a.ID, b.ID) })
	for _, file := range files {
		request(http.MethodGet, file.MediaURLs.Content, "", nil)
		try(http.MethodGet, file.MediaURLs.Thumbnail, "", nil)
		try(http.MethodGet, file.MediaURLs.Preview, "", nil)
		request(http.MethodGet, "/api/v1/files/"+file.ID+"/search/saucenao", "", nil)
		if strings.HasSuffix(file.Name, ".cbz") {
			request(http.MethodGet, "/api/v1/comics/"+file.ID, "", nil)
			request(http.MethodGet, "/api/v1/comics/"+file.ID+"/0", "", nil)
		}
	}
	waitFor("looking at the files for smart search", func() bool {
		var status serve.SmartSearchStatusResponse
		if err := json.Unmarshal(request(http.MethodGet, "/api/v1/smart-search", "", nil), &status); err != nil {
			t.Fatal(err)
		}
		return status.Files > 0 && status.IndexedFiles == status.Files
	})
	if len(search(`"@smart:a `+word+`"`)) == 0 || len(search("@similar_to:"+files[0].ID)) == 0 {
		t.Fatal("smart search found nothing")
	}

	var selection struct{ ID string }
	post("/api/v1/file-selections", map[string]any{"query": word}, &selection)
	var download struct{ URL string }
	post("/api/v1/file-downloads", map[string]any{"selection_id": selection.ID}, &download)
	request(http.MethodGet, download.URL, "", nil)
	post("/api/v1/ui-state", map[string]any{"query": word}, nil)
	post("/api/v1/files/tags", map[string]any{"file_ids": []string{files[0].ID}, "tags": []string{word + "_other"}}, nil)
	body, contentType := leakUpload(t, word+"-new.txt", "default", []byte("another text about "+word))
	request(http.MethodPost, "/api/v1/uploads", contentType, body)
	for _, file := range files {
		if strings.HasSuffix(file.Name, ".txt") {
			request(http.MethodPut, "/api/v1/files/"+file.ID+"/content", "text/plain", []byte("changed "+word), "If-Match", `"`+file.ContentID+`"`)
		}
	}
	request(http.MethodDelete, "/api/v1/files/"+files[0].ID, "application/json", []byte(`{"mode":"delete"}`))
	waitFor("deleting a file", func() bool { return len(search(word)) == 4 })
	stop()

	for _, name := range newNames() {
		addValues(seen, "in the upload folder for a while: "+name)
	}
	err := filepath.WalkDir(place, func(path string, _ fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(place, path)
		addValues(seen, "on disk: "+rel)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(printed()) {
		addValues(seen, "in the log: "+clockValues.ReplaceAllString(line, ""))
	}
	programs := map[string]bool{}
	arguments, err := filepath.Glob(filepath.Join(calls, "*.args"))
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range arguments {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		program, _, _ := strings.Cut(filepath.Base(path), ".")
		programs[program] = true
		addValues(seen, "arguments of "+program+": "+string(data))
	}
	if len(programs) != 3 {
		t.Fatalf("only %v ran, the test does not do what it should", programs)
	}
	checkInherited(t, calls)
	return seen
}
