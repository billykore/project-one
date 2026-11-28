// Package imagefixtures builds deterministic image files for post-image tests.
//
// Every fixture is synthetic: the EXIF blocks carry fake camera and GPS values
// that never describe a real place or device. The two WebP files under data/
// are copied unchanged from golang.org/x/image/testdata (BSD-3-Clause,
// Copyright 2009 The Go Authors), because Go has no pure-Go lossy WebP encoder.
package imagefixtures

import (
	"bytes"
	_ "embed"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
)

// Marker strings embedded in synthetic metadata. Tests assert they never
// appear in processed output.
const (
	CameraMake  = "PROJECTONE-TESTCAM"
	CameraModel = "PROJECTONE-MODEL-X"
	GPSMarker   = "PROJECTONE-GPS"
)

var (
	//go:embed data/opaque.webp
	opaqueWebP []byte
	//go:embed data/alpha.webp
	alphaWebP []byte
)

// OpaqueWebP returns a still, fully opaque lossy WebP image.
func OpaqueWebP() []byte { return bytes.Clone(opaqueWebP) }

// AlphaWebP returns a still lossy WebP image with transparency.
func AlphaWebP() []byte { return bytes.Clone(alphaWebP) }

// Marked draws a w×h image whose top-left quadrant is red and the rest blue,
// so tests can tell how it was rotated or flipped.
func Marked(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.RGBA{B: 255, A: 255}
			if x < w/2 && y < h/2 {
				c = color.RGBA{R: 255, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// PNG encodes img as PNG.
func PNG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// JPEG encodes img as a plain JPEG without metadata.
func JPEG(img image.Image) []byte {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		panic(err)
	}
	return buf.Bytes()
}

// JPEGWithEXIF encodes a marked w×h JPEG carrying an APP1 Exif segment with
// the given orientation, fake camera make and model, and a fake GPS block.
func JPEGWithEXIF(w, h, orientation int) []byte {
	return JPEGWithEXIFImage(Marked(w, h), orientation)
}

// JPEGWithEXIFImage encodes img as JPEG with the synthetic Exif segment.
func JPEGWithEXIFImage(img image.Image, orientation int) []byte {
	plain := JPEG(img)
	payload := append([]byte("Exif\x00\x00"), TIFF(orientation)...)
	segment := make([]byte, 0, 4+len(payload))
	segment = append(segment, 0xFF, 0xE1)
	segment = binary.BigEndian.AppendUint16(segment, uint16(len(payload)+2))
	segment = append(segment, payload...)
	out := append([]byte{}, plain[:2]...) // SOI
	out = append(out, segment...)
	return append(out, plain[2:]...)
}

// PNGWithEXIF returns a PNG carrying an eXIf chunk (orientation, make, GPS).
func PNGWithEXIF(img image.Image, orientation int) []byte {
	return insertPNGChunk(PNG(img), "eXIf", TIFF(orientation))
}

// TIFF builds a little-endian Exif TIFF block: IFD0 with Make, Model,
// Orientation, and a GPS IFD pointer; the GPS IFD holds a latitude reference
// and a marker string.
func TIFF(orientation int) []byte {
	type entry struct {
		tag, typ uint16
		count    uint32
		value    []byte // inline when ≤4 bytes, else stored at an offset
	}
	ascii := func(s string) []byte { return append([]byte(s), 0) }
	short := func(v int) []byte { b := make([]byte, 4); binary.LittleEndian.PutUint16(b, uint16(v)); return b }

	const ifd0Offset = 8
	ifd0 := []entry{
		{0x010F, 2, uint32(len(CameraMake) + 1), ascii(CameraMake)},
		{0x0110, 2, uint32(len(CameraModel) + 1), ascii(CameraModel)},
		{0x0112, 3, 1, short(orientation)},
		{0x8825, 4, 1, nil}, // GPS IFD pointer, patched below
	}
	gps := []entry{
		{0x0001, 2, 2, []byte{'N', 0, 0, 0}},
		{0x001B, 7, uint32(len(GPSMarker)), []byte(GPSMarker)}, // GPSProcessingMethod (undefined)
	}
	ifdSize := func(n int) int { return 2 + n*12 + 4 }

	var data bytes.Buffer
	dataStart := ifd0Offset + ifdSize(len(ifd0))
	offsets := map[*entry]uint32{}
	place := func(e *entry) {
		if len(e.value) > 4 {
			offsets[e] = uint32(dataStart + data.Len())
			data.Write(e.value)
			if data.Len()%2 == 1 {
				data.WriteByte(0)
			}
		}
	}
	for i := range ifd0 {
		place(&ifd0[i])
	}
	gpsOffset := uint32(dataStart + data.Len())
	gpsDataStart := int(gpsOffset) + ifdSize(len(gps))
	var gpsData bytes.Buffer
	for i := range gps {
		if len(gps[i].value) > 4 {
			offsets[&gps[i]] = uint32(gpsDataStart + gpsData.Len())
			gpsData.Write(gps[i].value)
		}
	}
	ifd0[3].value = make([]byte, 4)
	binary.LittleEndian.PutUint32(ifd0[3].value, gpsOffset)

	writeIFD := func(buf *bytes.Buffer, entries []entry) {
		_ = binary.Write(buf, binary.LittleEndian, uint16(len(entries)))
		for i := range entries {
			e := &entries[i]
			_ = binary.Write(buf, binary.LittleEndian, e.tag)
			_ = binary.Write(buf, binary.LittleEndian, e.typ)
			_ = binary.Write(buf, binary.LittleEndian, e.count)
			if off, ok := offsets[e]; ok {
				_ = binary.Write(buf, binary.LittleEndian, off)
			} else {
				v := make([]byte, 4)
				copy(v, e.value)
				buf.Write(v)
			}
		}
		_ = binary.Write(buf, binary.LittleEndian, uint32(0))
	}

	var out bytes.Buffer
	out.WriteString("II")
	_ = binary.Write(&out, binary.LittleEndian, uint16(42))
	_ = binary.Write(&out, binary.LittleEndian, uint32(ifd0Offset))
	writeIFD(&out, ifd0)
	out.Write(data.Bytes())
	writeIFD(&out, gps)
	out.Write(gpsData.Bytes())
	return out.Bytes()
}

// APNG returns a PNG carrying an acTL chunk before IDAT, i.e. an animated PNG.
func APNG() []byte {
	actl := make([]byte, 8)
	binary.BigEndian.PutUint32(actl[0:], 2) // frames
	binary.BigEndian.PutUint32(actl[4:], 0) // loop forever
	return insertPNGChunk(PNG(Marked(8, 8)), "acTL", actl)
}

// HeaderOnlyPNG returns a PNG signature, an IHDR claiming w×h pixels, and IEND,
// with no pixel data. Decoding its header is cheap; decoding it fully fails.
func HeaderOnlyPNG(w, h int) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8], ihdr[9] = 8, 6 // 8-bit RGBA
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, pngChunk("IHDR", ihdr)...)
	return append(out, pngChunk("IEND", nil)...)
}

// AnimatedWebP returns a WebP header declaring animation (VP8X animation flag
// plus an ANIM chunk). It carries no frames; detection must reject it first.
func AnimatedWebP() []byte {
	vp8x := make([]byte, 10)
	vp8x[0] = 0x02 // animation flag
	putUint24LE(vp8x[4:], 15)
	putUint24LE(vp8x[7:], 15)
	anim := make([]byte, 6)
	body := append([]byte("WEBP"), riffChunk("VP8X", vp8x)...)
	body = append(body, riffChunk("ANIM", anim)...)
	return riff(body)
}

// WebPWithEXIF wraps the opaque WebP's VP8 bitstream in an extended (VP8X)
// container that also carries an EXIF chunk with the given orientation.
func WebPWithEXIF(orientation int) []byte {
	src := OpaqueWebP()
	// src is RIFF/WEBP/"VP8 " chunk; reuse that chunk verbatim.
	vp8 := src[12:]
	cfgW, cfgH := webpVP8Size(vp8)
	vp8x := make([]byte, 10)
	vp8x[0] = 0x08 // EXIF flag
	putUint24LE(vp8x[4:], cfgW-1)
	putUint24LE(vp8x[7:], cfgH-1)
	body := append([]byte("WEBP"), riffChunk("VP8X", vp8x)...)
	body = append(body, vp8...)
	body = append(body, riffChunk("EXIF", TIFF(orientation))...)
	return riff(body)
}

func webpVP8Size(vp8Chunk []byte) (int, int) {
	// "VP8 " + size(4) + frame tag(3) + start code(3) + width(2) + height(2)
	p := vp8Chunk[8+3+3:]
	return int(binary.LittleEndian.Uint16(p[0:]) & 0x3FFF), int(binary.LittleEndian.Uint16(p[2:]) & 0x3FFF)
}

func riff(body []byte) []byte {
	out := []byte("RIFF")
	size := make([]byte, 4)
	binary.LittleEndian.PutUint32(size, uint32(len(body)))
	out = append(out, size...)
	return append(out, body...)
}

func riffChunk(fourcc string, data []byte) []byte {
	out := []byte(fourcc)
	size := make([]byte, 4)
	binary.LittleEndian.PutUint32(size, uint32(len(data)))
	out = append(out, size...)
	out = append(out, data...)
	if len(data)%2 == 1 {
		out = append(out, 0)
	}
	return out
}

func putUint24LE(b []byte, v int) {
	b[0], b[1], b[2] = byte(v), byte(v>>8), byte(v>>16)
}

func pngChunk(typ string, data []byte) []byte {
	out := make([]byte, 0, 12+len(data))
	out = binary.BigEndian.AppendUint32(out, uint32(len(data)))
	out = append(out, typ...)
	out = append(out, data...)
	crc := crc32.NewIEEE()
	crc.Write([]byte(typ))
	crc.Write(data)
	return binary.BigEndian.AppendUint32(out, crc.Sum32())
}

// insertPNGChunk inserts a chunk immediately after IHDR.
func insertPNGChunk(src []byte, typ string, data []byte) []byte {
	const afterIHDR = 8 + 8 + 13 + 4
	out := append([]byte{}, src[:afterIHDR]...)
	out = append(out, pngChunk(typ, data)...)
	return append(out, src[afterIHDR:]...)
}
