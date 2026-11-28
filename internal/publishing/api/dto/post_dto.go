package dto

import "time"

// CreatePostRequest creates a post. Content needs at least 10 characters
// unless at least one image is attached; images are listed in display order.
type CreatePostRequest struct {
	Title   string           `json:"title" validate:"required"`
	Content string           `json:"content"`
	Tags    []string         `json:"tags"`
	Images  []PostImageInput `json:"images,omitempty" validate:"max=4,unique=UploadID,dive"`
}

// PostImageInput attaches one pending upload to a new post.
type PostImageInput struct {
	UploadID string `json:"upload_id" validate:"required,uuid"`
	AltText  string `json:"alt_text,omitempty" validate:"max=300"`
}

// PostImageUploadResponse describes an accepted, still-pending upload. It
// deliberately carries no URL: pending uploads are never served.
type PostImageUploadResponse struct {
	UploadID    string    `json:"upload_id"`
	Width       int       `json:"width"`
	Height      int       `json:"height"`
	ContentType string    `json:"content_type"`
	ExpiresAt   time.Time `json:"expires_at"`
}

type CreatePostResponse struct {
	ID      int    `json:"id"`
	Message string `json:"message"`
}

type PostResponse struct {
	ID        int                `json:"id"`
	Message   string             `json:"message,omitempty"`
	Title     string             `json:"title,omitempty"`
	Content   string             `json:"content,omitempty"`
	Tags      []string           `json:"tags,omitempty"`
	Author    string             `json:"author,omitempty"`
	LikeCount int                `json:"like_count"`
	Comments  []*CommentResponse `json:"comments,omitempty"`
	CreatedAt time.Time          `json:"created_at"`
	UpdatedAt time.Time          `json:"updated_at"`
	// Images is omitted for posts without images, keeping their JSON unchanged.
	Images []PostImageResponse `json:"images,omitempty"`
}

// PostImageResponse is one image of a post, in display order.
type PostImageResponse struct {
	ID       string        `json:"id"`
	Position int           `json:"position"`
	Width    int           `json:"width"`
	Height   int           `json:"height"`
	AltText  string        `json:"alt_text,omitempty"`
	URLs     PostImageURLs `json:"urls"`
}

// PostImageURLs are API-relative locations of an image's variants.
type PostImageURLs struct {
	Thumb   string `json:"thumb"`
	Display string `json:"display"`
	Full    string `json:"full"`
}

// UpdatePostRequest edits a post. Empty title or content keeps the current
// value. Omitting images (or sending null) keeps the current images; a list
// replaces them with exactly that ordered list.
type UpdatePostRequest struct {
	Title   string                  `json:"title"`
	Content string                  `json:"content"`
	Images  *[]PostImageUpdateInput `json:"images,omitempty" validate:"omitempty,max=4,dive"`
}

// PostImageUpdateInput is one entry of an edited post's image list: exactly
// one of ID (an image already on the post) or UploadID (a new pending upload).
type PostImageUpdateInput struct {
	ID       string `json:"id,omitempty" validate:"omitempty,uuid"`
	UploadID string `json:"upload_id,omitempty" validate:"omitempty,uuid"`
	AltText  string `json:"alt_text,omitempty" validate:"max=300"`
}
