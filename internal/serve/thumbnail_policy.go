package serve

import (
	"io"

	"gooru.local/types"
)

// thumbnailGenerationPolicy is the media composition boundary between feature
// code and storage/backend details. MediaService asks for a derivative of a
// logical tracked file; the selected policy decides whether an optimized
// pathname backend is safe or whether bytes must come from the logical source
// resolver.
type thumbnailGenerationPolicy func(*MediaService, types.FileInfo, io.Writer, int, string) error

// thumbnailQualityGenerationPolicy applies an explicit encoder quality while
// keeping the same storage boundary as ordinary thumbnail generation. The bool
// reports whether the selected backend supports the quality override; callers
// can preserve the ordinary thumbnail fallback when it does not.
type thumbnailQualityGenerationPolicy func(*MediaService, types.FileInfo, io.Writer, int, string, int) (bool, error)

func newThumbnailGenerationPolicy(protected bool) thumbnailGenerationPolicy {
	if protected {
		return generateThumbnailFromLogicalSource
	}
	return generateThumbnailFromPath
}

func newThumbnailQualityGenerationPolicy(protected bool) thumbnailQualityGenerationPolicy {
	if protected {
		return generateThumbnailQualityFromLogicalSource
	}
	return generateThumbnailQualityFromPath
}

func generateThumbnailFromPath(m *MediaService, file types.FileInfo, dst io.Writer, size int, format string) error {
	if _, ok := thumbnailSupportForPath(file.Path); !ok {
		return unsupportedThumbnailCapability(file.Path)
	}
	return m.thumbnailer.Thumbnail(file.Path, dst, size, format)
}

func generateThumbnailQualityFromPath(m *MediaService, file types.FileInfo, dst io.Writer, size int, format string, quality int) (bool, error) {
	qualityThumbnailer, ok := m.thumbnailer.(QualityThumbnailer)
	if !ok {
		return false, nil
	}
	return true, qualityThumbnailer.ThumbnailQuality(file.Path, dst, size, format, quality)
}

func generateThumbnailFromLogicalSource(m *MediaService, file types.FileInfo, dst io.Writer, size int, format string) error {
	support, ok := thumbnailSupportForPath(file.Path)
	if !ok {
		return unsupportedThumbnailCapability(file.Path)
	}
	if support.protectedAccess == protectedThumbnailComicArchive {
		return m.thumbnailCBZFirstPageFile(file, dst, size, format)
	}

	source, err := m.openMediaSource(fileStoragePath(file))
	if err != nil {
		return err
	}
	defer source.Close()

	switch support.protectedAccess {
	case protectedThumbnailSeekableVideo:
		// ffmpeg seeks in the video as it would in a file. A stream is the
		// fallback, because some containers can only be read with seeking.
		if thumbnailer, ok := m.thumbnailer.(videoThumbnailer); ok {
			if in, closeVideo, ok := serveVideo(source, source.size); ok {
				err := thumbnailer.ThumbnailVideo(in, dst, size, format)
				closeVideo()
				if err == nil {
					return nil
				}
			}
		}
	case protectedThumbnailSource:
		// Images and GIFs are naturally source-driven and do not require a seekable
		// external location for their backend.
	default:
		return unsupportedThumbnailCapability(file.Path)
	}

	sourceThumbnailer, ok := m.thumbnailer.(SourceThumbnailer)
	if !ok {
		return &UnsupportedMediaError{
			Backend: "media",
			Reason:  "thumbnail backend cannot read logical media sources",
			Err:     ErrUnsupportedMedia,
		}
	}
	return sourceThumbnailer.ThumbnailSource(file.Path, source, dst, size, format)
}

func generateThumbnailQualityFromLogicalSource(m *MediaService, file types.FileInfo, dst io.Writer, size int, format string, quality int) (bool, error) {
	sourceThumbnailer, ok := m.thumbnailer.(SourceQualityThumbnailer)
	if !ok {
		return false, nil
	}
	source, err := m.openMediaSource(fileStoragePath(file))
	if err != nil {
		return true, err
	}
	defer source.Close()
	return true, sourceThumbnailer.ThumbnailSourceQuality(file.Path, source, dst, size, format, quality)
}

func unsupportedThumbnailCapability(path string) error {
	return &UnsupportedMediaError{
		Backend: "media",
		Reason:  "thumbnail support for " + mediaKindForType(mediaTypeForPath(path)) + " does not declare protected-mode access",
		Err:     ErrUnsupportedMedia,
	}
}
