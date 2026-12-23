package serve

import "io"

type videoThumbnailer interface {
	ThumbnailVideo(in videoInput, dst io.Writer, size int, format string) error
}

// ThumbnailVideo runs the video backend on a video that need not be a file.
func (t *MediaThumbnailer) ThumbnailVideo(in videoInput, dst io.Writer, size int, format string) error {
	if video, ok := t.video.(videoThumbnailer); ok {
		return video.ThumbnailVideo(in, dst, size, format)
	}
	return &UnsupportedMediaError{Backend: "ffmpeg", Reason: "video thumbnail backend is not configured", Err: ErrUnsupportedMedia}
}
