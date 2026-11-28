package handler

import (
	"net/http"
	"strconv"

	request "github.com/billykore/project-one/internal/pkg/api/request"
	pkgports "github.com/billykore/project-one/internal/pkg/ports"
	"github.com/billykore/project-one/internal/publishing/api/dto"
	"github.com/billykore/project-one/internal/publishing/domain"
	publishingports "github.com/billykore/project-one/internal/publishing/ports"
	"github.com/labstack/echo/v4"
)

// PostCommandHandler owns all state-changing post routes.
type PostCommandHandler struct {
	postUseCase    publishingports.PostCommandUseCase
	commentUseCase publishingports.CommentUseCase
	validator      pkgports.Validator
	log            pkgports.Logger
}

func NewPostCommandHandler(postUseCase publishingports.PostCommandUseCase, commentUseCase publishingports.CommentUseCase, validator pkgports.Validator, log pkgports.Logger) *PostCommandHandler {
	return &PostCommandHandler{postUseCase: postUseCase, commentUseCase: commentUseCase, validator: validator, log: log}
}

// textOnlyPostRules are the body rules of a post without images. They keep
// the original field names and tags so validation errors for text-only posts
// are byte-identical to the responses before post images existed.
type textOnlyPostRules struct {
	Title   string `validate:"required"`
	Content string `validate:"required,min=10"`
}

// CreatePost handles POST /posts.
//
//	@Summary		Create post
//	@Description	Creates a post. Content needs at least 10 characters unless at least one uploaded image is attached; images keep the given order.
//	@Tags			posts
//	@Accept			json
//	@Produce		json
//	@Param			request				body		dto.CreatePostRequest	true	"Post details"
//	@Success		201					{object}	dto.CreatePostResponse
//	@Failure		400,401,403,422,500	{object}	dto.ProblemDetail
//	@Security		BearerAuth
//	@Router			/posts [post]
func (h *PostCommandHandler) CreatePost(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		h.log.Error(c.Request().Context(), "CreatePost failed", "error", "user not found in context")
		return echo.ErrUnauthorized
	}
	var req dto.CreatePostRequest
	if err := c.Bind(&req); err != nil {
		h.log.Error(c.Request().Context(), "CreatePost failed", "username", user.Username, "error", "invalid request body")
		return echo.ErrBadRequest
	}
	var rules any = req
	if len(req.Images) == 0 {
		rules = textOnlyPostRules{Title: req.Title, Content: req.Content}
	}
	if err := h.validator.Validate(rules); err != nil {
		h.log.Error(c.Request().Context(), "CreatePost failed", "username", user.Username, "validation_error", err)
		return err
	}
	var images []domain.ImageSlot
	for _, image := range req.Images {
		images = append(images, domain.ImageSlot{UploadID: image.UploadID, AltText: image.AltText})
	}
	post, err := h.postUseCase.CreatePost(c.Request().Context(), user, domain.NewPostInput{Title: req.Title, Content: req.Content, Tags: req.Tags, Images: images})
	if err != nil {
		h.log.Error(c.Request().Context(), "CreatePost failed", "username", user.Username, "error", err)
		return err
	}
	h.log.Info(c.Request().Context(), "CreatePost succeeded", "username", user.Username, "post_id", post.ID)
	return c.JSON(http.StatusCreated, dto.CreatePostResponse{ID: post.ID, Message: "Post created successfully"})
}

// UpdatePost handles PUT /posts/:id.
//
//	@Summary		Update post
//	@Description	Updates the caller's own post. Omit images to keep them; send the complete ordered list to add (upload_id), remove, reorder, or re-describe (id) them.
//	@Tags			posts
//	@Accept			json
//	@Produce		json
//	@Param			id						path		int						true	"Post ID"
//	@Param			request					body		dto.UpdatePostRequest	true	"Post details"
//	@Success		200						{object}	dto.PostResponse
//	@Failure		400,401,403,404,422,500	{object}	dto.ProblemDetail
//	@Security		BearerAuth
//	@Router			/posts/{id} [put]
func (h *PostCommandHandler) UpdatePost(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		h.log.Error(c.Request().Context(), "UpdatePost failed", "error", "user not found in context")
		return echo.ErrUnauthorized
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return domain.ErrPostIDMustBeANumber
	}
	var req dto.UpdatePostRequest
	if err := c.Bind(&req); err != nil {
		return echo.ErrBadRequest
	}
	if err := h.validator.Validate(req); err != nil {
		return err
	}
	input := domain.PostUpdateInput{Title: req.Title, Content: req.Content}
	if req.Images != nil {
		images := make([]domain.ImageSlot, 0, len(*req.Images))
		for _, image := range *req.Images {
			if (image.ID == "") == (image.UploadID == "") {
				return domain.ErrInvalidPost
			}
			images = append(images, domain.ImageSlot{ExistingID: image.ID, UploadID: image.UploadID, AltText: image.AltText})
		}
		input.Images = &images
	}
	post, err := h.postUseCase.UpdatePost(c.Request().Context(), user, id, input)
	if err != nil {
		h.log.Error(c.Request().Context(), "UpdatePost failed", "username", user.Username, "post_id", id, "error", err)
		return err
	}
	return c.JSON(http.StatusOK, dto.PostResponse{ID: post.ID, Message: "Post updated successfully", UpdatedAt: post.UpdatedAt})
}

// DeletePost handles DELETE /posts/:id.
//
//	@Summary	Delete post
//	@Tags		posts
//	@Param		id					path		int	true	"Post ID"
//	@Success	200					{object}	dto.PostResponse
//	@Failure	400,401,403,404,500	{object}	dto.ProblemDetail
//	@Security	BearerAuth
//	@Router		/posts/{id} [delete]
func (h *PostCommandHandler) DeletePost(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		return echo.ErrUnauthorized
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return domain.ErrPostIDMustBeANumber
	}
	if err := h.postUseCase.DeletePost(c.Request().Context(), user.ID, id); err != nil {
		h.log.Error(c.Request().Context(), "DeletePost failed", "username", user.Username, "post_id", id, "error", err)
		return err
	}
	return c.JSON(http.StatusOK, dto.PostResponse{ID: id, Message: "Post deleted successfully"})
}

// CreateComment handles POST /posts/:id/comments.
//
//	@Summary	Create comment
//	@Tags		posts,comments
//	@Accept		json
//	@Produce	json
//	@Param		id		path	int							true	"Post ID"
//	@Param		request	body	dto.CreateCommentRequest	true	"Comment details"
//	@Success	201
//	@Failure	400,401,404,500	{object}	dto.ProblemDetail
//	@Security	BearerAuth
//	@Router		/posts/{id}/comments [post]
func (h *PostCommandHandler) CreateComment(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		return echo.ErrUnauthorized
	}
	var req dto.CreateCommentRequest
	if err := c.Bind(&req); err != nil {
		return echo.ErrBadRequest
	}
	if err := h.validator.Validate(req); err != nil {
		return err
	}
	if err := h.commentUseCase.AddComment(c.Request().Context(), req.ID, user, req.Content); err != nil {
		h.log.Error(c.Request().Context(), "CreateComment failed", "username", user.Username, "post_id", req.ID, "error", err)
		return err
	}
	return c.NoContent(http.StatusCreated)
}

// LikePost handles POST /posts/:id/likes.
//
//	@Summary	Like post
//	@Tags		posts,likes
//	@Produce	json
//	@Param		id				path		int	true	"Post ID"
//	@Success	200				{object}	dto.LikeResponse
//	@Failure	400,401,404,500	{object}	dto.ProblemDetail
//	@Security	BearerAuth
//	@Router		/posts/{id}/likes [post]
func (h *PostCommandHandler) LikePost(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		return echo.ErrUnauthorized
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return domain.ErrPostIDMustBeANumber
	}
	count, err := h.postUseCase.LikePost(c.Request().Context(), id, user)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto.LikeResponse{Liked: true, LikeCount: count})
}

// UnlikePost handles DELETE /posts/:id/likes.
//
//	@Summary	Unlike post
//	@Tags		posts,likes
//	@Produce	json
//	@Param		id				path		int	true	"Post ID"
//	@Success	200				{object}	dto.LikeResponse
//	@Failure	400,401,404,500	{object}	dto.ProblemDetail
//	@Security	BearerAuth
//	@Router		/posts/{id}/likes [delete]
func (h *PostCommandHandler) UnlikePost(c echo.Context) error {
	user, ok := request.CurrentUser(c)
	if !ok {
		return echo.ErrUnauthorized
	}
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil {
		return domain.ErrPostIDMustBeANumber
	}
	count, err := h.postUseCase.UnlikePost(c.Request().Context(), id, user)
	if err != nil {
		return err
	}
	return c.JSON(http.StatusOK, dto.LikeResponse{Liked: false, LikeCount: count})
}
