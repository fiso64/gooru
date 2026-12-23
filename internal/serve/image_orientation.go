package serve

import (
	"bufio"
	"encoding/binary"
	"image"
	"io"
)

// jpegOrientation reads how a camera was held from the EXIF data of a JPEG:
// 1 is upright, and 2 to 8 are the turned and mirrored variants. Everything that
// is not a JPEG with such a note is upright.
func jpegOrientation(src io.Reader) int {
	reader := bufio.NewReader(src)
	var start [2]byte
	if _, err := io.ReadFull(reader, start[:]); err != nil || start != [2]byte{0xff, 0xd8} {
		return 1
	}
	for {
		var head [4]byte
		if _, err := io.ReadFull(reader, head[:]); err != nil || head[0] != 0xff || head[1] == 0xda {
			return 1
		}
		size := int(binary.BigEndian.Uint16(head[2:])) - 2
		if size < 0 {
			return 1
		}
		if head[1] != 0xe1 {
			if _, err := reader.Discard(size); err != nil {
				return 1
			}
			continue
		}
		body := make([]byte, size)
		if _, err := io.ReadFull(reader, body); err != nil {
			return 1
		}
		if orientation := exifOrientation(body); orientation != 0 {
			return orientation
		}
	}
}

func exifOrientation(body []byte) int {
	const prefix = "Exif\x00\x00"
	if len(body) < len(prefix)+8 || string(body[:len(prefix)]) != prefix {
		return 0
	}
	tiff := body[len(prefix):]
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	at := uint64(order.Uint32(tiff[4:]))
	if at+2 > uint64(len(tiff)) {
		return 0
	}
	count := uint64(order.Uint16(tiff[at:]))
	for i := range count {
		entry := at + 2 + i*12
		if entry+12 > uint64(len(tiff)) {
			return 0
		}
		if order.Uint16(tiff[entry:]) != 0x0112 {
			continue
		}
		if value := int(order.Uint16(tiff[entry+8:])); value >= 1 && value <= 8 {
			return value
		}
		return 0
	}
	return 0
}

// uprightImage turns a decoded picture the way its orientation says.
func uprightImage(src image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	outWidth, outHeight := width, height
	if orientation >= 5 {
		outWidth, outHeight = height, width
	}
	dst := image.NewRGBA(image.Rect(0, 0, outWidth, outHeight))
	for y := range outHeight {
		for x := range outWidth {
			var fromX, fromY int
			switch orientation {
			case 2:
				fromX, fromY = width-1-x, y
			case 3:
				fromX, fromY = width-1-x, height-1-y
			case 4:
				fromX, fromY = x, height-1-y
			case 5:
				fromX, fromY = y, x
			case 6:
				fromX, fromY = y, height-1-x
			case 7:
				fromX, fromY = width-1-y, height-1-x
			case 8:
				fromX, fromY = width-1-y, x
			}
			dst.Set(x, y, src.At(bounds.Min.X+fromX, bounds.Min.Y+fromY))
		}
	}
	return dst
}
