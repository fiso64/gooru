package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gooru.local/internal/childproc"
)

type UnsupportedMediaError struct {
	Backend string
	Reason  string
	Err     error
}

func (e *UnsupportedMediaError) Error() string {
	if e.Err != nil {
		return e.Backend + ": " + e.Reason + ": " + e.Err.Error()
	}
	return e.Backend + ": " + e.Reason
}

func (e *UnsupportedMediaError) Unwrap() error {
	return e.Err
}

func (e *UnsupportedMediaError) Is(target error) bool {
	return target == ErrUnsupportedMedia
}

func (e *UnsupportedMediaError) Details() map[string]string {
	details := map[string]string{
		"backend": e.Backend,
		"reason":  e.Reason,
	}
	if e.Err != nil {
		details["error"] = e.Err.Error()
	}
	return details
}

type MediaThumbnailer struct {
	imagePrimary  Thumbnailer
	imageFallback Thumbnailer
	video         Thumbnailer
	version       string
}

func NewMediaThumbnailer(cfg Config) Thumbnailer {
	imagePrimary := newPrimaryImageThumbnailer()
	imageFallback := GoImageThumbnailer{}
	video := NewFFmpegVideoThumbnailer(cfg.Tools.FFmpegPath, cfg.Tools.FFprobePath)
	return &MediaThumbnailer{
		imagePrimary:  imagePrimary,
		imageFallback: imageFallback,
		video:         video,
		version: strings.Join([]string{
			"media-chain-v1",
			imagePrimary.BackendVersion(),
			imageFallback.BackendVersion(),
			video.BackendVersion(),
		}, "|"),
	}
}

func (t *MediaThumbnailer) BackendVersion() string {
	return t.version
}

func (t *MediaThumbnailer) ThumbnailQuality(src string, dst io.Writer, size int, format string, quality int) error {
	kind := mediaKindForType(mediaTypeForPath(src))
	if kind != "photo" && kind != "gif" {
		return t.Thumbnail(src, dst, size, format)
	}
	if qualityThumbnailer, ok := t.imagePrimary.(QualityThumbnailer); ok {
		if err := qualityThumbnailer.ThumbnailQuality(src, dst, size, format, quality); err == nil {
			return nil
		}
	}
	if qualityThumbnailer, ok := t.imageFallback.(QualityThumbnailer); ok {
		return qualityThumbnailer.ThumbnailQuality(src, dst, size, format, quality)
	}
	return &UnsupportedMediaError{Backend: "image", Reason: "no image thumbnail backend supports configured quality", Err: ErrUnsupportedMedia}
}

func (t *MediaThumbnailer) Thumbnail(src string, dst io.Writer, size int, format string) error {
	kind := mediaKindForType(mediaTypeForPath(src))
	switch kind {
	case "photo", "gif":
		if t.imagePrimary != nil {
			if err := t.imagePrimary.Thumbnail(src, dst, size, format); err == nil {
				return nil
			}
		}
		if t.imageFallback != nil {
			return t.imageFallback.Thumbnail(src, dst, size, format)
		}
		return &UnsupportedMediaError{Backend: "image", Reason: "no image thumbnail backend is configured", Err: ErrUnsupportedMedia}
	case "video":
		if t.video == nil {
			return &UnsupportedMediaError{Backend: "ffmpeg", Reason: "video thumbnail backend is not configured", Err: ErrUnsupportedMedia}
		}
		return t.video.Thumbnail(src, dst, size, format)
	default:
		return &UnsupportedMediaError{Backend: "media", Reason: "media kind " + kind + " is not thumbnailable", Err: ErrUnsupportedMedia}
	}
}

func (t *MediaThumbnailer) ThumbnailSourceQuality(name string, src io.ReadSeeker, dst io.Writer, size int, format string, quality int) error {
	kind := mediaKindForType(mediaTypeForPath(name))
	if kind != "photo" && kind != "gif" {
		return t.ThumbnailSource(name, src, dst, size, format)
	}
	if qualityThumbnailer, ok := t.imageFallback.(SourceQualityThumbnailer); ok {
		return qualityThumbnailer.ThumbnailSourceQuality(name, src, dst, size, format, quality)
	}
	return &UnsupportedMediaError{Backend: "image", Reason: "image backend cannot apply configured quality to logical media sources", Err: ErrUnsupportedMedia}
}

func (t *MediaThumbnailer) ThumbnailSource(name string, src io.ReadSeeker, dst io.Writer, size int, format string) error {
	kind := mediaKindForType(mediaTypeForPath(name))
	switch kind {
	case "photo", "gif":
		if sourceThumbnailer, ok := t.imageFallback.(SourceThumbnailer); ok {
			return sourceThumbnailer.ThumbnailSource(name, src, dst, size, format)
		}
		return &UnsupportedMediaError{Backend: "image", Reason: "image backend cannot read protected media sources", Err: ErrUnsupportedMedia}
	case "video":
		if sourceThumbnailer, ok := t.video.(SourceThumbnailer); ok {
			return sourceThumbnailer.ThumbnailSource(name, src, dst, size, format)
		}
		return &UnsupportedMediaError{Backend: "ffmpeg", Reason: "video backend cannot read protected media sources", Err: ErrUnsupportedMedia}
	default:
		return &UnsupportedMediaError{Backend: "media", Reason: "media kind " + kind + " is not thumbnailable", Err: ErrUnsupportedMedia}
	}
}

// ffmpegThumbnailer makes pictures of videos. It has no way to write a file:
// ffmpeg reads a videoInput and answers with the picture on its output, in
// ordinary and in protected mode alike.
type ffmpegThumbnailer struct {
	ffmpeg  string // empty if it is not there
	ffprobe string
	version string
}

func NewFFmpegVideoThumbnailer(ffmpegPath string, ffprobePath string) Thumbnailer {
	ffmpeg, ffmpegVersion := findCommand("ffmpeg", ffmpegPath)
	_, ffprobeVersion := findCommand("ffprobe", ffprobePath)
	return ffmpegThumbnailer{
		ffmpeg:  ffmpeg,
		ffprobe: resolveCommandPath(ffprobePath),
		version: ffmpegVersion + "|" + ffprobeVersion,
	}
}

// findCommand returns where a program is, if anywhere, and what it is.
func findCommand(name, path string) (resolved, version string) {
	path = strings.TrimSpace(path)
	if path == "" {
		return "", name + ":missing"
	}
	resolved, err := childproc.LookPath(path)
	if err != nil {
		return "", name + ":missing"
	}
	return resolved, name + ":" + commandVersion(resolved, []string{"-version"})
}

func (t ffmpegThumbnailer) BackendVersion() string {
	return t.version
}

func (t ffmpegThumbnailer) Thumbnail(src string, dst io.Writer, size int, format string) error {
	return t.ThumbnailVideo(videoFile(src), dst, size, format)
}

func (t ffmpegThumbnailer) ThumbnailSource(_ string, src io.ReadSeeker, dst io.Writer, size int, format string) error {
	return t.ThumbnailVideo(videoStream(src), dst, size, format)
}

func (t ffmpegThumbnailer) ThumbnailVideo(in videoInput, dst io.Writer, size int, format string) error {
	if t.ffmpeg == "" {
		return &UnsupportedMediaError{Backend: "ffmpeg", Reason: "backend executable is not available", Err: ErrUnsupportedMedia}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	picture, err := t.frame(ctx, in, size, format, videoThumbnailOffset(ctx, t.ffprobe, in))
	if err != nil {
		picture, err = t.frame(ctx, in, size, format, 0)
	}
	if err != nil {
		if errors.Is(err, ErrUnsupportedMedia) {
			return err
		}
		return &UnsupportedMediaError{Backend: "ffmpeg", Reason: "backend failed to generate derivative", Err: err}
	}
	_, err = dst.Write(picture)
	return err
}

func (t ffmpegThumbnailer) frame(ctx context.Context, in videoInput, size int, format string, offset time.Duration) ([]byte, error) {
	picture, err := in.run(ctx, t.ffmpeg, ffmpegThumbnailArgs(in, size, format, offset)...)
	if err != nil {
		return nil, commandError(err)
	}
	if len(picture) == 0 {
		return nil, errors.New("ffmpeg produced an empty thumbnail")
	}
	return picture, nil
}

func ffmpegThumbnailArgs(in videoInput, size int, format string, offset time.Duration) []string {
	vcodec := "mjpeg"
	if format == "png" {
		vcodec = "png"
	}
	scale := fmt.Sprintf("scale=if(gte(iw\\,ih)\\,min(%d\\,iw)\\,-2):if(gte(ih\\,iw)\\,min(%d\\,ih)\\,-2)", size, size)
	var seek []string
	if offset > 0 {
		seek = []string{"-ss", formatSeconds(offset)}
	}
	args := []string{"-v", "error"}
	if in.stream == nil {
		args = append(args, seek...)
		args = append(args, "-i", in.location)
	} else {
		// A stream cannot be sought in: ffmpeg reads up to the frame.
		args = append(args, "-i", in.location)
		args = append(args, seek...)
	}
	return append(args,
		"-frames:v", "1",
		"-vf", scale,
		"-f", "image2pipe",
		"-vcodec", vcodec,
		"pipe:1",
	)
}

func resolveCommandPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	resolved, err := childproc.LookPath(path)
	if err != nil {
		return path
	}
	return resolved
}

// videoThumbnailOffset picks a frame that is likely past a black start.
func videoThumbnailOffset(ctx context.Context, ffprobePath string, in videoInput) time.Duration {
	if strings.TrimSpace(ffprobePath) == "" {
		return 3 * time.Second
	}
	out, err := in.run(ctx, ffprobePath,
		"-v", "error",
		"-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1",
		in.location,
	)
	if err != nil {
		return 3 * time.Second
	}
	return videoOffsetFromDurationOutput(out)
}

func videoOffsetFromDurationOutput(out []byte) time.Duration {
	seconds, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil || seconds <= 0 {
		return 3 * time.Second
	}
	offset := time.Duration(seconds * 0.10 * float64(time.Second))
	if offset < 500*time.Millisecond {
		offset = 500 * time.Millisecond
	}
	if offset > 3*time.Second {
		offset = 3 * time.Second
	}
	if max := time.Duration(seconds*float64(time.Second)) - 250*time.Millisecond; max > 0 && offset > max {
		offset = max
	}
	return offset
}

func formatSeconds(d time.Duration) string {
	return strconv.FormatFloat(d.Seconds(), 'f', 3, 64)
}

func commandError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &UnsupportedMediaError{Backend: "command", Reason: "backend timed out", Err: err}
	}
	return err
}

var commandVersionCache = struct {
	sync.Mutex
	values map[string]string
}{values: make(map[string]string)}

func commandVersion(path string, args []string) string {
	key := path + "\x00" + strings.Join(args, "\x00")
	commandVersionCache.Lock()
	defer commandVersionCache.Unlock()
	if version, ok := commandVersionCache.values[key]; ok {
		return version
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := childproc.CommandContext(ctx, path, args...).CombinedOutput()
	version := "unknown"
	if err == nil {
		line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
		if line != "" {
			version = sanitizeVersion(line)
		}
	}
	commandVersionCache.values[key] = version
	return version
}

func sanitizeVersion(version string) string {
	version = strings.TrimSpace(version)
	version = strings.ReplaceAll(version, string(filepath.Separator), "_")
	if len(version) > 120 {
		return version[:120]
	}
	return version
}
