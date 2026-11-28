package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/billykore/project-one/internal/pkg/adapters/validator"
	"github.com/billykore/project-one/internal/pkg/auth"
	"github.com/billykore/project-one/internal/publishing/domain"
	publishingports "github.com/billykore/project-one/internal/publishing/ports"
	"github.com/billykore/project-one/internal/testkit/mocks"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const uploadID = "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11"

var imageAuthor = &auth.Principal{ID: 3, Username: "author"}

// multipartBody builds a multipart request body with one file part.
func multipartBody(t *testing.T, field, filename, contentType string, data []byte) (*bytes.Buffer, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := textproto.MIMEHeader{}
	header.Set("Content-Disposition", `form-data; name="`+field+`"; filename="`+filename+`"`)
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	require.NoError(t, err)
	_, err = part.Write(data)
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	return &body, writer.FormDataContentType()
}

type uploadHarness struct {
	e        *echo.Echo
	images   *mocks.MockPostImageUseCase
	log      *mocks.MockLogger
	handler  *PostImageHandler
	recorder *httptest.ResponseRecorder
}

func newUploadHarness(t *testing.T) *uploadHarness {
	ctrl := gomock.NewController(t)
	h := &uploadHarness{e: echo.New(), images: mocks.NewMockPostImageUseCase(ctrl), log: mocks.NewMockLogger(ctrl), recorder: httptest.NewRecorder()}
	h.handler = NewPostImageHandler(h.images, validator.New(), h.log)
	// Log lines may carry only bounded result/reason values (FR-032).
	h.log.EXPECT().Info(gomock.Any(), "post image upload", "result", gomock.Any(), "reason", gomock.Any()).AnyTimes()
	return h
}

// do runs the handler and returns its error; HTTP mapping of the domain
// sentinels is pinned separately in api/errors_test.go.
func (h *uploadHarness) do(t *testing.T, body *bytes.Buffer, contentType string) error {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/posts/images", body)
	req.Header.Set(echo.HeaderContentType, contentType)
	ctx := h.e.NewContext(req, h.recorder)
	ctx.Set("principal", imageAuthor)
	return h.handler.UploadPostImage(ctx)
}

func TestUploadPostImageSizeBoundary(t *testing.T) {
	t.Run("exactly 5 MB is accepted", func(t *testing.T) {
		h := newUploadHarness(t)
		data := bytes.Repeat([]byte{0xAB}, domain.MaxImageBytes)
		body, contentType := multipartBody(t, "file", "photo.jpg", "image/jpeg", data)
		expires := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
		h.images.EXPECT().Upload(gomock.Any(), imageAuthor, gomock.Any()).DoAndReturn(func(_ any, _ *auth.Principal, got []byte) (*domain.PostImage, time.Time, error) {
			assert.Len(t, got, domain.MaxImageBytes)
			return &domain.PostImage{ID: uploadID, Width: 30, Height: 40, ContentType: domain.ContentTypeJPEG}, expires, nil
		})
		require.NoError(t, h.do(t, body, contentType))
		require.Equal(t, http.StatusCreated, h.recorder.Code, h.recorder.Body.String())

		var response map[string]any
		require.NoError(t, json.Unmarshal(h.recorder.Body.Bytes(), &response))
		assert.Equal(t, uploadID, response["upload_id"])
		assert.Equal(t, "2026-11-28T10:00:00Z", response["expires_at"])
		for key := range response {
			assert.NotContains(t, strings.ToLower(key), "url", "pending uploads must not expose a URL")
		}
	})
	t.Run("one byte more is rejected before processing", func(t *testing.T) {
		h := newUploadHarness(t)
		body, contentType := multipartBody(t, "file", "photo.jpg", "image/jpeg", bytes.Repeat([]byte{0xAB}, domain.MaxImageBytes+1))
		h.images.EXPECT().RecordRejection(domain.ErrImageTooLarge)
		assert.ErrorIs(t, h.do(t, body, contentType), domain.ErrImageTooLarge)
	})
	t.Run("an oversized body is cut off by the body limit", func(t *testing.T) {
		h := newUploadHarness(t)
		body, contentType := multipartBody(t, "padding", "pad.bin", "application/octet-stream", bytes.Repeat([]byte{1}, maxUploadBody+1))
		h.images.EXPECT().RecordRejection(domain.ErrImageTooLarge)
		assert.ErrorIs(t, h.do(t, body, contentType), domain.ErrImageTooLarge)
	})
}

func TestUploadPostImageMissingFile(t *testing.T) {
	cases := map[string]func(t *testing.T) (*bytes.Buffer, string){
		"wrong field name": func(t *testing.T) (*bytes.Buffer, string) {
			return multipartBody(t, "picture", "a.jpg", "image/jpeg", []byte("x"))
		},
		"empty file": func(t *testing.T) (*bytes.Buffer, string) {
			return multipartBody(t, "file", "a.jpg", "image/jpeg", nil)
		},
		"not multipart": func(*testing.T) (*bytes.Buffer, string) {
			return bytes.NewBufferString(`{"file":"x"}`), echo.MIMEApplicationJSON
		},
	}
	for name, build := range cases {
		t.Run(name, func(t *testing.T) {
			h := newUploadHarness(t)
			body, contentType := build(t)
			h.images.EXPECT().RecordRejection(domain.ErrImageMissing)
			assert.ErrorIs(t, h.do(t, body, contentType), domain.ErrImageMissing)
		})
	}
}

// The declared part type and file name are ignored: the bytes go to the use
// case, which sniffs the real format.
func TestUploadPostImageIgnoresDeclaredTypeAndName(t *testing.T) {
	h := newUploadHarness(t)
	jpegBytes := []byte{0xFF, 0xD8, 0xFF, 0xE0, 1, 2, 3}
	body, contentType := multipartBody(t, "file", "../../etc/passwd.png", "image/png", jpegBytes)
	h.images.EXPECT().Upload(gomock.Any(), imageAuthor, jpegBytes).Return(nil, time.Time{}, domain.ErrImageUnreadable)
	assert.ErrorIs(t, h.do(t, body, contentType), domain.ErrImageUnreadable)
}

func TestUploadPostImageDoesNotSpoolToDisk(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	h := newUploadHarness(t)
	body, contentType := multipartBody(t, "file", "photo.jpg", "image/jpeg", bytes.Repeat([]byte{1}, 4<<20))
	h.images.EXPECT().Upload(gomock.Any(), gomock.Any(), gomock.Any()).Return(&domain.PostImage{ID: uploadID}, time.Now(), nil)
	require.NoError(t, h.do(t, body, contentType))
	require.Equal(t, http.StatusCreated, h.recorder.Code)
	entries, err := os.ReadDir(tmp)
	require.NoError(t, err)
	assert.Empty(t, entries, "multipart data must be streamed, not written to temporary files")
}

func serveRequest(t *testing.T, h *uploadHarness, id, variant string, headers map[string]string) error {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/media/images/"+id+"/"+variant, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	ctx := h.e.NewContext(req, h.recorder)
	ctx.SetParamNames("id", "variant")
	ctx.SetParamValues(id, variant)
	return h.handler.ServePostImage(ctx)
}

func TestServePostImage(t *testing.T) {
	image := &domain.PostImage{ID: uploadID, ContentType: domain.ContentTypePNG}
	open := func(h *uploadHarness) {
		h.images.EXPECT().Open(gomock.Any(), uploadID, domain.VariantThumb).Return(image, &publishingports.StoredObject{Body: io.NopCloser(strings.NewReader("png-bytes")), Size: 9}, nil)
	}

	t.Run("streams with cache and safety headers", func(t *testing.T) {
		h := newUploadHarness(t)
		open(h)
		require.NoError(t, serveRequest(t, h, uploadID, "thumb", nil))
		assert.Equal(t, http.StatusOK, h.recorder.Code)
		assert.Equal(t, "png-bytes", h.recorder.Body.String())
		header := h.recorder.Header()
		assert.Equal(t, "image/png", header.Get("Content-Type"))
		assert.Equal(t, "9", header.Get("Content-Length"))
		assert.Equal(t, `"`+uploadID+`-thumb"`, header.Get("ETag"))
		assert.Equal(t, "public, max-age=60", header.Get("Cache-Control"))
		assert.Equal(t, "nosniff", header.Get("X-Content-Type-Options"))
		assert.Equal(t, "inline", header.Get("Content-Disposition"))
	})
	t.Run("matching If-None-Match answers 304 after re-checking availability", func(t *testing.T) {
		h := newUploadHarness(t)
		open(h)
		require.NoError(t, serveRequest(t, h, uploadID, "thumb", map[string]string{"If-None-Match": `"` + uploadID + `-thumb"`}))
		assert.Equal(t, http.StatusNotModified, h.recorder.Code)
		assert.Empty(t, h.recorder.Body.String())
	})
	t.Run("removed or unknown images are not found", func(t *testing.T) {
		h := newUploadHarness(t)
		h.images.EXPECT().Open(gomock.Any(), uploadID, domain.VariantFull).Return(nil, nil, domain.ErrPostImageNotFound)
		assert.ErrorIs(t, serveRequest(t, h, uploadID, "full", nil), domain.ErrPostImageNotFound)
	})
	for name, path := range map[string][2]string{"malformed id": {"not-a-uuid", "thumb"}, "unknown variant": {uploadID, "huge"}, "traversal": {"..", "thumb"}} {
		t.Run(name+" is not found without touching storage", func(t *testing.T) {
			h := newUploadHarness(t) // no Open expectation: any call fails the test
			assert.ErrorIs(t, serveRequest(t, h, path[0], path[1], nil), domain.ErrPostImageNotFound)
		})
	}
}

func TestDiscardPostImage(t *testing.T) {
	discard := func(h *uploadHarness, id string) error {
		ctx := h.e.NewContext(httptest.NewRequest(http.MethodDelete, "/posts/images/"+id, nil), h.recorder)
		ctx.SetParamNames("id")
		ctx.SetParamValues(id)
		ctx.Set("principal", imageAuthor)
		return h.handler.DiscardPostImage(ctx)
	}
	t.Run("own pending upload", func(t *testing.T) {
		h := newUploadHarness(t)
		h.images.EXPECT().Discard(gomock.Any(), imageAuthor, uploadID).Return(nil)
		require.NoError(t, discard(h, uploadID))
		assert.Equal(t, http.StatusNoContent, h.recorder.Code)
	})
	t.Run("not discardable", func(t *testing.T) {
		h := newUploadHarness(t)
		h.images.EXPECT().Discard(gomock.Any(), imageAuthor, uploadID).Return(domain.ErrPostImageNotFound)
		assert.ErrorIs(t, discard(h, uploadID), domain.ErrPostImageNotFound)
	})
	t.Run("malformed id never reaches the use case", func(t *testing.T) {
		h := newUploadHarness(t)
		assert.ErrorIs(t, discard(h, "not-a-uuid"), domain.ErrPostImageNotFound)
	})
}
