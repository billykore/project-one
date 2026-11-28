package dto

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/billykore/project-one/internal/social/domain"
	"github.com/billykore/project-one/internal/social/ports"
	"github.com/stretchr/testify/require"
)

// The golden file pins the feed JSON of a text-only post as it was before post
// images existed (FR-030, SC-008). It was captured once with UPDATE_GOLDEN=1.
func TestGoldenTextOnlyFeedResponse(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	result := &ports.FeedResult{Posts: []*domain.TimelinePost{{ID: 7, Author: "author", Title: "A title", Content: "Plain text body", Tags: []string{"go"}, LikeCount: 2, CreatedAt: at, UpdatedAt: at}}}
	got, err := json.Marshal(ToFeedResponse(result))
	require.NoError(t, err)
	got = append(got, '\n')

	path := filepath.Join("testdata", "golden", "feed_text_only.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, got, 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, string(want), string(got))
}

func TestFeedResponseIncludesOrderedImages(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	result := &ports.FeedResult{Posts: []*domain.TimelinePost{{ID: 8, Author: "author", Title: "Harbour", CreatedAt: at, UpdatedAt: at, Images: []domain.TimelineImage{
		{ID: "a", Position: 1, Width: 300, Height: 200, AltText: "Boats", Paths: domain.TimelineImagePaths{Thumb: "/media/images/a/thumb", Display: "/media/images/a/display", Full: "/media/images/a/full"}},
		{ID: "b", Position: 2, Width: 10, Height: 20},
	}}}}
	got, err := json.Marshal(ToFeedResponse(result))
	require.NoError(t, err)
	require.Contains(t, string(got), `"images":[{"id":"a","position":1,"width":300,"height":200,"alt_text":"Boats","urls":{"thumb":"/media/images/a/thumb","display":"/media/images/a/display","full":"/media/images/a/full"}},{"id":"b","position":2,"width":10,"height":20,"urls":`)
}
