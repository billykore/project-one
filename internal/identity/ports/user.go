package ports

import (
	"context"

	"github.com/billykore/project-one/internal/identity/domain"
	vo "github.com/billykore/project-one/internal/pkg/pagination"
)

// UserRepository is a driven port for user persistence.
type UserRepository interface {
	// GetUserByEmail retrieves a user by their email address.
	GetUserByEmail(ctx context.Context, email string) (*domain.User, error)
	// GetUserByUsername retrieves a user by their username.
	GetUserByUsername(ctx context.Context, username string) (*domain.User, error)
	// GetUserByID retrieves a user by their ID.
	GetUserByID(ctx context.Context, id int) (*domain.User, error)
	// CreateUser saves a new user to the repository.
	CreateUser(ctx context.Context, user *domain.User) error
	// UpdateUser updates user details, including password if changed.
	UpdateUser(ctx context.Context, user *domain.User) error
	// ReplacePasswordHash stores newHash only while the user's stored hash is
	// still oldHash, and touches no other profile field. It reports false when
	// the stored hash has changed in the meantime.
	ReplacePasswordHash(ctx context.Context, userID int, oldHash, newHash string) (bool, error)
	// UpdateProfile updates the mutable profile fields (first_name, last_name, username).
	UpdateProfile(ctx context.Context, user *domain.User) error
}

// UserUseCase is a driving port for user-related application logic.
type UserUseCase interface {
	// Register creates a new user account.
	Register(ctx context.Context, user *domain.User) error
	// GetUser retrieves a user by their username.
	GetUser(ctx context.Context, username string) (*domain.User, error)
	// ChangePassword verifies the old password and sets the new password for an authenticated user.
	ChangePassword(ctx context.Context, userID int, oldPassword, newPassword string) error
	// UpdateProfile updates the authenticated user's profile fields (first_name, last_name, username).
	UpdateProfile(ctx context.Context, userID int, user *domain.User) error
	// SearchUsers searches for users by username prefix/fuzzy match.
	// query must be at least 3 characters; limit is clamped to 1–20.
	// cursor is an opaque pagination cursor (nil for first page).
	// Returns results, nextCursor (nil if no more pages), and hasMore.
	SearchUsers(ctx context.Context, query string, cursor *vo.Cursor, limit int) ([]domain.SearchResult, *vo.Cursor, bool, error)
}

// UserSearchRepository is a driven port for user search operations.
type UserSearchRepository interface {
	// Search returns users matching the query using trigram and prefix matching.
	// Results are ordered by relevance: exact match → prefix match → trigram similarity.
	// cursor is an opaque pagination cursor (nil for first page).
	// Returns results, nextCursor (nil if no more pages), and hasMore.
	Search(ctx context.Context, query string, cursor *vo.Cursor, limit int) ([]domain.SearchResult, *vo.Cursor, bool, error)
}
