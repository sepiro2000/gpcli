package cli

import (
	"bytes"
	"encoding/binary"
	"image"
)

// Read only the TIFF orientation tag in the first IFD. Never follow arbitrary
// EXIF pointers or allocate buffers based on metadata counts.
func exifOrientation(data []byte) int {
	data = bytes.TrimPrefix(data, []byte("Exif\x00\x00"))
	if len(data) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(data[:4]) {
	case "MM\x00*":
		order = binary.BigEndian
	case "II*\x00":
		order = binary.LittleEndian
	default:
		return 1
	}
	offset := int64(order.Uint32(data[4:]))
	if offset < 8 || offset > int64(len(data))-2 {
		return 1
	}
	count := order.Uint16(data[offset:])
	data = data[offset+2:]
	for ; count > 0 && len(data) >= 12; count-- {
		if order.Uint16(data) == 0x0112 && order.Uint16(data[2:]) == 3 && order.Uint32(data[4:]) == 1 {
			if n := order.Uint16(data[8:]); n > 0 && n <= 8 {
				return int(n)
			}
		}
		data = data[12:]
	}
	return 1
}

func imageMetadata(b []byte, format string) (orientation int, transparency, still bool) {
	orientation, still = 1, true
	switch format {
	case "png":
		if len(b) < 33 {
			return 1, false, false
		}
		for b = b[8:]; len(b) >= 12; {
			n := int64(binary.BigEndian.Uint32(b))
			if n+12 > int64(len(b)) {
				return 1, false, false
			}
			switch string(b[4:8]) {
			case "acTL":
				return 1, false, false
			case "tRNS":
				transparency = true
			case "eXIf":
				orientation = exifOrientation(b[8 : 8+n])
			case "IEND":
				return
			}
			b = b[n+12:]
		}
	case "jpeg":
		if len(b) < 2 {
			return 1, false, false
		}
		for b = b[2:]; len(b) >= 4 && b[0] == 0xff; {
			if b[1] == 0xff {
				b = b[1:]
				continue
			}
			if b[1] == 0xda || b[1] == 0xd9 {
				break
			}
			n := int(binary.BigEndian.Uint16(b[2:]))
			if n < 2 || n+2 > len(b) {
				break
			}
			if b[1] == 0xe1 && bytes.HasPrefix(b[4:n+2], []byte("Exif\x00\x00")) {
				orientation = exifOrientation(b[4 : n+2])
			}
			b = b[n+2:]
		}
	case "webp":
		if len(b) < 12 {
			return 1, false, false
		}
		for b = b[12:]; len(b) >= 8; {
			n := int64(binary.LittleEndian.Uint32(b[4:]))
			if n+8+(n&1) > int64(len(b)) {
				return 1, false, false
			}
			switch string(b[:4]) {
			case "ANIM", "ANMF":
				return 1, false, false
			case "EXIF":
				orientation = exifOrientation(b[8 : 8+n])
			}
			b = b[n+8+(n&1):]
		}
	}
	return
}

func orient(src image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	size := src.Bounds().Size()
	w, h := size.X, size.Y
	if orientation >= 5 {
		size.X, size.Y = h, w
	}
	dst := image.NewNRGBA(image.Rectangle{Max: size})
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, src.At(x+src.Bounds().Min.X, y+src.Bounds().Min.Y))
		}
	}
	return dst
}
