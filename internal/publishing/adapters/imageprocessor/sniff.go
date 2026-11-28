// Package imageprocessor validates uploaded images and re-encodes them in pure
// Go. Only decoded pixels survive re-encoding, so every embedded metadata
// block (EXIF, XMP, IPTC, ICC, text chunks, comments) is dropped by
// construction rather than by a list of known tags.
package imageprocessor

import (
	"net/http"

	"github.com/billykore/project-one/internal/publishing/domain"
)

// sniffFormat identifies the real format from the leading bytes. The upload's
// file name and declared content type are never consulted.
func sniffFormat(data []byte) (string, error) {
	head := data
	if len(head) > 512 {
		head = head[:512]
	}
	switch kind := http.DetectContentType(head); kind {
	case domain.ContentTypeJPEG, domain.ContentTypePNG, domain.ContentTypeWebP:
		return kind, nil
	default:
		return "", domain.ErrImageUnsupportedFormat
	}
}
