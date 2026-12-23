package smartsearch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The test binary stands in for the helper process.
func TestMain(m *testing.M) {
	if os.Getenv("SMARTSEARCH_FAKE_HELPER") == "" {
		os.Exit(m.Run())
	}
	for {
		_, data, err := ReadMessage(os.Stdin)
		if err != nil {
			os.Exit(0)
		}
		switch string(data) {
		case "crash":
			os.Stderr.WriteString("out of luck")
			os.Exit(3)
		case "bad":
			_ = WriteMessage(os.Stdout, StatusFailed, []byte("not an image"))
		default:
			_ = WriteMessage(os.Stdout, StatusOK, make([]byte, 4*VectorLen))
		}
	}
}

func TestHelperRestartsAfterCrashAndStopsWhenIdle(t *testing.T) {
	starts := 0
	h := newHelper(func() *exec.Cmd {
		starts++
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "SMARTSEARCH_FAKE_HELPER=1")
		return cmd
	}, 300*time.Millisecond)
	defer h.Stop()
	ctx := context.Background()
	if v, err := h.Text(ctx, "cat"); err != nil || len(v) != VectorLen {
		t.Fatalf("answer = %d numbers, %v", len(v), err)
	}
	if _, err := h.Image(ctx, []byte("bad")); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("bad image: %v", err)
	}
	if _, err := h.Text(ctx, "crash"); err == nil || errors.Is(err, ErrUnreadable) || !strings.Contains(err.Error(), "out of luck") {
		t.Fatalf("crash: %v", err)
	}
	if _, err := h.Text(ctx, "cat"); err != nil || starts != 2 {
		t.Fatalf("after the crash: %v, %d starts", err, starts)
	}
	time.Sleep(700 * time.Millisecond)
	h.turn <- struct{}{}
	running := h.cmd != nil
	<-h.turn
	if running {
		t.Fatal("the idle helper still runs")
	}
	if _, err := h.Text(ctx, "cat"); err != nil || starts != 3 {
		t.Fatalf("after the pause: %v, %d starts", err, starts)
	}
}

func TestPrepareModelResumesAndRejectsDamage(t *testing.T) {
	content := bytes.Repeat([]byte("model"), 1000)
	sum := sha256.Sum256(content)
	served := content
	var ranges []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.Header.Get("Range"))
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(served))
	}))
	defer server.Close()
	dir := filepath.Join(t.TempDir(), "model")
	files := []modelFile{{"a", hex.EncodeToString(sum[:]), int64(len(content)), func(from, dir string) error {
		return os.Rename(from, filepath.Join(dir, "a"))
	}}}
	prepare := func() error {
		return prepareModel(context.Background(), dir, server.URL+"/", files, func(int64, int64) {})
	}

	served = bytes.Repeat([]byte("wrong"), 1000)
	if err := prepare(); err == nil || ModelReady(dir) {
		t.Fatalf("damaged download accepted: %v", err)
	}
	served = content
	part := filepath.Join(dir, files[0].sha256[:16]+".part")
	if err := os.WriteFile(part, content[:1234], 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepare(); err != nil || !ModelReady(dir) {
		t.Fatalf("resume: %v", err)
	}
	if last := ranges[len(ranges)-1]; last != "bytes=1234-" {
		t.Fatalf("range = %q", last)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a")); !bytes.Equal(got, content) {
		t.Fatal("the file differs")
	}
	requests := len(ranges)
	if err := prepare(); err != nil || len(ranges) != requests {
		t.Fatalf("a ready model was downloaded again: %v", err)
	}
}

func TestDownloadSurvivesSilentAndBrokenConnections(t *testing.T) {
	defer func(old time.Duration) { downloadStall = old }(downloadStall)
	downloadStall = 100 * time.Millisecond
	content := bytes.Repeat([]byte("model"), 1000)
	sum := sha256.Sum256(content)
	var requests atomic.Int32
	var silent atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		request := requests.Add(1)
		switch {
		case silent.Load() || request == 1:
			<-r.Context().Done()
		case request == 2: // breaks off
			w.Header().Set("Content-Length", strconv.Itoa(len(content)))
			w.Write(content[:2000])
		case request == 3 && r.Header.Get("Range") != "bytes=2000-":
			t.Errorf("range = %q", r.Header.Get("Range"))
		default:
			http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
		}
	}))
	defer server.Close()
	file := modelFile{"a", hex.EncodeToString(sum[:]), int64(len(content)), nil}
	path := filepath.Join(t.TempDir(), "a")
	if err := download(context.Background(), server.URL, path, file, func(int64) {}); err != nil || requests.Load() != 3 {
		t.Fatalf("%d requests: %v", requests.Load(), err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, content) {
		t.Fatal("the file differs")
	}
	silent.Store(true)
	requests.Store(0)
	err := download(context.Background(), server.URL, filepath.Join(t.TempDir(), "b"), file, func(int64) {})
	if err != errStalled || requests.Load() != downloadAttempts {
		t.Fatalf("%d requests: %v", requests.Load(), err)
	}
}

func TestDownloadUsesHTTP1(t *testing.T) {
	content := []byte("model")
	sum := sha256.Sum256(content)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ProtoMajor != 1 {
			t.Errorf("downloads over %s", r.Proto)
		}
		w.Write(content)
	}))
	server.EnableHTTP2 = true
	server.StartTLS()
	defer server.Close()
	transport := downloadClient.Transport.(*http.Transport)
	if transport.TLSClientConfig == nil {
		transport.TLSClientConfig = &tls.Config{}
	}
	transport.TLSClientConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	defer func() { transport.TLSClientConfig = nil }()
	file := modelFile{"a", hex.EncodeToString(sum[:]), int64(len(content)), nil}
	if err := request(context.Background(), server.URL, filepath.Join(t.TempDir(), "a"), file, func(int64) {}); err != nil {
		t.Fatal(err)
	}
}

func TestIndexRanksAndReplaces(t *testing.T) {
	vector := func(at int, second float32) []byte {
		v := make([]float32, VectorLen)
		v[at] = 1
		v[VectorLen-1] = second
		return Quantize(v)
	}
	var x Index
	load := func(id int64, hash string, v []byte) {
		if err := x.Refresh(func(after int64, add func(int64, string, []byte)) error {
			if id > after {
				add(id, hash, v)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	load(1, "a", vector(0, 0))
	load(2, "b", vector(1, 0))
	load(2, "ignored", vector(1, 0))
	score := x.Scores(vector(0, 0.1))
	a, _ := score("a")
	b, _ := score("b")
	if a < 0.99 || b > 0.01 {
		t.Fatalf("scores = %v, %v", a, b)
	}
	if _, ok := score("ignored"); ok {
		t.Fatal("an old entry was read again")
	}
	load(3, "b", vector(0, 0))
	if b, _ := x.Scores(vector(0, 0))("b"); b < 0.99 {
		t.Fatalf("replaced score = %v", b)
	}
}

func TestSimilarToLeavesOutWhatAllShare(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	common := make([]float64, VectorLen)
	for i := range common {
		common[i] = random.NormFloat64()
	}
	vectors := make([][]float64, 40)
	var x Index
	if err := x.Refresh(func(_ int64, add func(int64, string, []byte)) error {
		for n := range vectors {
			v, stored := make([]float64, VectorLen), make([]float32, VectorLen)
			for i := range v {
				v[i] = common[i] + random.NormFloat64()
				stored[i] = float32(v[i])
			}
			add(int64(n+1), strconv.Itoa(n), Quantize(stored))
			vectors[n] = v
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	unit := func(v []float64) []float64 {
		var sum float64
		for _, n := range v {
			sum += n * n
		}
		out := make([]float64, len(v))
		for i := range v {
			out[i] = v[i] / math.Sqrt(sum)
		}
		return out
	}
	mean := make([]float64, VectorLen)
	for _, v := range vectors {
		for i, n := range unit(v) {
			mean[i] += n / float64(len(vectors))
		}
	}
	centered := func(n int) []float64 {
		v := unit(vectors[n])
		for i := range v {
			v[i] -= mean[i]
		}
		return unit(v)
	}
	both := make([]float64, VectorLen)
	for i := range both {
		both[i] = centered(3)[i] + centered(7)[i]
	}
	both = unit(both)
	score, ok := x.SimilarTo([]string{"3", "unknown", "7"})
	if !ok {
		t.Fatal("no scores")
	}
	for n := range vectors {
		var want float64
		for i, v := range centered(n) {
			want += v * both[i]
		}
		if got, _ := score(strconv.Itoa(n)); math.Abs(float64(got)-want) > 0.02 {
			t.Errorf("%d: %v instead of %v", n, got, want)
		}
	}
	if _, ok := x.SimilarTo([]string{"unknown"}); ok {
		t.Error("scores without anything to compare with")
	}
}

func BenchmarkSimilarTo(b *testing.B) {
	random := rand.New(rand.NewPCG(1, 2))
	var x Index
	hashes := make([]string, 100_000)
	_ = x.Refresh(func(_ int64, add func(int64, string, []byte)) error {
		v := make([]byte, VectorLen)
		for n := range hashes {
			for i := range v {
				v[i] = byte(random.Uint32())
			}
			hashes[n] = strconv.Itoa(n)
			add(int64(n+1), hashes[n], v)
		}
		return nil
	})
	for _, n := range []int{5, 10_000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			for b.Loop() {
				x.SimilarTo(hashes[:n])
			}
		})
	}
}
