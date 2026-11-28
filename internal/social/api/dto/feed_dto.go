package dto

import (
	"time"

	"github.com/billykore/project-one/internal/social/domain"
	"github.com/billykore/project-one/internal/social/ports"
)

// FeedResponse is the envelope for the GET /feeds response.
type FeedResponse struct {
	Data       []PostItem `json:"data"`
	NextCursor string     `json:"next_cursor"`
	HasMore    bool       `json:"has_more"`
}

// PostItem is a feed post without nested comments.
type PostItem struct {
	ID        int       `json:"id"`
	Author    string    `json:"author"`
	Title     string    `json:"title"`
	Content   string    `json:"content"`
	Tags      []string  `json:"tags"`
	LikeCount int       `json:"like_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
	// Images is omitted for posts without images, keeping their JSON unchanged.
	Images []FeedPostImage `json:"images,omitempty"`
}

// FeedPostImage is one image of a feed post, in display order. Its JSON
// shape matches publishing's PostImageResponse.
type FeedPostImage struct {
	ID       string            `json:"id"`
	Position int               `json:"position"`
	Width    int               `json:"width"`
	Height   int               `json:"height"`
	AltText  string            `json:"alt_text,omitempty"`
	URLs     FeedPostImageURLs `json:"urls"`
}

// FeedPostImageURLs are API-relative locations of an image's variants.
type FeedPostImageURLs struct {
	Thumb   string `json:"thumb"`
	Display string `json:"display"`
	Full    string `json:"full"`
}

// ToFeedResponse converts a FeedResult to the API response DTO.
func ToFeedResponse(result *ports.FeedResult) FeedResponse {
	data := make([]PostItem, 0, len(result.Posts))
	for _, p := range result.Posts {
		data = append(data, PostItem{
			ID:        p.ID,
			Author:    p.Author,
			Title:     p.Title,
			Content:   p.Content,
			Tags:      p.Tags,
			LikeCount: p.LikeCount,
			CreatedAt: p.CreatedAt,
			UpdatedAt: p.UpdatedAt,
			Images:    feedImages(p.Images),
		})
	}

	var nextCursor string
	if result.NextCursor != nil {
		nextCursor = result.NextCursor.Encode()
	}

	return FeedResponse{
		Data:       data,
		NextCursor: nextCursor,
		HasMore:    result.HasMore,
	}
}

func feedImages(images []domain.TimelineImage) []FeedPostImage {
	if len(images) == 0 {
		return nil
	}
	out := make([]FeedPostImage, 0, len(images))
	for _, image := range images {
		out = append(out, FeedPostImage{
			ID: image.ID, Position: image.Position, Width: image.Width, Height: image.Height, AltText: image.AltText,
			URLs: FeedPostImageURLs{Thumb: image.Paths.Thumb, Display: image.Paths.Display, Full: image.Paths.Full},
		})
	}
	return out
}
