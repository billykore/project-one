// Package metrics records the publishing context's post-image measurements on
// the shared Prometheus registry. Every label value comes from a closed enum;
// anything else is recorded as "other", so no identity, storage key, or file
// name can ever become a label.
package metrics

import (
	"slices"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
	"github.com/prometheus/client_golang/prometheus"
)

const (
	namespace = "projectone"
	other     = "other"
)

var (
	uploadResults     = []string{string(domain.UploadAccepted), string(domain.UploadRejected), string(domain.UploadFailed)}
	storageOperations = []string{string(domain.StoragePut), string(domain.StorageGet), string(domain.StorageDelete)}
	cleanupKinds      = []string{string(domain.CleanupExpiredUpload), string(domain.CleanupDiscardedUpload), string(domain.CleanupRemovedImage)}
)

// MediaMetrics is the Prometheus implementation of ports.MediaMetrics.
type MediaMetrics struct {
	uploads           *prometheus.CounterVec
	attachRejections  *prometheus.CounterVec
	storageFailures   *prometheus.CounterVec
	cleanupRemoved    *prometheus.CounterVec
	processingSeconds prometheus.Histogram
}

var _ ports.MediaMetrics = (*MediaMetrics)(nil)

// NewMediaMetrics registers the post-image series on reg.
func NewMediaMetrics(reg prometheus.Registerer) *MediaMetrics {
	m := &MediaMetrics{
		uploads: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "post_image_uploads_total",
			Help:      "Post image upload requests grouped by result and bounded reason.",
		}, []string{"result", "reason"}),
		attachRejections: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "post_image_attach_rejections_total",
			Help:      "Post create or update requests refused because of their images, grouped by bounded reason.",
		}, []string{"reason"}),
		storageFailures: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "post_image_storage_failures_total",
			Help:      "Media storage errors other than not-found, grouped by operation.",
		}, []string{"operation"}),
		cleanupRemoved: prometheus.NewCounterVec(prometheus.CounterOpts{
			Namespace: namespace,
			Name:      "post_image_cleanup_removed_total",
			Help:      "Image rows whose stored bytes the media janitor deleted, grouped by kind.",
		}, []string{"kind"}),
		processingSeconds: prometheus.NewHistogram(prometheus.HistogramOpts{
			Namespace: namespace,
			Name:      "post_image_processing_duration_seconds",
			Help:      "Time to validate, decode, orient, resize, and encode one accepted upload.",
			Buckets:   []float64{0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10},
		}),
	}
	reg.MustRegister(m.uploads, m.attachRejections, m.storageFailures, m.cleanupRemoved, m.processingSeconds)
	return m
}

// ObserveUpload counts one upload request.
func (m *MediaMetrics) ObserveUpload(result domain.UploadResult, reason domain.UploadReason) {
	m.uploads.WithLabelValues(bounded(string(result), uploadResults), boundedReason(reason)).Inc()
}

// ObserveAttachRejection counts one create or update refused because of its images.
func (m *MediaMetrics) ObserveAttachRejection(reason domain.AttachRejectionReason) {
	value := other
	if slices.Contains(domain.AttachRejectionReasons, reason) {
		value = string(reason)
	}
	m.attachRejections.WithLabelValues(value).Inc()
}

// ObserveStorageFailure counts one storage error.
func (m *MediaMetrics) ObserveStorageFailure(operation domain.StorageOperation) {
	m.storageFailures.WithLabelValues(bounded(string(operation), storageOperations)).Inc()
}

// ObserveCleanup counts rows whose bytes the janitor deleted.
func (m *MediaMetrics) ObserveCleanup(kind domain.CleanupKind, count int) {
	if count <= 0 {
		return
	}
	m.cleanupRemoved.WithLabelValues(bounded(string(kind), cleanupKinds)).Add(float64(count))
}

// ObserveProcessingDuration records the processing time of one accepted upload.
func (m *MediaMetrics) ObserveProcessingDuration(seconds float64) {
	m.processingSeconds.Observe(seconds)
}

func boundedReason(reason domain.UploadReason) string {
	if slices.Contains(domain.UploadReasons, reason) {
		return string(reason)
	}
	return other
}

func bounded(value string, allowed []string) string {
	if slices.Contains(allowed, value) {
		return value
	}
	return other
}
