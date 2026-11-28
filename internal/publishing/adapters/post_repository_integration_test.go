package repository

import (
	"context"
	"testing"

	"github.com/billykore/project-one/internal/pkg/database"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// saveNewPostInTx creates a post with the given upload attached, inside a
// transaction, exactly as the create use case does, and reports the post ID
// the save produced (0 when it failed).
func saveNewPostInTx(t *testing.T, db *gorm.DB, author int, uploadID, alt string) (int, error) {
	t.Helper()
	repo := NewPostCommandRepository(db, testTTL)
	post := &domain.Post{UserID: author, Username: "author", Title: "title"}
	_, err := post.SetImages([]domain.ImageSlot{{UploadID: uploadID, AltText: alt}})
	require.NoError(t, err)
	err = db.Transaction(func(tx *gorm.DB) error {
		return repo.Save(database.WithTransaction(context.Background(), tx), post)
	})
	if err != nil {
		return 0, err
	}
	return post.ID, nil
}

func TestSaveAttachesOnlyOwnFreshPendingUploads(t *testing.T) {
	db := openPostsTestDB(t)
	images := NewPostImageRepository(db)
	ctx := context.Background()

	t.Run("valid attach", func(t *testing.T) {
		author := createTestUser(t, db)
		upload := newPendingImage(author)
		require.NoError(t, images.CreatePending(ctx, upload, testTTL))

		postID, err := saveNewPostInTx(t, db, author, upload.ID, "Fishing boats at dusk")
		require.NoError(t, err)

		var model postImageModel
		require.NoError(t, db.Where("public_id = ?", upload.ID).Take(&model).Error)
		require.NotNil(t, model.PostID)
		assert.Equal(t, postID, *model.PostID)
		require.NotNil(t, model.Position)
		assert.Equal(t, 1, *model.Position)
		require.NotNil(t, model.AltText)
		assert.Equal(t, "Fishing boats at dusk", *model.AltText)
		assert.NotNil(t, model.AttachedAt)
	})

	refused := map[string]func(t *testing.T, author int) string{
		"another user's upload": func(t *testing.T, _ int) string {
			other := createTestUser(t, db)
			upload := newPendingImage(other)
			require.NoError(t, images.CreatePending(ctx, upload, testTTL))
			return upload.ID
		},
		"expired upload": func(t *testing.T, author int) string {
			upload := newPendingImage(author)
			require.NoError(t, images.CreatePending(ctx, upload, testTTL))
			ageRow(t, db, upload.ID, 2*testTTL)
			return upload.ID
		},
		"upload already attached elsewhere": func(t *testing.T, author int) string {
			upload := newPendingImage(author)
			require.NoError(t, images.CreatePending(ctx, upload, testTTL))
			attachDirectly(t, db, upload.ID, createTestPost(t, db, author), 1)
			return upload.ID
		},
		"discarded upload": func(t *testing.T, author int) string {
			upload := newPendingImage(author)
			require.NoError(t, images.CreatePending(ctx, upload, testTTL))
			require.NoError(t, images.DiscardPending(ctx, author, upload.ID))
			return upload.ID
		},
	}
	for name, prepare := range refused {
		t.Run(name, func(t *testing.T) {
			author := createTestUser(t, db)
			uploadID := prepare(t, author)
			// The "already attached" case created its own post; count only new ones.
			var before int64
			require.NoError(t, db.Table("posts").Where("user_id = ?", author).Count(&before).Error)

			_, err := saveNewPostInTx(t, db, author, uploadID, "")
			assert.ErrorIs(t, err, domain.ErrImageUploadUnavailable)

			var after int64
			require.NoError(t, db.Table("posts").Where("user_id = ?", author).Count(&after).Error)
			assert.Equal(t, before, after, "the post insert must roll back with the failed attach")
		})
	}
}

func TestDeleteRemovesTheImagesOfThePost(t *testing.T) {
	db := openPostsTestDB(t)
	images := NewPostImageRepository(db)
	ctx := context.Background()
	author := createTestUser(t, db)
	upload := newPendingImage(author)
	require.NoError(t, images.CreatePending(ctx, upload, testTTL))
	postID, err := saveNewPostInTx(t, db, author, upload.ID, "")
	require.NoError(t, err)
	_, err = images.FindServable(ctx, upload.ID)
	require.NoError(t, err, "attached image is servable before deletion")

	repo := NewPostCommandRepository(db, testTTL)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTransaction(ctx, tx)
		post, err := repo.Load(txCtx, postID)
		if err != nil {
			return err
		}
		return repo.Delete(txCtx, post)
	}))

	_, err = images.FindServable(ctx, upload.ID)
	assert.ErrorIs(t, err, domain.ErrPostImageNotFound, "a deleted post's images stop being served at once")
	_, _, removed := rowState(t, db, upload.ID)
	assert.True(t, removed, "the janitor will reclaim the bytes")
}

func TestLoadAndUpdateSyncImagesInOrder(t *testing.T) {
	db := openPostsTestDB(t)
	images := NewPostImageRepository(db)
	ctx := context.Background()
	author := createTestUser(t, db)
	first := newPendingImage(author)
	require.NoError(t, images.CreatePending(ctx, first, testTTL))
	postID, err := saveNewPostInTx(t, db, author, first.ID, "first")
	require.NoError(t, err)
	second := newPendingImage(author)
	require.NoError(t, images.CreatePending(ctx, second, testTTL))

	repo := NewPostCommandRepository(db, testTTL)
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		txCtx := database.WithTransaction(ctx, tx)
		post, err := repo.Load(txCtx, postID)
		if err != nil {
			return err
		}
		if _, err := post.SetImages([]domain.ImageSlot{{UploadID: second.ID, AltText: "second"}, {ExistingID: first.ID, AltText: "renamed"}}); err != nil {
			return err
		}
		return repo.Save(txCtx, post)
	}))

	loaded, err := repo.Load(ctx, postID)
	require.NoError(t, err)
	require.Len(t, loaded.Images, 2)
	assert.Equal(t, second.ID, loaded.Images[0].ID)
	assert.Equal(t, "second", loaded.Images[0].AltText)
	assert.Equal(t, first.ID, loaded.Images[1].ID)
	assert.Equal(t, "renamed", loaded.Images[1].AltText)
	assert.Equal(t, 2, loaded.Images[1].Position)
}
