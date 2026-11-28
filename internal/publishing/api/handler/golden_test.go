package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/billykore/project-one/internal/pkg/adapters/validator"
	pkgmiddleware "github.com/billykore/project-one/internal/pkg/api/middleware"
	"github.com/billykore/project-one/internal/pkg/auth"
	publishingdomain "github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/testkit/mocks"
	"github.com/labstack/echo/v4"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

// Golden files pin the JSON of text-only posts and of the create-post
// validation errors as they were before post images existed (FR-030, SC-008).
// They were captured once with UPDATE_GOLDEN=1 and must not be regenerated to
// make an image-related change pass.

var goldenTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func assertGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "missing golden file %s", path)
	require.Equal(t, string(want), string(got), "response differs from golden %s", path)
}

// problemWithoutVolatileFields drops the per-request members of a problem body.
func problemWithoutVolatileFields(t *testing.T, body []byte) []byte {
	t.Helper()
	var problem map[string]any
	require.NoError(t, json.Unmarshal(body, &problem))
	delete(problem, "instance")
	delete(problem, "request_id")
	out, err := json.MarshalIndent(problem, "", "  ")
	require.NoError(t, err)
	return append(out, '\n')
}

func textOnlyPost() *publishingdomain.Post {
	return &publishingdomain.Post{ID: 7, UserID: 3, Username: "author", Title: "A title", Content: "Plain text body", Tags: []string{"go"}, LikeCount: 2, CreatedAt: goldenTime, UpdatedAt: goldenTime}
}

func TestGoldenTextOnlyPostResponses(t *testing.T) {
	ctrl := gomock.NewController(t)
	queries := mocks.NewMockPostQueryUseCase(ctrl)
	comments := mocks.NewMockCommentUseCase(ctrl)
	users := mocks.NewMockUserLookup(ctrl)
	user := &auth.Principal{ID: 3, Username: "author"}

	t.Run("detail", func(t *testing.T) {
		handler := NewPostQueryHandler(queries, comments, discardPostLogger{})
		ctx, recorder := postContext(http.MethodGet, "/posts/7", "", nil)
		ctx.SetParamNames("id")
		ctx.SetParamValues("7")
		queries.EXPECT().GetPostByID(gomock.Any(), 7).Return(textOnlyPost(), nil)
		comments.EXPECT().GetCommentsByPostID(gomock.Any(), 7).Return([]*publishingdomain.Comment{{ID: 1, Username: "reader", Content: "nice", CreatedAt: goldenTime}}, nil)
		require.NoError(t, handler.GetPostByID(ctx))
		assertGolden(t, "post_detail_text_only.json", recorder.Body.Bytes())
	})
	t.Run("list", func(t *testing.T) {
		handler := NewPostQueryHandler(queries, comments, discardPostLogger{})
		ctx, recorder := postContext(http.MethodGet, "/posts", "", user)
		queries.EXPECT().GetPosts(gomock.Any(), 3, nil, 10).Return([]*publishingdomain.Post{textOnlyPost()}, nil, false, nil)
		require.NoError(t, handler.GetPosts(ctx))
		assertGolden(t, "posts_list_text_only.json", recorder.Body.Bytes())
	})
	t.Run("user posts", func(t *testing.T) {
		handler := NewUserPostsHandler(queries, users, discardPostLogger{})
		ctx, recorder := postContext(http.MethodGet, "/users/author/posts", "", nil)
		ctx.SetParamNames("username")
		ctx.SetParamValues("author")
		users.EXPECT().GetUserByUsername(gomock.Any(), "author").Return(&publishingdomain.Author{ID: 3, Username: "author"}, nil)
		queries.EXPECT().GetPosts(gomock.Any(), 3, nil, 10).Return([]*publishingdomain.Post{textOnlyPost()}, nil, false, nil)
		require.NoError(t, handler.GetUserPosts(ctx))
		assertGolden(t, "user_posts_text_only.json", recorder.Body.Bytes())
	})
}

func TestGoldenCreatePostValidationErrors(t *testing.T) {
	ctrl := gomock.NewController(t)
	commands := mocks.NewMockPostCommandUseCase(ctrl)
	comments := mocks.NewMockCommentUseCase(ctrl)
	handler := NewPostCommandHandler(commands, comments, validator.New(), discardPostLogger{})
	user := &auth.Principal{ID: 3, Username: "author"}

	for name, body := range map[string]string{
		"create_post_validation_short_content.json":   `{"title":"T","content":"short"}`,
		"create_post_validation_missing_content.json": `{"title":"T"}`,
	} {
		t.Run(strings.TrimSuffix(name, ".json"), func(t *testing.T) {
			e := echo.New()
			e.HTTPErrorHandler = pkgmiddleware.ErrorHandler(discardPostLogger{}, "", false)
			recorder := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/posts", strings.NewReader(body))
			req.Header.Set(echo.HeaderContentType, echo.MIMEApplicationJSON)
			ctx := e.NewContext(req, recorder)
			ctx.Set("principal", user)
			err := handler.CreatePost(ctx)
			require.Error(t, err)
			e.HTTPErrorHandler(err, ctx)
			require.Equal(t, http.StatusBadRequest, recorder.Code)
			assertGolden(t, name, problemWithoutVolatileFields(t, recorder.Body.Bytes()))
		})
	}
}

func TestPostDetailIncludesOrderedImages(t *testing.T) {
	ctrl := gomock.NewController(t)
	queries := mocks.NewMockPostQueryUseCase(ctrl)
	comments := mocks.NewMockCommentUseCase(ctrl)
	handler := NewPostQueryHandler(queries, comments, discardPostLogger{})
	post := textOnlyPost()
	post.Content = ""
	post.Images = []publishingdomain.PostImage{
		{ID: "a", Position: 1, Width: 300, Height: 200, AltText: "Boats", StorageKey: "post-images/a"},
		{ID: "b", Position: 2, Width: 100, Height: 400, StorageKey: "post-images/b"},
	}
	ctx, recorder := postContext(http.MethodGet, "/posts/7", "", nil)
	ctx.SetParamNames("id")
	ctx.SetParamValues("7")
	queries.EXPECT().GetPostByID(gomock.Any(), 7).Return(post, nil)
	comments.EXPECT().GetCommentsByPostID(gomock.Any(), 7).Return(nil, nil)
	require.NoError(t, handler.GetPostByID(ctx))

	body := recorder.Body.String()
	require.Contains(t, body, `"images":[{"id":"a","position":1,"width":300,"height":200,"alt_text":"Boats","urls":{"thumb":"/media/images/a/thumb","display":"/media/images/a/display","full":"/media/images/a/full"}},{"id":"b","position":2,"width":100,"height":400,"urls":`)
	require.NotContains(t, body, "post-images/", "storage keys must never be exposed")
}
