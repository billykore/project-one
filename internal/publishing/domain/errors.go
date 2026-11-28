package domain

import "errors"

// Sentinel errors owned by the publishing context.
var (
	// ErrPostNotFound is returned when a post cannot be found in the system.
	ErrPostNotFound = errors.New("post not found")
	// ErrPostNotOwned is returned when a user tries to modify a post they do not own.
	ErrPostNotOwned = errors.New("post not owned by user")
	// ErrInvalidPost is returned when post data is invalid.
	ErrInvalidPost = errors.New("invalid post data")
	// ErrCommentNotFound is returned when a comment cannot be found.
	ErrCommentNotFound = errors.New("comment not found")
	// ErrCommentNotOwned is returned when a user tries to edit or delete a comment they do not own.
	ErrCommentNotOwned = errors.New("comment not owned by user")
	// ErrInvalidComment is returned when a comment does not meet validation criteria.
	ErrInvalidComment = errors.New("invalid comment")
	// ErrCommentTooShort is returned when a comment does not meet the minimum length requirement.
	ErrCommentTooShort = errors.New("comment must be at least 1 character")
	// ErrPostIDMustBeANumber is returned when a post ID provided in a request is not a valid number.
	ErrPostIDMustBeANumber = errors.New("post ID must be a number")
	// ErrInvalidPostID is returned when a post ID provided in a request is invalid (e.g., negative or zero).
	ErrInvalidPostID = errors.New("invalid post ID")
)

// Post image sentinels. Their HTTP mappings live in api/errors.go.
var (
	// ErrImageMissing is returned when an upload request carries no file part.
	ErrImageMissing = errors.New("image file missing")
	// ErrImageTooLarge is returned when an upload exceeds MaxImageBytes.
	ErrImageTooLarge = errors.New("image too large")
	// ErrImageUnsupportedFormat is returned when the sniffed content is not JPEG, PNG, or WebP.
	ErrImageUnsupportedFormat = errors.New("unsupported image format")
	// ErrImageAnimated is returned for animated PNG (APNG) or animated WebP.
	ErrImageAnimated = errors.New("animated image not supported")
	// ErrImageTooManyPixels is returned when width×height exceeds MaxImagePixels or a dimension is zero.
	ErrImageTooManyPixels = errors.New("image has too many pixels")
	// ErrImageUnreadable is returned when an image cannot be decoded.
	ErrImageUnreadable = errors.New("image unreadable")
	// ErrImageProcessingBusy is returned when no processing slot frees up before the request ends.
	ErrImageProcessingBusy = errors.New("image processing busy")
	// ErrPendingUploadLimit is returned when an uploader already holds MaxPendingUploadsPerUser pending uploads.
	ErrPendingUploadLimit = errors.New("too many pending image uploads")
	// ErrTooManyImages is returned when a post would carry more than MaxImagesPerPost images.
	ErrTooManyImages = errors.New("too many images")
	// ErrDuplicateImage is returned when the same image or upload appears twice in one request.
	ErrDuplicateImage = errors.New("duplicate image")
	// ErrAltTextTooLong is returned when alt text exceeds MaxAltTextRunes.
	ErrAltTextTooLong = errors.New("alt text too long")
	// ErrImageUploadUnavailable is returned when an upload is unknown, foreign, expired, or
	// already attached; the cases are deliberately indistinguishable.
	ErrImageUploadUnavailable = errors.New("image upload unavailable")
	// ErrPostContentRequired is returned when a post would have neither body text nor an image.
	ErrPostContentRequired = errors.New("post needs text or an image")
	// ErrPostImagesDisabled is returned when a new image is attached while the post-images flag is off.
	ErrPostImagesDisabled = errors.New("post images disabled")
	// ErrPostImageNotFound is returned when an image is not servable or an upload is not discardable.
	ErrPostImageNotFound = errors.New("post image not found")
	// ErrMediaStorageUnavailable is returned when media storage fails; the cause is wrapped, never exposed.
	ErrMediaStorageUnavailable = errors.New("media storage unavailable")
)

func errorIs(err, target error) bool { return errors.Is(err, target) }
