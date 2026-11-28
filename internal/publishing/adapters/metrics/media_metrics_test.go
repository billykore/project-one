package metrics

import (
	"regexp"
	"testing"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMediaMetricsSeries(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMediaMetrics(reg)

	m.ObserveUpload(domain.UploadAccepted, domain.UploadReasonNone)
	m.ObserveUpload(domain.UploadRejected, domain.UploadReasonTooLarge)
	m.ObserveAttachRejection(domain.AttachTooManyImages)
	m.ObserveStorageFailure(domain.StoragePut)
	m.ObserveCleanup(domain.CleanupExpiredUpload, 3)
	m.ObserveCleanup(domain.CleanupRemovedImage, 0)
	m.ObserveProcessingDuration(0.3)

	assert.Equal(t, 1.0, testutil.ToFloat64(m.uploads.WithLabelValues("accepted", "none")))
	assert.Equal(t, 1.0, testutil.ToFloat64(m.uploads.WithLabelValues("rejected", "too_large")))
	assert.Equal(t, 1.0, testutil.ToFloat64(m.attachRejections.WithLabelValues("too_many_images")))
	assert.Equal(t, 1.0, testutil.ToFloat64(m.storageFailures.WithLabelValues("put")))
	assert.Equal(t, 3.0, testutil.ToFloat64(m.cleanupRemoved.WithLabelValues("expired_upload")))
	assert.Equal(t, 1, testutil.CollectAndCount(m.processingSeconds))

	names := map[string]bool{}
	families, err := reg.Gather()
	require.NoError(t, err)
	for _, family := range families {
		names[family.GetName()] = true
	}
	for _, name := range []string{"projectone_post_image_uploads_total", "projectone_post_image_attach_rejections_total", "projectone_post_image_storage_failures_total", "projectone_post_image_cleanup_removed_total", "projectone_post_image_processing_duration_seconds"} {
		assert.True(t, names[name], "missing %s", name)
	}
}

func TestUnknownLabelValuesBecomeOther(t *testing.T) {
	m := NewMediaMetrics(prometheus.NewRegistry())
	m.ObserveUpload("weird-result", "0b7d4f1e-6a1c-4d0e-9a51-0a6f4f6b2c11")
	m.ObserveAttachRejection("user@example.com")
	m.ObserveStorageFailure("post-images/abc/full")
	m.ObserveCleanup("holiday.jpg", 1)

	assert.Equal(t, 1.0, testutil.ToFloat64(m.uploads.WithLabelValues("other", "other")))
	assert.Equal(t, 1.0, testutil.ToFloat64(m.attachRejections.WithLabelValues("other")))
	assert.Equal(t, 1.0, testutil.ToFloat64(m.storageFailures.WithLabelValues("other")))
	assert.Equal(t, 1.0, testutil.ToFloat64(m.cleanupRemoved.WithLabelValues("other")))
}

// TestLabelsStayBoundedAndIdentityFree drives every enum value plus hostile
// values, then checks the series count and that no label looks like an ID,
// e-mail address, file name, or storage key (FR-032, SC-009).
func TestLabelsStayBoundedAndIdentityFree(t *testing.T) {
	reg := prometheus.NewRegistry()
	m := NewMediaMetrics(reg)
	for _, result := range []domain.UploadResult{domain.UploadAccepted, domain.UploadRejected, domain.UploadFailed, "x"} {
		for _, reason := range append(domain.UploadReasons, "a8f1c2d4-0000-4000-8000-000000000000") {
			m.ObserveUpload(result, reason)
		}
	}
	for _, reason := range append(domain.AttachRejectionReasons, "someone@example.com") {
		m.ObserveAttachRejection(reason)
	}
	for _, op := range []domain.StorageOperation{domain.StoragePut, domain.StorageGet, domain.StorageDelete, "post-images/x/full"} {
		m.ObserveStorageFailure(op)
	}
	for _, kind := range []domain.CleanupKind{domain.CleanupExpiredUpload, domain.CleanupDiscardedUpload, domain.CleanupRemovedImage, "me.png"} {
		m.ObserveCleanup(kind, 1)
	}

	families, err := reg.Gather()
	require.NoError(t, err)
	uuid := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-`)
	series := 0
	for _, family := range families {
		for _, metric := range family.GetMetric() {
			series++
			for _, label := range metric.GetLabel() {
				value := label.GetValue()
				assert.False(t, uuid.MatchString(value), "uuid-like label %q", value)
				assert.NotContains(t, value, "@")
				assert.NotContains(t, value, "/")
				assert.NotContains(t, value, ".")
			}
		}
	}
	// uploads ≤ 4×12, attach ≤ 7, storage ≤ 4, cleanup ≤ 4, histogram 1.
	assert.LessOrEqual(t, series, 4*12+7+4+4+1)
}
