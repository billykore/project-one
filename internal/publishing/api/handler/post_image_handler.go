package handler

import (
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"

	request "github.com/billykore/project-one/internal/pkg/api/request"
	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/publishing/api/dto"
	"github.com/billykore/project-one/internal/publishing/domain"
	publishingports "github.com/billykore/project-one/internal/publishing/ports"
	"github.com/labstack/echo/v4"
)

// maxUploadBody allows one maximum-size image plus multipart framing.
const maxUploadBody = domain.MaxImageBytes + 64<<10

// PostImageHandler owns the post image upload, discard, and media routes.
// Its logs carry only bounded result/reason values: never the uploader, the
// file name, the client's declared content type, or an image ID.
type PostImageHandler struct {
	images    publishingports.PostImageUseCase
	validator pkgports.Validator
	log       pkgports.Logger
}

// NewPostImageHandler builds the post image handler.
func NewPostImageHandler(images publishingports.PostImageUseCase, validator pkgports.Validator, log pkgports.Logger) *PostImageHandler {
	return &PostImageHandler{images: images, validator: validator, log: log}
}

// UploadPostImage handles POST /posts/images.
//
//	@Summary		Upload a post image
//	@Description	Uploads one JPEG, PNG, or WebP image (at most 5 MB and 50 megapixels) as a pending upload. Format is detected from the content; the file name and declared type are ignored. Location and camera metadata are removed. The upload is never served until it is attached to a post, and expires after 24 hours otherwise.
//	@Tags			posts,images
//	@Accept			multipart/form-data
//	@Produce		json
//	@Param			file					formData	file	true	"Image file"
//	@Success		201						{object}	dto.PostImageUploadResponse
//	@Failure		400,401,404,409,413,415	{object}	dto.ProblemDetail
//	@Failure		422,500,503				{object}	dto.ProblemDetail
//	@Security		BearerAuth
//	@Router			/posts/images [post]
func (h *PostImageHandler) UploadPostImage(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		return echo.ErrUnauthorized
	}
	ctx := c.Request().Context()
	data, err := readImagePart(c)
	if err != nil {
		h.images.RecordRejection(err)
		h.logUploadOutcome(c, err)
		return err
	}
	image, expiresAt, err := h.images.Upload(ctx, user, data)
	if err != nil {
		h.logUploadOutcome(c, err)
		return err
	}
	h.logUploadOutcome(c, nil)
	return c.JSON(http.StatusCreated, dto.PostImageUploadResponse{UploadID: image.ID, Width: image.Width, Height: image.Height, ContentType: image.ContentType, ExpiresAt: expiresAt.UTC()})
}

// readImagePart streams the request through a hard size limit and returns
// the bytes of the first part named "file". Nothing is spooled to disk.
func readImagePart(c echo.Context) ([]byte, error) {
	req := c.Request()
	req.Body = http.MaxBytesReader(c.Response(), req.Body, maxUploadBody)
	reader, err := req.MultipartReader()
	if err != nil {
		return nil, domain.ErrImageMissing
	}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, domain.ErrImageMissing
		}
		if err != nil {
			return nil, uploadReadError(err)
		}
		if part.FormName() != "file" {
			_ = part.Close()
			continue
		}
		return readLimited(part)
	}
}

func readLimited(part *multipart.Part) ([]byte, error) {
	defer func() { _ = part.Close() }()
	data, err := io.ReadAll(io.LimitReader(part, domain.MaxImageBytes+1))
	if err != nil {
		return nil, uploadReadError(err)
	}
	if len(data) > domain.MaxImageBytes {
		return nil, domain.ErrImageTooLarge
	}
	if len(data) == 0 {
		return nil, domain.ErrImageMissing
	}
	return data, nil
}

func uploadReadError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return domain.ErrImageTooLarge
	}
	return domain.ErrImageMissing
}

func (h *PostImageHandler) logUploadOutcome(c echo.Context, err error) {
	result, reason := domain.UploadReasonFor(err)
	h.log.Info(c.Request().Context(), "post image upload", "result", string(result), "reason", string(reason))
}

// servePostImageParams are the validated path parameters of the media route.
type servePostImageParams struct {
	ID      string `param:"id" validate:"required,uuid"`
	Variant string `param:"variant" validate:"required,oneof=thumb display full"`
}

// mediaCacheControl bounds how long browsers and proxies may keep an image
// after it is removed or its post is deleted (FR-015: within 60 seconds).
const mediaCacheControl = "public, max-age=60"

// ServePostImage handles GET /media/images/:id/:variant.
//
//	@Summary		Get a post image
//	@Description	Streams one variant (thumb ≤640 px, display ≤1280 px, full ≤4096 px) of an image attached to a visible post. Pending uploads, removed images, and images of deleted posts are not found. Responses may be cached for at most 60 seconds.
//	@Tags			posts,images
//	@Produce		image/jpeg,image/png
//	@Param			id		path	string	true	"Image ID"
//	@Param			variant	path	string	true	"Variant"	Enums(thumb, display, full)
//	@Success		200		{file}	binary
//	@Success		304		"Not modified"
//	@Failure		404,503	{object}	dto.ProblemDetail
//	@Router			/media/images/{id}/{variant} [get]
func (h *PostImageHandler) ServePostImage(c echo.Context) error {
	params := servePostImageParams{ID: c.Param("id"), Variant: c.Param("variant")}
	if err := h.validator.Validate(params); err != nil {
		// An invalid ID or variant is indistinguishable from an unknown image.
		return domain.ErrPostImageNotFound
	}
	variant, err := domain.ParseImageVariant(params.Variant)
	if err != nil {
		return err
	}
	etag := `"` + params.ID + "-" + params.Variant + `"`
	header := c.Response().Header()

	image, object, err := h.images.Open(c.Request().Context(), params.ID, variant)
	if err != nil {
		return err
	}
	defer func() { _ = object.Body.Close() }()

	header.Set("ETag", etag)
	header.Set(echo.HeaderCacheControl, mediaCacheControl)
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set(echo.HeaderContentDisposition, "inline")
	// Variants are immutable, so a matching validator means nothing changed;
	// availability is still re-checked above on every request.
	if match := c.Request().Header.Get("If-None-Match"); match != "" && match == etag {
		return c.NoContent(http.StatusNotModified)
	}
	if object.Size > 0 {
		header.Set(echo.HeaderContentLength, strconv.FormatInt(object.Size, 10))
	}
	return c.Stream(http.StatusOK, image.ContentType, object.Body)
}

// discardPostImageParams are the validated path parameters of the discard route.
type discardPostImageParams struct {
	ID string `param:"id" validate:"required,uuid"`
}

// DiscardPostImage handles DELETE /posts/images/:id.
//
//	@Summary		Discard a pending upload
//	@Description	Discards the caller's own image upload that is not attached to a post. Discarding twice succeeds. Unknown uploads, other users' uploads, and attached images are not found.
//	@Tags			posts,images
//	@Param			id	path	string	true	"Upload ID"
//	@Success		204
//	@Failure		401,404,500	{object}	dto.ProblemDetail
//	@Security		BearerAuth
//	@Router			/posts/images/{id} [delete]
func (h *PostImageHandler) DiscardPostImage(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		return echo.ErrUnauthorized
	}
	params := discardPostImageParams{ID: c.Param("id")}
	if err := h.validator.Validate(params); err != nil {
		return domain.ErrPostImageNotFound
	}
	if err := h.images.Discard(c.Request().Context(), user, params.ID); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}
