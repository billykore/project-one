package domain

// Closed label vocabularies for image measurements. Metrics adapters must map
// any value outside these sets to "other" so label cardinality stays bounded.
// None of them may ever carry an identity, key, or file name.

// UploadResult is the outcome of one upload request.
type UploadResult string

const (
	UploadAccepted UploadResult = "accepted"
	UploadRejected UploadResult = "rejected"
	UploadFailed   UploadResult = "failed"
)

// UploadReason explains a rejected or failed upload; accepted uploads use UploadReasonNone.
type UploadReason string

const (
	UploadReasonNone              UploadReason = "none"
	UploadReasonMissing           UploadReason = "missing"
	UploadReasonTooLarge          UploadReason = "too_large"
	UploadReasonUnsupportedFormat UploadReason = "unsupported_format"
	UploadReasonAnimated          UploadReason = "animated"
	UploadReasonTooManyPixels     UploadReason = "too_many_pixels"
	UploadReasonUnreadable        UploadReason = "unreadable"
	UploadReasonPendingLimit      UploadReason = "pending_limit"
	UploadReasonProcessingBusy    UploadReason = "processing_busy"
	UploadReasonStorage           UploadReason = "storage"
	UploadReasonOther             UploadReason = "other"
)

// UploadReasons lists every valid UploadReason.
var UploadReasons = []UploadReason{UploadReasonNone, UploadReasonMissing, UploadReasonTooLarge, UploadReasonUnsupportedFormat, UploadReasonAnimated, UploadReasonTooManyPixels, UploadReasonUnreadable, UploadReasonPendingLimit, UploadReasonProcessingBusy, UploadReasonStorage, UploadReasonOther}

// AttachRejectionReason explains why a create or update was refused because of its images.
type AttachRejectionReason string

const (
	AttachTooManyImages     AttachRejectionReason = "too_many_images"
	AttachDuplicate         AttachRejectionReason = "duplicate"
	AttachAltTextTooLong    AttachRejectionReason = "alt_text_too_long"
	AttachUploadUnavailable AttachRejectionReason = "upload_unavailable"
	AttachContentRequired   AttachRejectionReason = "content_required"
	AttachFeatureDisabled   AttachRejectionReason = "feature_disabled"
	AttachOther             AttachRejectionReason = "other"
)

// AttachRejectionReasons lists every valid AttachRejectionReason.
var AttachRejectionReasons = []AttachRejectionReason{AttachTooManyImages, AttachDuplicate, AttachAltTextTooLong, AttachUploadUnavailable, AttachContentRequired, AttachFeatureDisabled, AttachOther}

// StorageOperation is the media storage call that failed.
type StorageOperation string

const (
	StoragePut    StorageOperation = "put"
	StorageGet    StorageOperation = "get"
	StorageDelete StorageOperation = "delete"
)

// CleanupKind classifies rows whose bytes the janitor reclaimed.
type CleanupKind string

const (
	CleanupExpiredUpload   CleanupKind = "expired_upload"
	CleanupDiscardedUpload CleanupKind = "discarded_upload"
	CleanupRemovedImage    CleanupKind = "removed_image"
)

// UploadReasonFor maps an upload error to its bounded metric reason.
func UploadReasonFor(err error) (UploadResult, UploadReason) {
	switch {
	case err == nil:
		return UploadAccepted, UploadReasonNone
	case errorIs(err, ErrImageMissing):
		return UploadRejected, UploadReasonMissing
	case errorIs(err, ErrImageTooLarge):
		return UploadRejected, UploadReasonTooLarge
	case errorIs(err, ErrImageUnsupportedFormat):
		return UploadRejected, UploadReasonUnsupportedFormat
	case errorIs(err, ErrImageAnimated):
		return UploadRejected, UploadReasonAnimated
	case errorIs(err, ErrImageTooManyPixels):
		return UploadRejected, UploadReasonTooManyPixels
	case errorIs(err, ErrImageUnreadable):
		return UploadRejected, UploadReasonUnreadable
	case errorIs(err, ErrPendingUploadLimit):
		return UploadRejected, UploadReasonPendingLimit
	case errorIs(err, ErrImageProcessingBusy):
		return UploadFailed, UploadReasonProcessingBusy
	case errorIs(err, ErrMediaStorageUnavailable):
		return UploadFailed, UploadReasonStorage
	default:
		return UploadFailed, UploadReasonOther
	}
}

// AttachReasonFor maps an attach error to its bounded metric reason; ok is
// false when the error is not an image-attachment rejection.
func AttachReasonFor(err error) (AttachRejectionReason, bool) {
	switch {
	case errorIs(err, ErrTooManyImages):
		return AttachTooManyImages, true
	case errorIs(err, ErrDuplicateImage):
		return AttachDuplicate, true
	case errorIs(err, ErrAltTextTooLong):
		return AttachAltTextTooLong, true
	case errorIs(err, ErrImageUploadUnavailable):
		return AttachUploadUnavailable, true
	case errorIs(err, ErrPostContentRequired):
		return AttachContentRequired, true
	case errorIs(err, ErrPostImagesDisabled):
		return AttachFeatureDisabled, true
	default:
		return "", false
	}
}
