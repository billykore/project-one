package repository

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testTTL = 24 * time.Hour

func TestCreatePendingEnforcesCapUnderConcurrency(t *testing.T) {
	db := openPostsTestDB(t)
	repo := NewPostImageRepository(db)
	uploader := createTestUser(t, db)
	ctx := context.Background()

	// An expired pending row must not count toward the cap.
	expired := newPendingImage(uploader)
	require.NoError(t, repo.CreatePending(ctx, expired, testTTL))
	ageRow(t, db, expired.ID, 2*testTTL)

	var wg sync.WaitGroup
	results := make(chan error, 25)
	for range 25 {
		wg.Go(func() { results <- repo.CreatePending(ctx, newPendingImage(uploader), testTTL) })
	}
	wg.Wait()
	close(results)

	accepted, limited := 0, 0
	for err := range results {
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, domain.ErrPendingUploadLimit):
			limited++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	assert.Equal(t, domain.MaxPendingUploadsPerUser, accepted)
	assert.Equal(t, 25-domain.MaxPendingUploadsPerUser, limited)
}

func TestDiscardPending(t *testing.T) {
	db := openPostsTestDB(t)
	repo := NewPostImageRepository(db)
	owner, other := createTestUser(t, db), createTestUser(t, db)
	ctx := context.Background()

	pending := newPendingImage(owner)
	require.NoError(t, repo.CreatePending(ctx, pending, testTTL))
	attached := newPendingImage(owner)
	require.NoError(t, repo.CreatePending(ctx, attached, testTTL))
	attachDirectly(t, db, attached.ID, createTestPost(t, db, owner), 1)

	assert.ErrorIs(t, repo.DiscardPending(ctx, other, pending.ID), domain.ErrPostImageNotFound, "another user")
	assert.ErrorIs(t, repo.DiscardPending(ctx, owner, attached.ID), domain.ErrPostImageNotFound, "attached image")
	assert.ErrorIs(t, repo.DiscardPending(ctx, owner, uuid.NewString()), domain.ErrPostImageNotFound, "unknown id")
	assert.ErrorIs(t, repo.DiscardPending(ctx, owner, "not-a-uuid"), domain.ErrPostImageNotFound, "malformed id")

	require.NoError(t, repo.DiscardPending(ctx, owner, pending.ID))
	require.NoError(t, repo.DiscardPending(ctx, owner, pending.ID), "discarding twice is idempotent")
	_, _, removed := rowState(t, db, pending.ID)
	assert.True(t, removed)
}

func TestFindServable(t *testing.T) {
	db := openPostsTestDB(t)
	repo := NewPostImageRepository(db)
	owner := createTestUser(t, db)
	ctx := context.Background()
	post := createTestPost(t, db, owner)
	deletedPost := createTestPost(t, db, owner)
	require.NoError(t, db.Exec(`UPDATE posts SET deleted_at = now() WHERE id = ?`, deletedPost).Error)

	newRow := func() *domain.PostImage {
		image := newPendingImage(owner)
		require.NoError(t, repo.CreatePending(ctx, image, testTTL))
		return image
	}
	servable := newRow()
	attachDirectly(t, db, servable.ID, post, 1)
	pending := newRow()
	expired := newRow()
	ageRow(t, db, expired.ID, 2*testTTL)
	discarded := newRow()
	require.NoError(t, repo.DiscardPending(ctx, owner, discarded.ID))
	removed := newRow()
	attachDirectly(t, db, removed.ID, post, 2)
	require.NoError(t, db.Exec(`UPDATE post_images SET removed_at = now() WHERE public_id = ?`, removed.ID).Error)
	onDeletedPost := newRow()
	attachDirectly(t, db, onDeletedPost.ID, deletedPost, 1)

	got, err := repo.FindServable(ctx, servable.ID)
	require.NoError(t, err)
	assert.Equal(t, post, got.PostID)
	assert.Equal(t, servable.StorageKey, got.StorageKey)

	for name, id := range map[string]string{"pending": pending.ID, "expired": expired.ID, "discarded": discarded.ID, "removed": removed.ID, "deleted post": onDeletedPost.ID, "unknown": uuid.NewString(), "malformed": "x"} {
		_, err := repo.FindServable(ctx, id)
		assert.ErrorIs(t, err, domain.ErrPostImageNotFound, name)
	}
}

func TestClaimCleanupBatch(t *testing.T) {
	db := openPostsTestDB(t)
	repo := NewPostImageRepository(db)
	owner := createTestUser(t, db)
	ctx := context.Background()
	post := createTestPost(t, db, owner)

	fresh := newPendingImage(owner)
	require.NoError(t, repo.CreatePending(ctx, fresh, testTTL))
	attached := newPendingImage(owner)
	require.NoError(t, repo.CreatePending(ctx, attached, testTTL))
	attachDirectly(t, db, attached.ID, post, 1)
	expired := newPendingImage(owner)
	require.NoError(t, repo.CreatePending(ctx, expired, testTTL))
	ageRow(t, db, expired.ID, 2*testTTL)
	discarded := newPendingImage(owner)
	require.NoError(t, repo.CreatePending(ctx, discarded, testTTL))
	require.NoError(t, repo.DiscardPending(ctx, owner, discarded.ID))
	wantCleaned := map[string]bool{expired.ID: true, discarded.ID: true}

	collect := func(seen map[string]bool) func(context.Context, []domain.PostImage) error {
		return func(_ context.Context, images []domain.PostImage) error {
			for _, image := range images {
				seen[image.ID] = true
			}
			return nil
		}
	}

	// A failing callback keeps every claimed row.
	failed := map[string]bool{}
	_, err := repo.ClaimCleanupBatch(ctx, testTTL, 1000, func(ctx context.Context, images []domain.PostImage) error {
		_ = collect(failed)(ctx, images)
		return errors.New("storage down")
	})
	require.Error(t, err)
	for id := range wantCleaned {
		assert.True(t, failed[id], "cleanup predicate must select %s", id)
		exists, _, _ := rowState(t, db, id)
		assert.True(t, exists, "row must survive a failed callback")
	}
	assert.False(t, failed[fresh.ID] || failed[attached.ID], "fresh pending and attached rows are never cleaned")

	// Two concurrent claimers never receive the same row.
	var mu sync.Mutex
	counts := map[string]int{}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			_, err := repo.ClaimCleanupBatch(ctx, testTTL, 1000, func(_ context.Context, images []domain.PostImage) error {
				mu.Lock()
				for _, image := range images {
					counts[image.ID]++
				}
				mu.Unlock()
				time.Sleep(200 * time.Millisecond) // hold the locks while the other claimer runs
				return nil
			})
			mustf(t, err, "claim")
		})
	}
	wg.Wait()
	for id := range wantCleaned {
		assert.Equal(t, 1, counts[id], "row %s claimed exactly once", id)
		exists, _, _ := rowState(t, db, id)
		assert.False(t, exists, "cleaned row must be deleted")
	}
	for _, id := range []string{fresh.ID, attached.ID} {
		exists, _, _ := rowState(t, db, id)
		assert.True(t, exists)
	}
}
