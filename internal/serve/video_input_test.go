package serve

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// throughProxy asks for the video the way ffmpeg does, with the settings from
// the environment it is given.
func throughProxy(t *testing.T, in videoInput, password bool) *http.Client {
	t.Helper()
	setting, ok := strings.CutPrefix(in.env[0], "http_proxy=")
	if !ok {
		t.Fatalf("environment starts with %q", in.env[0])
	}
	proxy, err := url.Parse(setting)
	if err != nil {
		t.Fatal(err)
	}
	if !password {
		proxy.User = nil
	}
	return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}}
}

func TestServedVideoTakesPasswordThatIsNotInArguments(t *testing.T) {
	plaintext := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	in, closeVideo, ok := serveVideo(bytes.NewReader(plaintext), int64(len(plaintext)))
	if !ok {
		t.Skip("loopback listener unavailable")
	}
	defer closeVideo()

	args := strings.Join(ffmpegThumbnailArgs(in, 64, "jpeg", time.Second), " ")
	proxy, _ := url.Parse(strings.TrimPrefix(in.env[0], "http_proxy="))
	password, _ := proxy.User.Password()
	if password == "" || strings.Contains(args, password) || strings.Contains(args, proxy.Port()) {
		t.Fatalf("arguments give away how to get the video: %q", args)
	}

	resp, err := throughProxy(t, in, false).Get(in.location)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusProxyAuthRequired || len(body) != 0 {
		t.Fatalf("without the password: status %d, body %q", resp.StatusCode, body)
	}

	req, err := http.NewRequest(http.MethodGet, in.location, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=10-14")
	resp, err = throughProxy(t, in, true).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusPartialContent || string(body) != string(plaintext[10:15]) {
		t.Fatalf("range: status %d, body %q", resp.StatusCode, body)
	}
}

func TestServedVideoServesRangeWhileInitialReadIsBlocked(t *testing.T) {
	plaintext := []byte("0123456789abcdefghijklmnopqrstuvwxyz")
	source := &blockedInitialVideoReaderAt{
		data:         plaintext,
		firstStarted: make(chan struct{}),
		release:      make(chan struct{}),
	}
	defer source.unblock()

	in, closeVideo, ok := serveVideo(source, int64(len(plaintext)))
	if !ok {
		t.Skip("loopback listener unavailable")
	}
	defer closeVideo()
	client := throughProxy(t, in, true)

	initialDone := make(chan error, 1)
	go func() {
		resp, err := client.Get(in.location)
		if err != nil {
			initialDone <- err
			return
		}
		defer resp.Body.Close()
		_, err = io.Copy(io.Discard, resp.Body)
		initialDone <- err
	}()

	select {
	case <-source.firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("initial video response did not start reading")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, in.location, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=10-14")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("range request blocked behind initial response: %v", err)
	}
	body, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	if resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusPartialContent)
	}
	if got, want := string(body), string(plaintext[10:15]); got != want {
		t.Fatalf("range body = %q, want %q", got, want)
	}

	source.unblock()
	select {
	case err := <-initialDone:
		if err != nil {
			t.Fatalf("initial response failed after unblock: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("initial response did not finish after unblock")
	}
}

type blockedInitialVideoReaderAt struct {
	data         []byte
	firstStarted chan struct{}
	release      chan struct{}
	startOnce    sync.Once
	releaseOnce  sync.Once
}

func (r *blockedInitialVideoReaderAt) ReadAt(p []byte, off int64) (int, error) {
	if off == 0 {
		r.startOnce.Do(func() { close(r.firstStarted) })
		<-r.release
	}
	if off >= int64(len(r.data)) {
		return 0, io.EOF
	}
	n := copy(p, r.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

func (r *blockedInitialVideoReaderAt) unblock() {
	r.releaseOnce.Do(func() { close(r.release) })
}
