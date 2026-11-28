package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	featureflagdomain "github.com/billykore/project-one/internal/featureflags/domain"
	identitydomain "github.com/billykore/project-one/internal/identity/domain"
	"github.com/billykore/project-one/internal/pkg/adapters/validator"
	publishingapi "github.com/billykore/project-one/internal/publishing/api"
	publishinghandler "github.com/billykore/project-one/internal/publishing/api/handler"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/testkit/mocks"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"go.uber.org/mock/gomock"
)

// TestPostImagesFlagGatesOnlyUploads lives in the composition root because it
// drives the real identity Authorize middleware, which needs an identity User;
// bounded contexts may not import identity's domain (depguard). It shows that with post-images disabled,
// uploading is refused with 404 while discarding and serving stay available.
func TestPostImagesFlagGatesOnlyUploads(t *testing.T) {
	ctrl := gomock.NewController(t)
	auth := mocks.NewMockAuthenticator(ctrl)
	auth.EXPECT().Authenticate(gomock.Any(), "token").Return(&identitydomain.User{ID: 3, Username: "author"}, nil).AnyTimes()
	flags := mocks.NewMockFeatureFlagEvaluator(ctrl)
	flags.EXPECT().Evaluate(gomock.Any(), "post-images", gomock.Any()).Return(featureflagdomain.FeatureFlagDecision{Key: "post-images", Enabled: false, Source: featureflagdomain.SourceDisabledAll}).AnyTimes()
	images := mocks.NewMockPostImageUseCase(ctrl)
	log := mocks.NewMockLogger(ctrl)
	log.EXPECT().Info(gomock.Any(), gomock.Any(), gomock.Any()).AnyTimes()

	e := echo.New()
	publishingapi.RegisterRoutes(e, auth, nil, nil, nil, nil, publishinghandler.NewPostImageHandler(images, validator.New(), log), flags)

	request := func(method, path string) int {
		req := httptest.NewRequest(method, path, nil)
		req.Header.Set("Authorization", "Bearer token")
		recorder := httptest.NewRecorder()
		e.ServeHTTP(recorder, req)
		return recorder.Code
	}

	// No Upload expectation: reaching the handler would fail the test.
	assert.Equal(t, http.StatusNotFound, request(http.MethodPost, "/posts/images"))

	id := "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11"
	images.EXPECT().Discard(gomock.Any(), gomock.Any(), id).Return(nil)
	assert.Equal(t, http.StatusNoContent, request(http.MethodDelete, "/posts/images/"+id))

	images.EXPECT().Open(gomock.Any(), id, domain.VariantThumb).Return(nil, nil, domain.ErrPostImageNotFound)
	request(http.MethodGet, "/media/images/"+id+"/thumb") // reached the handler despite the disabled flag
}
