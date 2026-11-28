package ports

import (
	"context"

	"github.com/billykore/project-one/internal/pkg/auth"
	vo "github.com/billykore/project-one/internal/pkg/pagination"
	"github.com/billykore/project-one/internal/publishing/domain"
)

// PostCommandRepository is the driven port for state-changing post commands.
type PostCommandRepository interface {
	// Load returns an aggregate root, including its active Images ordered by
	// position. Inside a transaction the posts row is locked FOR UPDATE.
	Load(ctx context.Context, id int) (*domain.Post, error)
	// Save persists the aggregate root, whether new or modified, and syncs its
	// images in the caller's transaction: pending uploads are attached (each
	// must be the author's own, unexpired, unattached upload, otherwise
	// domain.ErrImageUploadUnavailable), kept images are re-positioned and
	// re-described, and dropped images are marked removed.
	Save(ctx context.Context, post *domain.Post) error
	// Delete soft-deletes the post and marks all of its active images removed.
	Delete(ctx context.Context, post *domain.Post) error
}

// PostQueryRepository is the driven port for read-only post queries.
type PostQueryRepository interface {
	// GetByID retrieves a post by its identifier.
	GetByID(ctx context.Context, id int) (*domain.Post, error)
	// GetUserPosts retrieves a cursor-paginated page of posts for a user.
	GetUserPosts(ctx context.Context, userID int, cursor *vo.Cursor, limit int) ([]*domain.Post, error)
	// GetFeed retrieves a cursor-paginated page of posts authored by the given users.
	GetFeed(ctx context.Context, userIDs []int, cursor *vo.Cursor, limit int) ([]*domain.Post, error)
}

// PostCommandUseCase is the driving port for state-changing post actions.
type PostCommandUseCase interface {
	// CreatePost creates a new post, attaching any uploaded images atomically.
	CreatePost(ctx context.Context, user *auth.Principal, input domain.NewPostInput) (*domain.Post, error)
	// UpdatePost updates an existing post of the user, including its images when input.Images is set.
	UpdatePost(ctx context.Context, user *auth.Principal, postID int, input domain.PostUpdateInput) (*domain.Post, error)
	// DeletePost removes a post for a specific user.
	DeletePost(ctx context.Context, userID int, postID int) error
	// LikePost likes a post by the authenticated user. If already liked, it behaves idempotently.
	LikePost(ctx context.Context, postID int, actor *auth.Principal) (likeCount int, err error)
	// UnlikePost unlikes a post by the authenticated user. If not liked, it behaves idempotently.
	UnlikePost(ctx context.Context, postID int, actor *auth.Principal) (likeCount int, err error)
}

// PostQueryUseCase is the driving port for read-only post actions.
type PostQueryUseCase interface {
	// GetPostByID retrieves a post by its identifier.
	GetPostByID(ctx context.Context, postID int) (*domain.Post, error)
	// GetPosts retrieves posts and cursor-pagination metadata for a user.
	GetPosts(ctx context.Context, userID int, cursor *vo.Cursor, limit int) (posts []*domain.Post, nextCursor *vo.Cursor, hasMore bool, err error)
	// GetLikeStatus retrieves whether a user likes a post and its current like count.
	GetLikeStatus(ctx context.Context, postID int, userID int) (liked bool, likeCount int, err error)
}
