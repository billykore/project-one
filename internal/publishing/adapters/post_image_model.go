package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/billykore/project-one/internal/pkg/database"
	"github.com/billykore/project-one/internal/pkg/problem"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// postImageModel maps the post_images table. One table holds pending uploads
// (post_id NULL), attached images, and removed rows awaiting byte deletion.
type postImageModel struct {
	ID          int64 `gorm:"primaryKey"`
	PublicID    string
	UploaderID  int
	PostID      *int
	StorageKey  string
	Position    *int
	AltText     *string
	Width       int
	Height      int
	ContentType string
	CreatedAt   time.Time
	AttachedAt  *time.Time
	RemovedAt   *time.Time
}

func (postImageModel) TableName() string { return "post_images" }

func (m *postImageModel) toDomain() domain.PostImage {
	image := domain.PostImage{ID: m.PublicID, UploaderID: m.UploaderID, StorageKey: m.StorageKey, Width: m.Width, Height: m.Height, ContentType: m.ContentType, CreatedAt: m.CreatedAt, AttachedAt: m.AttachedAt, RemovedAt: m.RemovedAt}
	if m.PostID != nil {
		image.PostID = *m.PostID
	}
	if m.Position != nil {
		image.Position = *m.Position
	}
	if m.AltText != nil {
		image.AltText = *m.AltText
	}
	return image
}

func nullableAlt(alt string) *string {
	if alt == "" {
		return nil
	}
	return &alt
}

// conn returns the context's transaction when present, otherwise db.
func conn(ctx context.Context, db *gorm.DB) *gorm.DB {
	return database.FromContext(ctx, db).WithContext(ctx)
}

// validPublicID reports whether id can be compared against a UUID column
// without a database error; anything else can never match a row.
func validPublicID(id string) bool {
	_, err := uuid.Parse(id)
	return err == nil
}

// loadActiveImages returns the active images of postIDs, grouped by post and
// ordered by position, with one bounded query (no N+1).
func loadActiveImages(ctx context.Context, db *gorm.DB, postIDs []int) (map[int][]domain.PostImage, error) {
	byPost := make(map[int][]domain.PostImage, len(postIDs))
	if len(postIDs) == 0 {
		return byPost, nil
	}
	var models []postImageModel
	err := conn(ctx, db).
		Where("post_id IN ? AND removed_at IS NULL", postIDs).
		Order("post_id, position").
		Limit(len(postIDs) * domain.MaxImagesPerPost).
		Find(&models).Error
	if err != nil {
		return nil, fmt.Errorf("%w: load post images: %v", problem.ErrRepositoryFailure, err)
	}
	for i := range models {
		image := models[i].toDomain()
		byPost[image.PostID] = append(byPost[image.PostID], image)
	}
	return byPost, nil
}

// attachImages, inside the caller's transaction, attaches each pending upload
// to post. An upload must be the author's own, unattached, not removed, and
// younger than ttl; otherwise the whole save fails with
// ErrImageUploadUnavailable and the transaction rolls back (FR-008, FR-013).
func attachImages(ctx context.Context, db *gorm.DB, post *domain.Post, ttl time.Duration) error {
	cutoff := time.Now().Add(-ttl)
	for _, image := range post.PendingAttachments() {
		if !validPublicID(image.ID) {
			return domain.ErrImageUploadUnavailable
		}
		result := conn(ctx, db).Exec(`
			UPDATE post_images
			SET post_id = ?, position = ?, alt_text = ?, attached_at = now()
			WHERE public_id = ? AND uploader_id = ? AND post_id IS NULL AND removed_at IS NULL AND created_at >= ?`,
			post.ID, image.Position, nullableAlt(image.AltText), image.ID, post.UserID, cutoff)
		if result.Error != nil {
			return fmt.Errorf("%w: attach post image: %v", problem.ErrRepositoryFailure, result.Error)
		}
		if result.RowsAffected != 1 {
			return domain.ErrImageUploadUnavailable
		}
	}
	return nil
}

// syncKeptImages updates the position and alt text of images that stay on
// post, and marks the images it dropped as removed.
func syncKeptImages(ctx context.Context, db *gorm.DB, post *domain.Post) error {
	if removed := post.RemovedImageIDs(); len(removed) > 0 {
		err := conn(ctx, db).Exec(`UPDATE post_images SET removed_at = now() WHERE post_id = ? AND public_id IN ? AND removed_at IS NULL`, post.ID, removed).Error
		if err != nil {
			return fmt.Errorf("%w: remove post images: %v", problem.ErrRepositoryFailure, err)
		}
	}
	for _, image := range post.Images {
		if post.IsPendingAttachment(image.ID) {
			continue
		}
		result := conn(ctx, db).Exec(`UPDATE post_images SET position = ?, alt_text = ? WHERE post_id = ? AND public_id = ? AND removed_at IS NULL`,
			image.Position, nullableAlt(image.AltText), post.ID, image.ID)
		if result.Error != nil {
			return fmt.Errorf("%w: update post image: %v", problem.ErrRepositoryFailure, result.Error)
		}
		if result.RowsAffected != 1 {
			return domain.ErrImageUploadUnavailable
		}
	}
	return nil
}

// removeAllImages marks every active image of postID removed.
func removeAllImages(ctx context.Context, db *gorm.DB, postID int) error {
	if err := conn(ctx, db).Exec(`UPDATE post_images SET removed_at = now() WHERE post_id = ? AND removed_at IS NULL`, postID).Error; err != nil {
		return fmt.Errorf("%w: remove post images: %v", problem.ErrRepositoryFailure, err)
	}
	return nil
}
