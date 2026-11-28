package imageprocessor

import (
	"bytes"
	"encoding/binary"
	"image"

	"github.com/billykore/project-one/internal/publishing/domain"
)

const orientationTag = 0x0112

// readOrientation returns the EXIF Orientation (1–8) embedded in a JPEG APP1
// segment, a PNG eXIf chunk, or a WebP EXIF chunk, or 1 when absent or invalid.
func readOrientation(format string, data []byte) int {
	var tiff []byte
	switch format {
	case domain.ContentTypeJPEG:
		tiff = jpegExif(data)
	case domain.ContentTypePNG:
		walkPNGChunks(data, func(typ string, chunk []byte) bool {
			if typ == "eXIf" {
				tiff = chunk
				return false
			}
			return typ != "IDAT"
		})
	case domain.ContentTypeWebP:
		walkWebPChunks(data, func(fourcc string, chunk []byte) bool {
			if fourcc == "EXIF" {
				tiff = chunk
				return false
			}
			return true
		})
	}
	tiff = bytes.TrimPrefix(tiff, []byte("Exif\x00\x00"))
	if o := tiffOrientation(tiff); o >= 1 && o <= 8 {
		return o
	}
	return 1
}

// jpegExif returns the TIFF block of the first APP1 Exif segment before the
// image data starts.
func jpegExif(data []byte) []byte {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil
	}
	for p := 2; p+4 <= len(data); {
		if data[p] != 0xFF {
			return nil
		}
		marker := data[p+1]
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			p += 2
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // start of scan / end of image
			return nil
		}
		length := int(binary.BigEndian.Uint16(data[p+2:]))
		end := p + 2 + length
		if length < 2 || end > len(data) {
			return nil
		}
		segment := data[p+4 : end]
		if marker == 0xE1 && bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			return segment[6:]
		}
		p = end
	}
	return nil
}

// tiffOrientation reads the Orientation entry of IFD0, or 0 when absent.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 0
	}
	var order binary.ByteOrder
	switch string(tiff[0:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 0
	}
	if order.Uint16(tiff[2:]) != 42 {
		return 0
	}
	ifd := int(order.Uint32(tiff[4:]))
	if ifd < 8 || ifd+2 > len(tiff) {
		return 0
	}
	count := int(order.Uint16(tiff[ifd:]))
	for i := range count {
		entry := ifd + 2 + i*12
		if entry+12 > len(tiff) {
			return 0
		}
		if order.Uint16(tiff[entry:]) != orientationTag {
			continue
		}
		if order.Uint16(tiff[entry+2:]) != 3 { // SHORT
			return 0
		}
		return int(order.Uint16(tiff[entry+8:]))
	}
	return 0
}

// applyOrientation returns img transformed so it displays upright for the
// given EXIF orientation. Orientations 5–8 swap width and height.
func applyOrientation(img image.Image, orientation int) image.Image {
	if orientation <= 1 || orientation > 8 {
		return img
	}
	src := toRGBA(img)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var sx, sy int
			switch orientation {
			case 2: // mirror horizontally
				sx, sy = w-1-x, y
			case 3: // rotate 180
				sx, sy = w-1-x, h-1-y
			case 4: // mirror vertically
				sx, sy = x, h-1-y
			case 5: // transpose
				sx, sy = y, x
			case 6: // rotate 90 clockwise
				sx, sy = y, h-1-x
			case 7: // transverse
				sx, sy = w-1-y, h-1-x
			case 8: // rotate 90 counter-clockwise
				sx, sy = w-1-y, x
			}
			si := src.PixOffset(sx, sy)
			di := dst.PixOffset(x, y)
			copy(dst.Pix[di:di+4], src.Pix[si:si+4])
		}
	}
	return dst
}
