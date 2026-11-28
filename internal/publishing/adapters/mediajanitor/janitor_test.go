package mediajanitor

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/testkit/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type fixture struct {
	repo    *mocks.MockPostImageRepository
	storage *mocks.MockMediaStorage
	metrics *mocks.MockMediaMetrics
	log     *mocks.MockLogger
}

func newFixture(t *testing.T) *fixture {
	ctrl := gomock.NewController(t)
	return &fixture{repo: mocks.NewMockPostImageRepository(ctrl), storage: mocks.NewMockMediaStorage(ctrl), metrics: mocks.NewMockMediaMetrics(ctrl), log: mocks.NewMockLogger(ctrl)}
}

func image(id string, postID int, removed bool) domain.PostImage {
	img := domain.PostImage{ID: id, PostID: postID, StorageKey: domain.StorageKeyFor(id)}
	if removed {
		now := time.Now()
		img.RemovedAt = &now
	}
	return img
}

// claimWith simulates the repository: it hands images to the callback and
// reports them claimed only when the callback succeeds (rows deleted).
func claimWith(images []domain.PostImage) func(context.Context, time.Duration, int, func(context.Context, []domain.PostImage) error) (int, error) {
	return func(ctx context.Context, _ time.Duration, _ int, fn func(context.Context, []domain.PostImage) error) (int, error) {
		if err := fn(ctx, images); err != nil {
			return 0, err
		}
		return len(images), nil
	}
}

func TestCleanupDeletesObjectsThenRows(t *testing.T) {
	f := newFixture(t)
	batch := []domain.PostImage{image("expired", 0, false), image("discarded", 0, true), image("removed", 9, true)}
	f.repo.EXPECT().ClaimCleanupBatch(gomock.Any(), 2*time.Hour, 100, gomock.Any()).DoAndReturn(claimWith(batch))
	f.storage.EXPECT().Delete(gomock.Any(),
		"post-images/expired/full", "post-images/expired/display", "post-images/expired/thumb",
		"post-images/discarded/full", "post-images/discarded/display", "post-images/discarded/thumb",
		"post-images/removed/full", "post-images/removed/display", "post-images/removed/thumb",
	).Return(nil)
	f.metrics.EXPECT().ObserveCleanup(domain.CleanupExpiredUpload, 1)
	f.metrics.EXPECT().ObserveCleanup(domain.CleanupDiscardedUpload, 1)
	f.metrics.EXPECT().ObserveCleanup(domain.CleanupRemovedImage, 1)

	removed, err := NewMediaJanitor(f.repo, f.storage, f.metrics, f.log, WithUnattachedTTL(2*time.Hour)).CleanupOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 3, removed)
}

func TestStorageFailureKeepsRows(t *testing.T) {
	f := newFixture(t)
	f.repo.EXPECT().ClaimCleanupBatch(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(claimWith([]domain.PostImage{image("a", 0, false)}))
	f.storage.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(errors.New("minio down"))
	f.metrics.EXPECT().ObserveStorageFailure(domain.StorageDelete)

	removed, err := NewMediaJanitor(f.repo, f.storage, f.metrics, f.log).CleanupOnce(context.Background())
	assert.Error(t, err)
	assert.Zero(t, removed, "rows stay for the next run when storage fails")
}

func TestBatchesContinueUntilShort(t *testing.T) {
	f := newFixture(t)
	full := []domain.PostImage{image("a", 0, false), image("b", 0, false)}
	short := []domain.PostImage{image("c", 0, false)}
	gomock.InOrder(
		f.repo.EXPECT().ClaimCleanupBatch(gomock.Any(), gomock.Any(), 2, gomock.Any()).DoAndReturn(claimWith(full)),
		f.repo.EXPECT().ClaimCleanupBatch(gomock.Any(), gomock.Any(), 2, gomock.Any()).DoAndReturn(claimWith(short)),
	)
	f.storage.EXPECT().Delete(gomock.Any(), gomock.Any()).Return(nil).Times(2)
	f.metrics.EXPECT().ObserveCleanup(domain.CleanupExpiredUpload, gomock.Any()).Times(2)

	removed, err := NewMediaJanitor(f.repo, f.storage, f.metrics, f.log, WithBatchSize(2)).CleanupOnce(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 3, removed)
}

func TestStartStopsWhenContextIsCancelled(t *testing.T) {
	f := newFixture(t)
	ran := make(chan struct{}, 10)
	f.repo.EXPECT().ClaimCleanupBatch(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(
		func(context.Context, time.Duration, int, func(context.Context, []domain.PostImage) error) (int, error) {
			ran <- struct{}{}
			return 0, nil
		}).MinTimes(1)
	ctx, cancel := context.WithCancel(context.Background())
	NewMediaJanitor(f.repo, f.storage, f.metrics, f.log, WithEvery(time.Hour)).Start(ctx)
	select {
	case <-ran:
	case <-time.After(2 * time.Second):
		t.Fatal("janitor did not run on start")
	}
	cancel()
	time.Sleep(20 * time.Millisecond) // the goroutine returns; no further calls are expected
}

func TestOptionsIgnoreNonPositiveValues(t *testing.T) {
	j := NewMediaJanitor(nil, nil, nil, nil, WithEvery(0), WithUnattachedTTL(-1), WithBatchSize(0))
	assert.Equal(t, DefaultEvery, j.every)
	assert.Equal(t, DefaultUnattachedTTL, j.ttl)
	assert.Equal(t, DefaultBatchSize, j.batchSize)
}
