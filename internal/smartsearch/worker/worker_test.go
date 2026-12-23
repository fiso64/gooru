package worker

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"gooru.local/internal/smartsearch"
)

func TestImageInputIsScaledAndPutOnWhite(t *testing.T) {
	picture := image.NewNRGBA(image.Rect(0, 0, 20, 10))
	for y := range 10 {
		for x := range 10 {
			picture.Set(x, y, color.NRGBA{R: 255, A: 255}) // the other half stays transparent
		}
	}
	var data bytes.Buffer
	if err := png.Encode(&data, picture); err != nil {
		t.Fatal(err)
	}
	input, err := imageInput(data.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	const size = smartsearch.ImageSize
	at := func(channel, x, y int) float32 { return input[channel*size*size+y*size+x] }
	if at(0, 5, 100) != 1 || at(1, 5, 100) != -1 || at(2, 5, 100) != -1 {
		t.Fatalf("red half = %v %v %v", at(0, 5, 100), at(1, 5, 100), at(2, 5, 100))
	}
	if at(0, 220, 100) != 1 || at(1, 220, 100) != 1 {
		t.Fatalf("transparent half = %v %v", at(0, 220, 100), at(1, 220, 100))
	}
	if _, err := imageInput([]byte("text")); err == nil {
		t.Fatal("text was read as an image")
	}
}
