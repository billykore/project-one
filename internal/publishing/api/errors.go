package api

import (
	"net/http"

	pkgmiddleware "github.com/billykore/project-one/internal/pkg/api/middleware"
	"github.com/billykore/project-one/internal/pkg/problem"
	"github.com/billykore/project-one/internal/publishing/domain"
)

// errorMappings maps the publishing context's sentinel errors to problem details.
var errorMappings = map[error]pkgmiddleware.ErrorMapping{
	// ErrPostNotOwned was unmapped (answering 500) although the API documented
	// 403; image editing needs a clean refusal (FR-012).
	domain.ErrPostNotOwned:        {Status: http.StatusForbidden, Code: problem.CodePermissionDenied, TypeSlug: "permission-denied", Title: "Forbidden", Detail: "You can only change your own posts."},
	domain.ErrPostNotFound:        {Status: http.StatusNotFound, Code: problem.CodeNotFound, TypeSlug: "not-found", Title: "Not Found", Detail: "Post not found"},
	domain.ErrInvalidPost:         {Status: http.StatusBadRequest, Code: problem.CodeInvalidArgument, TypeSlug: "invalid-argument", Title: "Bad Request", Detail: "Invalid post data"},
	domain.ErrAlreadyLiked:        {Status: http.StatusConflict, Code: problem.CodeAlreadyExists, TypeSlug: "already-exists", Title: "Conflict", Detail: "Post already liked"},
	domain.ErrNotLiked:            {Status: http.StatusNotFound, Code: problem.CodeNotFound, TypeSlug: "not-found", Title: "Not Found", Detail: "Post not liked"},
	domain.ErrCommentNotFound:     {Status: http.StatusNotFound, Code: problem.CodeNotFound, TypeSlug: "not-found", Title: "Not Found", Detail: "Comment not found"},
	domain.ErrPostIDMustBeANumber: {Status: http.StatusBadRequest, Code: problem.CodeInvalidArgument, TypeSlug: "invalid-argument", Title: "Bad Request", Detail: "Post ID must be a number"},

	// Post images (contracts/http-api.md "Problem types").
	domain.ErrImageMissing:            {Status: http.StatusBadRequest, Code: problem.CodeInvalidArgument, TypeSlug: "image-missing", Title: "Bad Request", Detail: "Choose an image file to upload."},
	domain.ErrImageTooLarge:           {Status: http.StatusRequestEntityTooLarge, Code: problem.CodeInvalidArgument, TypeSlug: "image-too-large", Title: "Content Too Large", Detail: "Images must be 5 MB or smaller."},
	domain.ErrImageUnsupportedFormat:  {Status: http.StatusUnsupportedMediaType, Code: problem.CodeInvalidArgument, TypeSlug: "image-unsupported-format", Title: "Unsupported Media Type", Detail: "Only JPEG, PNG, and WebP images are accepted."},
	domain.ErrImageAnimated:           {Status: http.StatusUnprocessableEntity, Code: problem.CodeInvalidArgument, TypeSlug: "image-animated", Title: "Unprocessable Content", Detail: "Animated images are not supported."},
	domain.ErrImageTooManyPixels:      {Status: http.StatusUnprocessableEntity, Code: problem.CodeInvalidArgument, TypeSlug: "image-too-many-pixels", Title: "Unprocessable Content", Detail: "Images must be 50 megapixels or smaller."},
	domain.ErrImageUnreadable:         {Status: http.StatusUnprocessableEntity, Code: problem.CodeInvalidArgument, TypeSlug: "image-unreadable", Title: "Unprocessable Content", Detail: "The image file is damaged or could not be read."},
	domain.ErrPendingUploadLimit:      {Status: http.StatusConflict, Code: problem.CodeConflict, TypeSlug: "image-pending-limit", Title: "Conflict", Detail: "You have too many unsaved image uploads. Save or remove some before uploading more."},
	domain.ErrTooManyImages:           {Status: http.StatusUnprocessableEntity, Code: problem.CodeInvalidArgument, TypeSlug: "image-limit-exceeded", Title: "Unprocessable Content", Detail: "A post can have at most 4 images."},
	domain.ErrDuplicateImage:          {Status: http.StatusBadRequest, Code: problem.CodeInvalidArgument, TypeSlug: "invalid-argument", Title: "Bad Request", Detail: "Each image can appear only once in a post."},
	domain.ErrAltTextTooLong:          {Status: http.StatusUnprocessableEntity, Code: problem.CodeInvalidArgument, TypeSlug: "image-alt-text-too-long", Title: "Unprocessable Content", Detail: "Alt text must be 300 characters or fewer."},
	domain.ErrImageUploadUnavailable:  {Status: http.StatusUnprocessableEntity, Code: problem.CodeInvalidArgument, TypeSlug: "image-upload-unavailable", Title: "Unprocessable Content", Detail: "One or more images are no longer available. Upload them again."},
	domain.ErrPostContentRequired:     {Status: http.StatusUnprocessableEntity, Code: problem.CodeInvalidArgument, TypeSlug: "post-content-required", Title: "Unprocessable Content", Detail: "A post needs text or at least one image."},
	domain.ErrPostImagesDisabled:      {Status: http.StatusForbidden, Code: problem.CodePermissionDenied, TypeSlug: "post-images-unavailable", Title: "Forbidden", Detail: "Image attachments are not available."},
	domain.ErrPostImageNotFound:       {Status: http.StatusNotFound, Code: problem.CodeNotFound, TypeSlug: "not-found", Title: "Not Found", Detail: "Image not found"},
	domain.ErrMediaStorageUnavailable: {Status: http.StatusServiceUnavailable, Code: problem.CodeInternal, TypeSlug: "media-storage-unavailable", Title: "Service Unavailable", Detail: "Images are temporarily unavailable. Try again shortly."},
	domain.ErrImageProcessingBusy:     {Status: http.StatusServiceUnavailable, Code: problem.CodeInternal, TypeSlug: "image-processing-busy", Title: "Service Unavailable", Detail: "Image processing is busy. Try again shortly."},
}
