package usecase

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/billykore/project-one/internal/pkg/auth"
	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
	"github.com/billykore/project-one/internal/testkit/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

const imageID = "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11"

type imageFixture struct {
	repo      *mocks.MockPostImageRepository
	storage   *mocks.MockMediaStorage
	processor *mocks.MockImageProcessor
	metrics   *mocks.MockMediaMetrics
	log       *mocks.MockLogger
	uc        *postImageUseCase
}

func newImageFixture(t *testing.T) *imageFixture {
	ctrl := gomock.NewController(t)
	f := &imageFixture{
		repo:      mocks.NewMockPostImageRepository(ctrl),
		storage:   mocks.NewMockMediaStorage(ctrl),
		processor: mocks.NewMockImageProcessor(ctrl),
		metrics:   mocks.NewMockMediaMetrics(ctrl),
		log:       mocks.NewMockLogger(ctrl),
	}
	f.uc = NewPostImageUseCase(f.repo, f.storage, f.processor, f.metrics, f.log, 24*time.Hour).(*postImageUseCase)
	f.uc.newID = func() string { return imageID }
	return f
}

func processed() *ports.ProcessedImage {
	return &ports.ProcessedImage{ContentType: domain.ContentTypeJPEG, Width: 30, Height: 40, Variants: map[domain.ImageVariant][]byte{
		domain.VariantFull: []byte("full"), domain.VariantDisplay: []byte("display"), domain.VariantThumb: []byte("thumb"),
	}}
}

var uploader = &auth.Principal{ID: 7, Username: "author"}

func TestUploadStoresRowBeforeObjects(t *testing.T) {
	f := newImageFixture(t)
	ctx := context.Background()
	created := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)

	f.processor.EXPECT().Process(ctx, []byte("bytes")).Return(processed(), nil)
	insert := f.repo.EXPECT().CreatePending(ctx, gomock.Any(), 24*time.Hour).DoAndReturn(func(_ context.Context, image *domain.PostImage, _ time.Duration) error {
		assert.Equal(t, imageID, image.ID)
		assert.Equal(t, 7, image.UploaderID)
		assert.Equal(t, "post-images/"+imageID, image.StorageKey)
		assert.Equal(t, 30, image.Width)
		assert.Equal(t, 40, image.Height)
		image.CreatedAt = created
		return nil
	})
	previous := insert
	for _, variant := range domain.ImageVariants {
		call := f.storage.EXPECT().Put(ctx, "post-images/"+imageID+"/"+string(variant), gomock.Any(), int64(len(variant)), domain.ContentTypeJPEG).
			DoAndReturn(func(_ context.Context, _ string, body io.Reader, _ int64, _ string) error {
				data, _ := io.ReadAll(body)
				assert.Equal(t, string(variant), string(data))
				return nil
			}).After(previous)
		previous = call
	}
	f.metrics.EXPECT().ObserveProcessingDuration(gomock.Any())
	f.metrics.EXPECT().ObserveUpload(domain.UploadAccepted, domain.UploadReasonNone)

	image, expires, err := f.uc.Upload(ctx, uploader, []byte("bytes"))
	require.NoError(t, err)
	assert.Equal(t, imageID, image.ID)
	assert.Equal(t, created.Add(24*time.Hour), expires)
}

func TestUploadRejectionsAreCountedByReason(t *testing.T) {
	cases := map[error]domain.UploadReason{
		domain.ErrImageUnsupportedFormat: domain.UploadReasonUnsupportedFormat,
		domain.ErrImageAnimated:          domain.UploadReasonAnimated,
		domain.ErrImageTooManyPixels:     domain.UploadReasonTooManyPixels,
		domain.ErrImageUnreadable:        domain.UploadReasonUnreadable,
	}
	for rejection, reason := range cases {
		t.Run(string(reason), func(t *testing.T) {
			f := newImageFixture(t)
			f.processor.EXPECT().Process(gomock.Any(), gomock.Any()).Return(nil, rejection)
			f.metrics.EXPECT().ObserveUpload(domain.UploadRejected, reason)
			_, _, err := f.uc.Upload(context.Background(), uploader, []byte("x"))
			assert.ErrorIs(t, err, rejection)
		})
	}

	t.Run("processing busy counts as failed", func(t *testing.T) {
		f := newImageFixture(t)
		f.processor.EXPECT().Process(gomock.Any(), gomock.Any()).Return(nil, domain.ErrImageProcessingBusy)
		f.metrics.EXPECT().ObserveUpload(domain.UploadFailed, domain.UploadReasonProcessingBusy)
		_, _, err := f.uc.Upload(context.Background(), uploader, []byte("x"))
		assert.ErrorIs(t, err, domain.ErrImageProcessingBusy)
	})
}

func TestUploadPendingCap(t *testing.T) {
	f := newImageFixture(t)
	f.processor.EXPECT().Process(gomock.Any(), gomock.Any()).Return(processed(), nil)
	f.repo.EXPECT().CreatePending(gomock.Any(), gomock.Any(), gomock.Any()).Return(domain.ErrPendingUploadLimit)
	f.metrics.EXPECT().ObserveUpload(domain.UploadRejected, domain.UploadReasonPendingLimit)

	_, _, err := f.uc.Upload(context.Background(), uploader, []byte("x"))
	assert.ErrorIs(t, err, domain.ErrPendingUploadLimit)
}

func TestUploadPutFailureCompensates(t *testing.T) {
	f := newImageFixture(t)
	f.processor.EXPECT().Process(gomock.Any(), gomock.Any()).Return(processed(), nil)
	f.repo.EXPECT().CreatePending(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
	f.storage.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(nil)
	f.storage.EXPECT().Put(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Return(errors.New("dial tcp minio:9000: connection refused"))
	f.metrics.EXPECT().ObserveStorageFailure(domain.StoragePut)
	f.storage.EXPECT().Delete(gomock.Any(), "post-images/"+imageID+"/full", "post-images/"+imageID+"/display", "post-images/"+imageID+"/thumb").Return(nil)
	f.repo.EXPECT().DeletePendingRow(gomock.Any(), imageID).Return(nil)
	f.metrics.EXPECT().ObserveUpload(domain.UploadFailed, domain.UploadReasonStorage)
	f.log.EXPECT().Warn(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, msg string, kv ...any) {
		assertSafeLogFields(t, msg, kv)
	})

	_, _, err := f.uc.Upload(context.Background(), uploader, []byte("x"))
	assert.ErrorIs(t, err, domain.ErrMediaStorageUnavailable)
	assert.NotContains(t, err.Error(), "minio", "raw storage errors must not reach request logs")
}

func TestDiscardDelegatesWithOwner(t *testing.T) {
	f := newImageFixture(t)
	f.repo.EXPECT().DiscardPending(gomock.Any(), 7, imageID).Return(domain.ErrPostImageNotFound)
	assert.ErrorIs(t, f.uc.Discard(context.Background(), uploader, imageID), domain.ErrPostImageNotFound)
}

func TestOpen(t *testing.T) {
	servable := &domain.PostImage{ID: imageID, StorageKey: "post-images/" + imageID, ContentType: domain.ContentTypePNG}

	t.Run("attached image streams", func(t *testing.T) {
		f := newImageFixture(t)
		f.repo.EXPECT().FindServable(gomock.Any(), imageID).Return(servable, nil)
		f.storage.EXPECT().Get(gomock.Any(), "post-images/"+imageID+"/thumb").Return(&ports.StoredObject{Body: io.NopCloser(strings.NewReader("png")), Size: 3}, nil)
		image, object, err := f.uc.Open(context.Background(), imageID, domain.VariantThumb)
		require.NoError(t, err)
		assert.Equal(t, servable, image)
		assert.Equal(t, int64(3), object.Size)
	})
	t.Run("not servable", func(t *testing.T) {
		f := newImageFixture(t)
		f.repo.EXPECT().FindServable(gomock.Any(), imageID).Return(nil, domain.ErrPostImageNotFound)
		_, _, err := f.uc.Open(context.Background(), imageID, domain.VariantFull)
		assert.ErrorIs(t, err, domain.ErrPostImageNotFound)
	})
	t.Run("object missing", func(t *testing.T) {
		f := newImageFixture(t)
		f.repo.EXPECT().FindServable(gomock.Any(), imageID).Return(servable, nil)
		f.storage.EXPECT().Get(gomock.Any(), gomock.Any()).Return(nil, domain.ErrPostImageNotFound)
		_, _, err := f.uc.Open(context.Background(), imageID, domain.VariantFull)
		assert.ErrorIs(t, err, domain.ErrPostImageNotFound)
	})
	t.Run("storage failure", func(t *testing.T) {
		f := newImageFixture(t)
		f.repo.EXPECT().FindServable(gomock.Any(), imageID).Return(servable, nil)
		f.storage.EXPECT().Get(gomock.Any(), gomock.Any()).Return(nil, errors.New("timeout"))
		f.metrics.EXPECT().ObserveStorageFailure(domain.StorageGet)
		f.log.EXPECT().Warn(gomock.Any(), gomock.Any(), gomock.Any()).DoAndReturn(func(_ context.Context, msg string, kv ...any) {
			assertSafeLogFields(t, msg, kv)
		})
		_, _, err := f.uc.Open(context.Background(), imageID, domain.VariantFull)
		assert.ErrorIs(t, err, domain.ErrMediaStorageUnavailable)
	})
}

// assertSafeLogFields enforces FR-032: only bounded keys, no identities,
// image IDs, storage keys, or raw storage errors.
func assertSafeLogFields(t *testing.T, msg string, kv []any) {
	t.Helper()
	allowed := map[string]bool{"result": true, "reason": true, "operation": true, "count": true}
	for i := 0; i+1 < len(kv); i += 2 {
		key, _ := kv[i].(string)
		assert.True(t, allowed[key], "log key %q is not allowed", key)
		value := strings.ToLower(strings.TrimSpace(toString(kv[i+1])))
		assert.NotContains(t, value, imageID)
		assert.NotContains(t, value, "post-images/")
		assert.NotContains(t, value, "minio")
	}
	assert.NotContains(t, msg, imageID)
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if err, ok := v.(error); ok {
		return err.Error()
	}
	return ""
}
