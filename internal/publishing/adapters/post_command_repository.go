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
	"gorm.io/gorm/clause"
)

type postCommandRepository struct {
	db *gorm.DB
	// unattachedTTL is how long a pending upload stays attachable.
	unattachedTTL time.Duration
}

// NewPostCommandRepository returns the GORM command repository. Every method
// joins the transaction carried by ctx when one is present.
func NewPostCommandRepository(db *gorm.DB, unattachedTTL time.Duration) ports.PostCommandRepository {
	return &postCommandRepository{db: db, unattachedTTL: unattachedTTL}
}

// Load returns the post with its active images. Inside a transaction the
// posts row is locked FOR UPDATE, so concurrent edits of one post serialize
// and the last successful save's image list is exactly what remains.
func (r *postCommandRepository) Load(ctx context.Context, id int) (*domain.Post, error) {
	query := conn(ctx, r.db).Where("id = ?", id)
	if database.FromContext(ctx, nil) != nil {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	model, err := findPost(ctx, query)
	if err != nil {
		return nil, err
	}
	post := model.toDomain()
	if err := withImages(ctx, r.db, []*domain.Post{post}); err != nil {
		return nil, err
	}
	return post, nil
}

func (r *postCommandRepository) Save(ctx context.Context, post *domain.Post) error {
	db := conn(ctx, r.db)
	if post.ID == 0 {
		var model postModel
		model.fromDomain(post)
		if err := db.Create(&model).Error; err != nil {
			return fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, err)
		}
		post.ID = int(model.ID)
		post.CreatedAt = model.CreatedAt
		post.UpdatedAt = model.UpdatedAt
	} else {
		model := postModel{Model: gorm.Model{ID: uint(post.ID)}}
		model.fromDomain(post)
		result := db.Model(&model).Select("Title", "Content", "Tags", "LikeCount").Updates(&model)
		if result.Error != nil {
			return fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, result.Error)
		}
		if result.RowsAffected == 0 {
			return domain.ErrPostNotFound
		}
		post.UpdatedAt = model.UpdatedAt
	}

	if err := syncKeptImages(ctx, r.db, post); err != nil {
		return err
	}
	if err := attachImages(ctx, r.db, post, r.unattachedTTL); err != nil {
		return err
	}
	post.MarkImagesPersisted()
	return nil
}

// Delete soft-deletes the post and marks its images removed in the caller's
// transaction, so they stop being served at once (FR-015); the media janitor
// deletes their bytes later.
func (r *postCommandRepository) Delete(ctx context.Context, post *domain.Post) error {
	result := conn(ctx, r.db).Delete(&postModel{}, post.ID)
	if result.Error != nil {
		return fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, result.Error)
	}
	if result.RowsAffected == 0 {
		return domain.ErrPostNotFound
	}
	return removeAllImages(ctx, r.db, post.ID)
}

func mapPostReadError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return domain.ErrPostNotFound
	}
	return fmt.Errorf("%w: %v", problem.ErrRepositoryFailure, err)
}
