//go:build !govips

package serve

import "io"

// Without libvips, thumbnails of turned photos used to lie on their side. Only
// JPEGs have to be made again.
const jpegDerivativeVersion = "|upright-v1"

type govipsDisabledThumbnailer struct{}

func keepDecodedImagesInMemory() {}

func newPrimaryImageThumbnailer() Thumbnailer {
	return govipsDisabledThumbnailer{}
}

func (govipsDisabledThumbnailer) BackendVersion() string {
	return "govips:disabled"
}

func (govipsDisabledThumbnailer) Thumbnail(string, io.Writer, int, string) error {
	return &UnsupportedMediaError{
		Backend: "govips",
		Reason:  "govips support is not compiled in; rebuild with -tags govips to enable libvips thumbnails",
		Err:     ErrUnsupportedMedia,
	}
}

func thumbnailImageSourcePrimary(string, io.ReadSeeker, io.Writer, int, string, int) error {
	return &UnsupportedMediaError{
		Backend: "govips",
		Reason:  "govips support is not compiled in; rebuild with -tags govips to enable libvips thumbnails",
		Err:     ErrUnsupportedMedia,
	}
}
