package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/billykore/project-one/internal/pkg/database"
	"github.com/billykore/project-one/internal/pkg/problem"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
	"gorm.io/gorm"
)

// pendingUploadLockClass namespaces the per-uploader advisory lock that
// serializes the pending-upload cap check.
const pendingUploadLockClass = 9009

type postImageRepository struct{ db *gorm.DB }

var _ ports.PostImageRepository = (*postImageRepository)(nil)

// NewPostImageRepository returns the GORM implementation of PostImageRepository.
func NewPostImageRepository(db *gorm.DB) ports.PostImageRepository {
	return &postImageRepository{db: db}
}

// CreatePending inserts a pending upload. A transaction-scoped advisory lock
// on the uploader makes the cap exact under concurrent uploads.
func (r *postImageRepository) CreatePending(ctx context.Context, image *domain.PostImage, ttl time.Duration) error {
	return r.inTransaction(ctx, func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(?, ?)`, pendingUploadLockClass, image.UploaderID).Error; err != nil {
			return fmt.Errorf("%w: lock uploader: %v", problem.ErrRepositoryFailure, err)
		}
		var pending int64
		err := tx.Model(&postImageModel{}).
			Where("uploader_id = ? AND post_id IS NULL AND removed_at IS NULL AND created_at >= ?", image.UploaderID, time.Now().Add(-ttl)).
			Count(&pending).Error
		if err != nil {
			return fmt.Errorf("%w: count pending uploads: %v", problem.ErrRepositoryFailure, err)
		}
		if pending >= domain.MaxPendingUploadsPerUser {
			return domain.ErrPendingUploadLimit
		}
		model := postImageModel{PublicID: image.ID, UploaderID: image.UploaderID, StorageKey: image.StorageKey, Width: image.Width, Height: image.Height, ContentType: image.ContentType}
		if err := tx.Create(&model).Error; err != nil {
			return fmt.Errorf("%w: insert pending upload: %v", problem.ErrRepositoryFailure, err)
		}
		image.CreatedAt = model.CreatedAt
		return nil
	})
}

// DeletePendingRow removes a pending row whose objects could not be stored.
func (r *postImageRepository) DeletePendingRow(ctx context.Context, id string) error {
	if !validPublicID(id) {
		return nil
	}
	if err := conn(ctx, r.db).Exec(`DELETE FROM post_images WHERE public_id = ? AND post_id IS NULL`, id).Error; err != nil {
		return fmt.Errorf("%w: delete pending upload: %v", problem.ErrRepositoryFailure, err)
	}
	return nil
}

// DiscardPending marks the uploader's own pending upload removed. Discarding
// an already discarded upload succeeds; unknown, foreign, and attached
// uploads are indistinguishable (domain.ErrPostImageNotFound).
func (r *postImageRepository) DiscardPending(ctx context.Context, uploaderID int, id string) error {
	if !validPublicID(id) {
		return domain.ErrPostImageNotFound
	}
	result := conn(ctx, r.db).Exec(`
		UPDATE post_images SET removed_at = COALESCE(removed_at, now())
		WHERE public_id = ? AND uploader_id = ? AND post_id IS NULL`, id, uploaderID)
	if result.Error != nil {
		return fmt.Errorf("%w: discard upload: %v", problem.ErrRepositoryFailure, result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.ErrPostImageNotFound
	}
	return nil
}

// FindServable returns an attached, non-removed image whose post is not deleted.
func (r *postImageRepository) FindServable(ctx context.Context, id string) (*domain.PostImage, error) {
	if !validPublicID(id) {
		return nil, domain.ErrPostImageNotFound
	}
	var model postImageModel
	err := conn(ctx, r.db).
		Table("post_images").
		Select("post_images.*").
		Joins("JOIN posts ON posts.id = post_images.post_id").
		Where("post_images.public_id = ? AND post_images.removed_at IS NULL AND posts.deleted_at IS NULL", id).
		Limit(1).
		Take(&model).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, domain.ErrPostImageNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: find image: %v", problem.ErrRepositoryFailure, err)
	}
	image := model.toDomain()
	return &image, nil
}

// ClaimCleanupBatch locks up to limit rows that are removed or are expired
// pending uploads, hands them to fn, and deletes them only if fn succeeds.
// SKIP LOCKED lets several API instances clean up concurrently.
func (r *postImageRepository) ClaimCleanupBatch(ctx context.Context, ttl time.Duration, limit int, fn func(ctx context.Context, images []domain.PostImage) error) (int, error) {
	claimed := 0
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var models []postImageModel
		err := tx.Raw(`
			SELECT * FROM post_images
			WHERE removed_at IS NOT NULL OR (post_id IS NULL AND created_at < ?)
			ORDER BY id
			LIMIT ?
			FOR UPDATE SKIP LOCKED`, time.Now().Add(-ttl), limit).Scan(&models).Error
		if err != nil {
			return fmt.Errorf("%w: claim cleanup batch: %v", problem.ErrRepositoryFailure, err)
		}
		if len(models) == 0 {
			return nil
		}
		images := make([]domain.PostImage, 0, len(models))
		ids := make([]int64, 0, len(models))
		for i := range models {
			images = append(images, models[i].toDomain())
			ids = append(ids, models[i].ID)
		}
		if err := fn(database.WithTransaction(ctx, tx), images); err != nil {
			return err
		}
		if err := tx.Exec(`DELETE FROM post_images WHERE id IN ?`, ids).Error; err != nil {
			return fmt.Errorf("%w: delete cleaned rows: %v", problem.ErrRepositoryFailure, err)
		}
		claimed = len(models)
		return nil
	})
	return claimed, err
}

// inTransaction joins the context's transaction or starts a new one.
func (r *postImageRepository) inTransaction(ctx context.Context, fn func(tx *gorm.DB) error) error {
	if tx := database.FromContext(ctx, nil); tx != nil {
		return fn(tx.WithContext(ctx))
	}
	return r.db.WithContext(ctx).Transaction(fn)
}
