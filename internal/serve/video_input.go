package serve

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"io"
	"net"
	"net/http"
	"time"

	"gooru.local/internal/childproc"
)

// videoInput is a video as ffmpeg and ffprobe get it: a file, a stream, or a
// decrypted video that Gooru serves to them.
type videoInput struct {
	// location is an argument, which every user of the computer can read. It
	// must not be enough to get at the video.
	location string
	// env is only visible to the account Gooru runs as.
	env    []string
	stream io.ReadSeeker
}

func videoFile(path string) videoInput { return videoInput{location: path} }

func videoStream(src io.ReadSeeker) videoInput {
	return videoInput{location: "pipe:0", stream: src}
}

// run starts a program that reads the video and returns what it prints.
func (in videoInput) run(ctx context.Context, program string, args ...string) ([]byte, error) {
	cmd := childproc.CommandContext(ctx, program, args...)
	cmd.Env = append(cmd.Env, in.env...)
	if in.stream != nil {
		if _, err := in.stream.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		cmd.Stdin = in.stream
	}
	return cmd.Output()
}

const servedVideoUser = "gooru"

// serveVideo offers a decrypted video to a program on this computer until close
// is called. The program can seek in it as in a file, while nothing is written
// to disk and only the parts it reads are decrypted.
//
// Any local user can reach the address, so it takes a password. The program gets
// that as the credentials of an HTTP proxy: ffmpeg and ffprobe read those from
// the environment, whereas everything else they accept is an argument.
//
// ok is false if this computer does not let Gooru listen.
func serveVideo(src io.ReaderAt, size int64) (in videoInput, close func(), ok bool) {
	if src == nil || size < 0 {
		return videoInput{}, nil, false
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return videoInput{}, nil, false
	}
	password := rand.Text()
	want := []byte("Basic " + base64.StdEncoding.EncodeToString([]byte(servedVideoUser+":"+password)))
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Proxy-Authorization")), want) != 1 {
			// ffmpeg only sends the password once it is asked to.
			w.Header().Set("Proxy-Authenticate", `Basic realm="gooru"`)
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		// Otherwise every request would read the start to guess the type.
		w.Header().Set("Content-Type", "application/octet-stream")
		// Every request gets a reader of its own: ffmpeg leaves a response
		// unread and opens the next one when it seeks.
		http.ServeContent(w, r, "", time.Time{}, io.NewSectionReader(src, 0, size))
	})}
	go func() { _ = server.Serve(listener) }()
	return videoInput{
		location: "http://video.invalid/",
		env: []string{
			"http_proxy=http://" + servedVideoUser + ":" + password + "@" + listener.Addr().String(),
			"no_proxy=",
		},
	}, func() { _ = server.Close() }, true
}
