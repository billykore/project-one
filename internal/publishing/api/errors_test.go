package api

import (
	"net/http"
	"testing"

	pkgmiddleware "github.com/billykore/project-one/internal/pkg/api/middleware"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/stretchr/testify/assert"
)

// TestImageProblemTypes pins every post-image sentinel to the status and
// problem type in contracts/http-api.md "Problem types".
func TestImageProblemTypes(t *testing.T) {
	pkgmiddleware.RegisterErrorMappings(errorMappings)
	want := map[error]struct {
		status int
		slug   string
	}{
		domain.ErrImageMissing:            {http.StatusBadRequest, "image-missing"},
		domain.ErrImageTooLarge:           {http.StatusRequestEntityTooLarge, "image-too-large"},
		domain.ErrImageUnsupportedFormat:  {http.StatusUnsupportedMediaType, "image-unsupported-format"},
		domain.ErrImageAnimated:           {http.StatusUnprocessableEntity, "image-animated"},
		domain.ErrImageTooManyPixels:      {http.StatusUnprocessableEntity, "image-too-many-pixels"},
		domain.ErrImageUnreadable:         {http.StatusUnprocessableEntity, "image-unreadable"},
		domain.ErrPendingUploadLimit:      {http.StatusConflict, "image-pending-limit"},
		domain.ErrTooManyImages:           {http.StatusUnprocessableEntity, "image-limit-exceeded"},
		domain.ErrDuplicateImage:          {http.StatusBadRequest, "invalid-argument"},
		domain.ErrAltTextTooLong:          {http.StatusUnprocessableEntity, "image-alt-text-too-long"},
		domain.ErrImageUploadUnavailable:  {http.StatusUnprocessableEntity, "image-upload-unavailable"},
		domain.ErrPostContentRequired:     {http.StatusUnprocessableEntity, "post-content-required"},
		domain.ErrPostImagesDisabled:      {http.StatusForbidden, "post-images-unavailable"},
		domain.ErrPostImageNotFound:       {http.StatusNotFound, "not-found"},
		domain.ErrMediaStorageUnavailable: {http.StatusServiceUnavailable, "media-storage-unavailable"},
		domain.ErrImageProcessingBusy:     {http.StatusServiceUnavailable, "image-processing-busy"},
		domain.ErrPostNotOwned:            {http.StatusForbidden, "permission-denied"},
	}
	for sentinel, expected := range want {
		mapping := pkgmiddleware.LookupError(sentinel)
		assert.Equal(t, expected.status, mapping.Status, sentinel.Error())
		assert.Equal(t, expected.slug, mapping.TypeSlug, sentinel.Error())
		assert.NotEmpty(t, mapping.Detail, sentinel.Error())
	}
}
