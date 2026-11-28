package domain

import "time"

// TimelinePost is a published post as the social feed sees it. It is this
// context's own read projection of a publishing post and carries only the
// fields the feed renders and paginates on.
type TimelinePost struct {
	ID        int
	Author    string
	Title     string
	Content   string
	Tags      []string
	LikeCount int
	CreatedAt time.Time
	UpdatedAt time.Time
	// Images are the post's images in display order; nil for text-only posts.
	Images []TimelineImage
}

// TimelineImage is a post image as the feed renders it. Paths are the
// API-relative locations published by the publishing context.
type TimelineImage struct {
	ID       string
	Position int
	Width    int
	Height   int
	AltText  string
	Paths    TimelineImagePaths
}

// TimelineImagePaths locate an image's thumb, display, and full variants.
type TimelineImagePaths struct {
	Thumb   string
	Display string
	Full    string
}
