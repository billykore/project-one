// Package api exposes the HTTP routes owned by the publishing bounded context.
package api

import (
	featureflagmiddleware "github.com/billykore/project-one/internal/featureflags/api/middleware"
	featureflagports "github.com/billykore/project-one/internal/featureflags/ports"
	identitymiddleware "github.com/billykore/project-one/internal/identity/api/middleware"
	identityports "github.com/billykore/project-one/internal/identity/ports"
	pkgmiddleware "github.com/billykore/project-one/internal/pkg/api/middleware"
	publishinghandler "github.com/billykore/project-one/internal/publishing/api/handler"
	"github.com/labstack/echo/v4"
)

// RegisterRoutes mounts post, comment, and like endpoints.
func RegisterRoutes(
	e *echo.Echo,
	authenticator identityports.Authenticator,
	postCommandHandler *publishinghandler.PostCommandHandler,
	postQueryHandler *publishinghandler.PostQueryHandler,
	userPostsHandler *publishinghandler.UserPostsHandler,
	commentHandler *publishinghandler.CommentHandler,
	postImageHandler *publishinghandler.PostImageHandler,
	featureFlagEvaluator featureflagports.FeatureFlagEvaluator,
) {
	pkgmiddleware.RegisterErrorMappings(errorMappings)
	// Image routes carry image and upload IDs in their paths (FR-032).
	pkgmiddleware.RegisterPrivateLogPaths("/media/images/", "/posts/images")

	e.GET("/posts/:id", postQueryHandler.GetPostByID)
	e.GET("/users/:username/posts", userPostsHandler.GetUserPosts)
	e.GET("/media/images/:id/:variant", postImageHandler.ServePostImage)

	posts := e.Group("/posts", identitymiddleware.Authorize(authenticator))
	posts.POST("", postCommandHandler.CreatePost, featureflagmiddleware.FeatureFlagGate(featureFlagEvaluator, "post-creation"))
	posts.POST("/images", postImageHandler.UploadPostImage, featureflagmiddleware.FeatureFlagGate(featureFlagEvaluator, "post-images"))
	// Discarding is never gated: authors can always withdraw their own uploads.
	posts.DELETE("/images/:id", postImageHandler.DiscardPostImage)
	posts.GET("", postQueryHandler.GetPosts)
	posts.PUT("/:id", postCommandHandler.UpdatePost)
	posts.DELETE("/:id", postCommandHandler.DeletePost)
	posts.POST("/:id/comments", postCommandHandler.CreateComment)
	posts.POST("/:id/likes", postCommandHandler.LikePost)
	posts.DELETE("/:id/likes", postCommandHandler.UnlikePost)
	posts.GET("/:id/likes", postQueryHandler.GetLikeStatus)

	comments := e.Group("/comments", identitymiddleware.Authorize(authenticator))
	comments.PUT("/:id", commentHandler.EditComment)
	comments.DELETE("/:id", commentHandler.DeleteComment)
}
