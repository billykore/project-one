package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/billykore/project-one/internal/pkg/adapters/validator"
	pkgmiddleware "github.com/billykore/project-one/internal/pkg/api/middleware"
	"github.com/billykore/project-one/internal/pkg/auth"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/testkit/mocks"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Text-only validation errors are pinned by TestGoldenCreatePostValidationErrors
// (golden_test.go), which runs against the current handler.

type createHarness struct {
	e        *echo.Echo
	commands *mocks.MockPostCommandUseCase
	handler  *PostCommandHandler
}

func newCreateHarness(t *testing.T) *createHarness {
	ctrl := gomock.NewController(t)
	h := &createHarness{e: echo.New(), commands: mocks.NewMockPostCommandUseCase(ctrl)}
	h.e.HTTPErrorHandler = pkgmiddleware.ErrorHandler(discardPostLogger{}, "", false)
	h.handler = NewPostCommandHandler(h.commands, mocks.NewMockCommentUseCase(ctrl), validator.New(), discardPostLogger{})
	return h
}

func (h *createHarness) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/posts", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	ctx := h.e.NewContext(req, recorder)
	ctx.Set("principal", &auth.Principal{ID: 3, Username: "author"})
	if err := h.handler.CreatePost(ctx); err != nil {
		h.e.HTTPErrorHandler(err, ctx)
	}
	return recorder
}

func TestCreatePostImageOnly(t *testing.T) {
	h := newCreateHarness(t)
	h.commands.EXPECT().CreatePost(gomock.Any(), gomock.Any(), domain.NewPostInput{
		Title:  "Harbour",
		Images: []domain.ImageSlot{{UploadID: uploadID, AltText: "Boats at dusk"}},
	}).Return(&domain.Post{ID: 5}, nil)

	recorder := h.post(t, `{"title":"Harbour","images":[{"upload_id":"`+uploadID+`","alt_text":"Boats at dusk"}]}`)
	assert.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
}

func TestCreatePostWithImagesSkipsContentRules(t *testing.T) {
	h := newCreateHarness(t)
	// "short" would fail the text-only min=10 rule; with an image it is a caption.
	h.commands.EXPECT().CreatePost(gomock.Any(), gomock.Any(), gomock.Any()).Return(&domain.Post{ID: 6}, nil)
	recorder := h.post(t, `{"title":"T","content":"short","images":[{"upload_id":"`+uploadID+`"}]}`)
	assert.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
}

func TestCreatePostImageValidationNamesTheImage(t *testing.T) {
	cases := map[string]struct {
		body      string
		wantField string
		wantTag   string
	}{
		"alt text over 300 characters": {`{"title":"T","images":[{"upload_id":"` + uploadID + `"},{"upload_id":"5e2a1c3d-0000-4000-8000-000000000001","alt_text":"` + strings.Repeat("é", 301) + `"}]}`, "Images[1].AltText", "max"},
		"malformed upload id":          {`{"title":"T","images":[{"upload_id":"../../etc"}]}`, "Images[0].UploadID", "uuid"},
		"five images":                  {`{"title":"T","images":[` + strings.Repeat(`{"upload_id":"`+uploadID+`"},`, 4) + `{"upload_id":"` + uploadID + `"}]}`, "Images", "max"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			recorder := newCreateHarness(t).post(t, tc.body)
			require.Equal(t, http.StatusBadRequest, recorder.Code)
			var problem struct {
				Errors []struct {
					Field  string `json:"field"`
					Reason string `json:"reason"`
				} `json:"errors"`
			}
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &problem))
			require.NotEmpty(t, problem.Errors)
			assert.Equal(t, tc.wantField, problem.Errors[0].Field)
			assert.Equal(t, tc.wantTag, problem.Errors[0].Reason)
		})
	}
}

func TestCreatePostAltTextOf300IsAccepted(t *testing.T) {
	h := newCreateHarness(t)
	h.commands.EXPECT().CreatePost(gomock.Any(), gomock.Any(), gomock.Any()).Return(&domain.Post{ID: 7}, nil)
	recorder := h.post(t, `{"title":"T","images":[{"upload_id":"`+uploadID+`","alt_text":"`+strings.Repeat("é", 300)+`"}]}`)
	assert.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
}

func (h *createHarness) put(t *testing.T, body string) (*httptest.ResponseRecorder, error) {
	t.Helper()
	recorder := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPut, "/posts/5", strings.NewReader(body))
	req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
	ctx := h.e.NewContext(req, recorder)
	ctx.SetParamNames("id")
	ctx.SetParamValues("5")
	ctx.Set("principal", &auth.Principal{ID: 3, Username: "author"})
	return recorder, h.handler.UpdatePost(ctx)
}

func TestUpdatePostWithoutImagesKeepsThem(t *testing.T) {
	for _, body := range []string{`{"title":"New title"}`, `{"title":"New title","images":null}`, `{}`} {
		h := newCreateHarness(t)
		h.commands.EXPECT().UpdatePost(gomock.Any(), gomock.Any(), 5, gomock.Any()).DoAndReturn(func(_ any, _ *auth.Principal, _ int, input domain.PostUpdateInput) (*domain.Post, error) {
			assert.Nil(t, input.Images, "body %s must keep images", body)
			return &domain.Post{ID: 5}, nil
		})
		recorder, err := h.put(t, body)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, recorder.Code)
	}
}

func TestUpdatePostMapsTheImageList(t *testing.T) {
	h := newCreateHarness(t)
	h.commands.EXPECT().UpdatePost(gomock.Any(), gomock.Any(), 5, domain.PostUpdateInput{Images: &[]domain.ImageSlot{
		{UploadID: uploadID, AltText: "new"},
		{ExistingID: "5e2a1c3d-0000-4000-8000-000000000001"},
	}}).Return(&domain.Post{ID: 5}, nil)
	_, err := h.put(t, `{"images":[{"upload_id":"`+uploadID+`","alt_text":"new"},{"id":"5e2a1c3d-0000-4000-8000-000000000001"}]}`)
	require.NoError(t, err)

	h = newCreateHarness(t)
	h.commands.EXPECT().UpdatePost(gomock.Any(), gomock.Any(), 5, domain.PostUpdateInput{Images: &[]domain.ImageSlot{}}).Return(&domain.Post{ID: 5}, nil)
	_, err = h.put(t, `{"images":[]}`)
	require.NoError(t, err, "an empty list removes every image")
}

func TestUpdatePostRejectsMalformedImageEntries(t *testing.T) {
	both := `{"images":[{"id":"` + uploadID + `","upload_id":"` + uploadID + `"}]}`
	neither := `{"images":[{"alt_text":"orphan"}]}`
	for name, body := range map[string]string{"both ids": both, "neither id": neither} {
		t.Run(name, func(t *testing.T) {
			_, err := newCreateHarness(t).put(t, body)
			assert.ErrorIs(t, err, domain.ErrInvalidPost)
		})
	}
	t.Run("alt text over 300 characters", func(t *testing.T) {
		_, err := newCreateHarness(t).put(t, `{"images":[{"id":"`+uploadID+`","alt_text":"`+strings.Repeat("a", 301)+`"}]}`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "AltText")
	})
	t.Run("five images", func(t *testing.T) {
		_, err := newCreateHarness(t).put(t, `{"images":[`+strings.Repeat(`{"id":"`+uploadID+`"},`, 4)+`{"id":"`+uploadID+`"}]}`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "max")
	})
}

func TestUpdateAndDeleteByNonOwnerAreRefused(t *testing.T) {
	h := newCreateHarness(t)
	h.commands.EXPECT().UpdatePost(gomock.Any(), gomock.Any(), 5, gomock.Any()).Return(nil, domain.ErrPostNotOwned)
	_, err := h.put(t, `{"images":[]}`)
	assert.ErrorIs(t, err, domain.ErrPostNotOwned)

	h.commands.EXPECT().DeletePost(gomock.Any(), 3, 5).Return(domain.ErrPostNotOwned)
	recorder := httptest.NewRecorder()
	ctx := h.e.NewContext(httptest.NewRequest(http.MethodDelete, "/posts/5", nil), recorder)
	ctx.SetParamNames("id")
	ctx.SetParamValues("5")
	ctx.Set("principal", &auth.Principal{ID: 3, Username: "author"})
	assert.ErrorIs(t, h.handler.DeletePost(ctx), domain.ErrPostNotOwned)
	// The 403 permission-denied mapping is pinned in api/errors_test.go.
}
