package serve

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"gooru.local/types"
)

// turnedJPEG is 80x40 as stored, with its left half red and its right half blue.
func turnedJPEG(t *testing.T, orientation uint16) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 80, 40))
	for y := range 40 {
		for x := range 80 {
			c := color.RGBA{255, 0, 0, 255}
			if x >= 40 {
				c = color.RGBA{0, 0, 255, 255}
			}
			img.Set(x, y, c)
		}
	}
	var plain bytes.Buffer
	if err := jpeg.Encode(&plain, img, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01")
	exif = binary.BigEndian.AppendUint16(exif, orientation)
	exif = append(exif, 0, 0, 0, 0, 0, 0)
	out := append([]byte{0xff, 0xd8, 0xff, 0xe1}, binary.BigEndian.AppendUint16(nil, uint16(len(exif)+2))...)
	return append(append(out, exif...), plain.Bytes()[2:]...)
}

func TestTurnedPhotosHaveUprightThumbnailsAndSizes(t *testing.T) {
	for _, test := range []struct {
		orientation   uint16
		width, height int
		redX, redY    int
	}{
		{1, 80, 40, 5, 20}, {3, 80, 40, 75, 20}, {6, 40, 80, 20, 5}, {8, 40, 80, 20, 75}, {2, 80, 40, 75, 20}, {5, 40, 80, 20, 5}, {7, 40, 80, 20, 75}, {4, 80, 40, 5, 20},
	} {
		data := turnedJPEG(t, test.orientation)
		var out bytes.Buffer
		if err := (GoImageThumbnailer{}).ThumbnailSource("a.jpg", bytes.NewReader(data), &out, 256, "png"); err != nil {
			t.Fatal(err)
		}
		img, _, err := image.Decode(&out)
		if err != nil {
			t.Fatal(err)
		}
		if got := img.Bounds().Size(); got != image.Pt(test.width, test.height) {
			t.Errorf("orientation %d: thumbnail is %v", test.orientation, got)
			continue
		}
		if r, _, b, _ := img.At(test.redX, test.redY).RGBA(); r < b {
			t.Errorf("orientation %d: the picture is turned the wrong way", test.orientation)
		}
		meta, err := BasicMediaMetadataProvider{}.MetadataFromSource(context.Background(), types.FileInfo{Path: "a.jpg"}, bytes.NewReader(data), int64(len(data)), "image/jpeg", "photo")
		if err != nil {
			t.Fatal(err)
		}
		if *meta.ImageWidth != test.width || *meta.ImageHeight != test.height {
			t.Errorf("orientation %d: size is %dx%d", test.orientation, *meta.ImageWidth, *meta.ImageHeight)
		}
	}
}

func TestBrokenExifIsUpright(t *testing.T) {
	whole := turnedJPEG(t, 6)
	for length := range 60 {
		if got := jpegOrientation(bytes.NewReader(whole[:length])); got != 1 && got != 6 {
			t.Fatalf("%d bytes: orientation %d", length, got)
		}
	}
}
