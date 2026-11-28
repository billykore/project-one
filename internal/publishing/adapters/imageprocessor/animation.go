package imageprocessor

import (
	"bytes"
	"encoding/binary"

	"github.com/billykore/project-one/internal/publishing/domain"
)

// isAnimated reports animated PNG (an acTL chunk before IDAT) and animated
// WebP (the VP8X animation flag or an ANIM chunk). JPEG cannot be animated.
func isAnimated(format string, data []byte) bool {
	switch format {
	case domain.ContentTypePNG:
		return isAPNG(data)
	case domain.ContentTypeWebP:
		return isAnimatedWebP(data)
	default:
		return false
	}
}

func isAPNG(data []byte) bool {
	found := false
	walkPNGChunks(data, func(typ string, _ []byte) bool {
		switch typ {
		case "acTL":
			found = true
			return false
		case "IDAT":
			return false
		}
		return true
	})
	return found
}

func isAnimatedWebP(data []byte) bool {
	found := false
	walkWebPChunks(data, func(fourcc string, chunk []byte) bool {
		switch fourcc {
		case "VP8X":
			if len(chunk) > 0 && chunk[0]&0x02 != 0 {
				found = true
				return false
			}
		case "ANIM", "ANMF":
			found = true
			return false
		}
		return true
	})
	return found
}

// walkPNGChunks calls fn for each well-formed chunk until fn returns false or
// the data ends. Truncated chunks stop the walk.
func walkPNGChunks(data []byte, fn func(typ string, chunk []byte) bool) {
	const signature = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(data, []byte(signature)) {
		return
	}
	for p := len(signature); p+8 <= len(data); {
		length := int(binary.BigEndian.Uint32(data[p:]))
		typ := string(data[p+4 : p+8])
		end := p + 8 + length
		if length < 0 || end+4 > len(data) || end < p {
			return
		}
		if !fn(typ, data[p+8:end]) {
			return
		}
		p = end + 4 // skip CRC
	}
}

// walkWebPChunks calls fn for each chunk of a RIFF/WEBP container.
func walkWebPChunks(data []byte, fn func(fourcc string, chunk []byte) bool) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return
	}
	for p := 12; p+8 <= len(data); {
		fourcc := string(data[p : p+4])
		size := int(binary.LittleEndian.Uint32(data[p+4:]))
		end := p + 8 + size
		if size < 0 || end > len(data) || end < p {
			return
		}
		if !fn(fourcc, data[p+8:end]) {
			return
		}
		p = end + size%2 // chunks are padded to even length
	}
}
