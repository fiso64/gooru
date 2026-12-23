package smartsearch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

const (
	// ModelName is stored with each vector. Vectors of different models cannot
	// be compared.
	ModelName = "ViT-B-16-SigLIP2__webli"
	VectorLen = 768
	TextLen   = 64
	ImageSize = 224

	modelURL  = "https://huggingface.co/immich-app/ViT-B-16-SigLIP2__webli/resolve/5f3fc29104ebcf51e9d893af57604badd51a3ea6/"
	readyFile = "ready"
)

type modelFile struct {
	remote, sha256 string
	size           int64
	split          func(from, dir string) error
}

var modelFiles = []modelFile{
	{"visual/model.onnx", "fee10c729875dd203d94f396ac3d664e301d39c977ef6d92e7f467a2a716f0b0", 371674292, func(from, dir string) error {
		return splitModel(from, filepath.Join(dir, "visual.onnx"), "")
	}},
	{"textual/model.onnx", "fc9991b415d7d0fac7ed540e875fd08a647c8a1abba99f12542531b004c4b68f", 1129435819, func(from, dir string) error {
		return splitModel(from, filepath.Join(dir, "textual.onnx"), filepath.Join(dir, "tokens.f32"))
	}},
	{"textual/tokenizer.json", "220c63d496e0c14e63eb656c91e0215e926202e4c74b1f089e09f1920d779b04", 34362885, func(from, dir string) error {
		return os.Rename(from, filepath.Join(dir, "tokenizer.json"))
	}},
}

// ModelReady reports whether the model is in dir.
func ModelReady(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, readyFile))
	return err == nil
}

// PrepareModel downloads the model into dir, unless it is there. A download
// that was interrupted continues where it stopped.
func PrepareModel(ctx context.Context, dir string, progress func(done, total int64)) error {
	return prepareModel(ctx, dir, modelURL, modelFiles, progress)
}

func prepareModel(ctx context.Context, dir, base string, files []modelFile, progress func(done, total int64)) error {
	if ModelReady(dir) {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var total, before int64
	for _, f := range files {
		total += f.size
	}
	for _, f := range files {
		part := filepath.Join(dir, f.sha256[:16]+".part")
		split := filepath.Join(dir, f.sha256[:16]+".done")
		if _, err := os.Stat(split); err != nil {
			if err := download(ctx, base+f.remote, part, f, func(done int64) { progress(before+done, total) }); err != nil {
				return fmt.Errorf("download the smart search model: %w", err)
			}
			if err := f.split(part, dir); err != nil {
				return fmt.Errorf("prepare the smart search model: %w", err)
			}
			if err := os.WriteFile(split, nil, 0o644); err != nil {
				return err
			}
			if err := os.Remove(part); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		before += f.size
		progress(before, total)
	}
	return os.WriteFile(filepath.Join(dir, readyFile), nil, 0o644)
}

// How long the server may stay silent. Hugging Face's file servers sometimes
// accept a request and never answer it, while the next one works at once.
var downloadStall = 10 * time.Second

const downloadAttempts = 8 // in a row without receiving anything

var errStalled = errors.New("the server stopped answering")

var errDamaged = errors.New("the downloaded file is damaged")

// Requests over HTTP/2 are the ones that often stay unanswered, and one
// connection would carry them all. This is no clone of the default transport,
// whose TLS settings offer HTTP/2 whatever Protocols says.
var downloadClient = func() *http.Client {
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	return &http.Client{Transport: &http.Transport{
		Proxy:             http.ProxyFromEnvironment,
		Protocols:         protocols,
		DisableKeepAlives: true,
	}}
}()

// download completes the file at path, with as many requests as it takes.
func download(ctx context.Context, address, path string, want modelFile, progress func(int64)) error {
	for failed := 0; ; {
		received := false
		err := request(ctx, address, path, want, func(done int64) {
			received = true
			progress(done)
		})
		if err == nil || errors.Is(err, errDamaged) || ctx.Err() != nil {
			return err
		}
		if received {
			failed = 0
		}
		if failed++; failed == downloadAttempts {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(downloadStall / 10):
		}
	}
}

// withoutAddress leaves out the long signed address the request was sent on to.
func withoutAddress(err error) error {
	var wrapped *url.Error
	if errors.As(err, &wrapped) {
		return wrapped.Err
	}
	return err
}

func request(ctx context.Context, address, path string, want modelFile, progress func(int64)) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return err
	}
	defer file.Close()
	hash := sha256.New()
	have, err := io.Copy(hash, file)
	if err != nil {
		return err
	}
	if have < want.size {
		ctx, cancel := context.WithCancelCause(ctx)
		defer cancel(nil)
		stalled := time.AfterFunc(downloadStall, func() { cancel(errStalled) })
		defer stalled.Stop()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
		if err != nil {
			return err
		}
		if have > 0 {
			request.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
		}
		response, err := downloadClient.Do(request)
		if err != nil {
			if context.Cause(ctx) == errStalled {
				return errStalled
			}
			return withoutAddress(err)
		}
		defer response.Body.Close()
		switch {
		case response.StatusCode == http.StatusPartialContent && have > 0:
		case response.StatusCode == http.StatusOK:
			if err := file.Truncate(0); err != nil {
				return err
			}
			if _, err := file.Seek(0, io.SeekStart); err != nil {
				return err
			}
			hash.Reset()
			have = 0
		default:
			return fmt.Errorf("the server answered %s", response.Status)
		}
		buffer := make([]byte, 1<<20)
		for have <= want.size {
			n, err := response.Body.Read(buffer)
			if n > 0 {
				stalled.Reset(downloadStall)
				if _, err := file.Write(buffer[:n]); err != nil {
					return err
				}
				hash.Write(buffer[:n])
				have += int64(n)
				progress(have)
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				if context.Cause(ctx) == errStalled {
					return errStalled
				}
				return err
			}
		}
		if have < want.size {
			return io.ErrUnexpectedEOF
		}
	}
	if have != want.size || hex.EncodeToString(hash.Sum(nil)) != want.sha256 {
		// Start over next time.
		return errors.Join(errDamaged, file.Truncate(0))
	}
	return nil
}
