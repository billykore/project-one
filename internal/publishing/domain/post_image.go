package domain

import (
	"strings"
	"time"
	"unicode/utf8"
)

// Upload and attachment limits for post images (spec FR-001, FR-002, FR-005, FR-009).
const (
	// MaxImagesPerPost is the most images one post may carry.
	MaxImagesPerPost = 4
	// MaxImageBytes is the largest accepted upload ("5 MB"); exactly this size is accepted.
	MaxImageBytes = 5 * 1024 * 1024
	// MaxImagePixels caps width×height so small files cannot decode to huge buffers.
	MaxImagePixels = 50_000_000
	// MaxAltTextRunes is the alt-text limit, counted in Unicode code points.
	MaxAltTextRunes = 300
	// MaxPendingUploadsPerUser caps uploads an author may hold without attaching them.
	MaxPendingUploadsPerUser = 20
)

// Accepted source formats, determined by content sniffing.
const (
	ContentTypeJPEG = "image/jpeg"
	ContentTypePNG  = "image/png"
	ContentTypeWebP = "image/webp"
)

// ImageVariant names one stored rendition of an image.
type ImageVariant string

const (
	// VariantThumb is at most 640 px on its longest edge, for grids and small screens.
	VariantThumb ImageVariant = "thumb"
	// VariantDisplay is at most 1280 px on its longest edge, for detail views.
	VariantDisplay ImageVariant = "display"
	// VariantFull is at most 4096 px on its longest edge, for the full-size viewer.
	VariantFull ImageVariant = "full"
)

// ImageVariants lists every stored variant, largest first.
var ImageVariants = []ImageVariant{VariantFull, VariantDisplay, VariantThumb}

// MaxEdge returns the longest-edge bound of the variant in pixels.
func (v ImageVariant) MaxEdge() int {
	switch v {
	case VariantThumb:
		return 640
	case VariantDisplay:
		return 1280
	default:
		return 4096
	}
}

// ParseImageVariant accepts only known variant names. An unknown variant is
// reported exactly like an unknown image so that probing reveals nothing.
func ParseImageVariant(value string) (ImageVariant, error) {
	switch v := ImageVariant(value); v {
	case VariantThumb, VariantDisplay, VariantFull:
		return v, nil
	default:
		return "", ErrPostImageNotFound
	}
}

// PostImage is one still image owned by the publishing context. While PostID
// is zero the image is a pending upload visible to nobody; once attached it
// belongs to exactly one post.
type PostImage struct {
	// ID is the opaque public identifier: the upload ID while pending and the
	// image ID once attached. It never encodes the uploader or the file name.
	ID         string
	UploaderID int
	PostID     int
	// StorageKey is the internal object-key prefix; never exposed by the API.
	StorageKey  string
	Position    int
	AltText     string
	Width       int
	Height      int
	ContentType string
	CreatedAt   time.Time
	AttachedAt  *time.Time
	RemovedAt   *time.Time
}

// StorageKeyFor returns the storage key prefix for a new image ID.
func StorageKeyFor(id string) string { return "post-images/" + id }

// Path is the API-relative location of a variant. It is publishing's published
// language for image locations, used by readers in other contexts.
func (i PostImage) Path(variant ImageVariant) string {
	return "/media/images/" + i.ID + "/" + string(variant)
}

// VariantKey is the internal storage object key of a variant.
func (i PostImage) VariantKey(variant ImageVariant) string {
	return i.StorageKey + "/" + string(variant)
}

// VariantKeys returns the storage keys of every variant of the image.
func (i PostImage) VariantKeys() []string {
	keys := make([]string, 0, len(ImageVariants))
	for _, v := range ImageVariants {
		keys = append(keys, i.VariantKey(v))
	}
	return keys
}

// ImageSlot is one entry of an author's desired, ordered image list. Exactly
// one of ExistingID (an image already on the post) or UploadID (the author's
// pending upload) is set.
type ImageSlot struct {
	ExistingID string
	UploadID   string
	AltText    string
}

// NormalizeAltText trims alt text; whitespace-only text means "no alt text".
func NormalizeAltText(alt string) string { return strings.TrimSpace(alt) }

// ValidAltText reports whether normalized alt text is within the limit.
func ValidAltText(alt string) bool { return utf8.RuneCountInString(alt) <= MaxAltTextRunes }
