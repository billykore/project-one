package domain

import (
	"strings"
	"time"
)

// Post is the core domain entity representing a user's post.
type Post struct {
	ID     int
	UserID int
	// Username is an author snapshot used for rendering. Authorization and
	// persistence relationships must use UserID because usernames are mutable.
	Username  string
	Title     string
	Content   string
	Tags      []string
	LikeCount int
	// Images are the post's active images ordered by Position (1..n).
	Images    []PostImage
	CreatedAt time.Time
	UpdatedAt time.Time

	// pendingAttach holds the upload IDs SetImages added since the last
	// persisted state; removedImageIDs holds images it dropped.
	pendingAttach   map[string]bool
	removedImageIDs []string
}

// NewPostInput carries the author's input for a new post.
type NewPostInput struct {
	Title   string
	Content string
	Tags    []string
	Images  []ImageSlot
}

// PostUpdateInput carries an edit. Empty Title or Content keeps the current
// value; a nil Images keeps the current images, a non-nil one is the complete
// desired ordered list.
type PostUpdateInput struct {
	Title   string
	Content string
	Images  *[]ImageSlot
}

// Update applies the editable fields of a post.
func (p *Post) Update(title, content string) {
	if title = strings.TrimSpace(title); title != "" {
		p.Title = title
	}
	if content = strings.TrimSpace(content); content != "" {
		p.Content = content
	}
}

// AddLike updates the aggregate's like-count invariant.
func (p *Post) AddLike() { p.LikeCount++ }

// RemoveLike updates the aggregate's like-count invariant without going negative.
func (p *Post) RemoveLike() {
	if p.LikeCount > 0 {
		p.LikeCount--
	}
}

// RestoreImages sets the persisted image state when a repository loads the
// aggregate. It clears any pending changes.
func (p *Post) RestoreImages(images []PostImage) {
	p.Images = images
	p.pendingAttach = nil
	p.removedImageIDs = nil
}

// SetImages replaces the post's images with the desired ordered list. Images
// absent from the list are removed, existing images are re-described, uploads
// are appended as pending attachments, and positions are renumbered 1..n. The
// aggregate is left unchanged when any invariant fails. It returns the upload
// IDs newly attached by this call.
func (p *Post) SetImages(desired []ImageSlot) ([]string, error) {
	if len(desired) > MaxImagesPerPost {
		return nil, ErrTooManyImages
	}
	current := make(map[string]PostImage, len(p.Images))
	for _, image := range p.Images {
		current[image.ID] = image
	}
	seen := make(map[string]bool, len(desired))
	next := make([]PostImage, 0, len(desired))
	var added []string
	for i, slot := range desired {
		alt := NormalizeAltText(slot.AltText)
		if !ValidAltText(alt) {
			return nil, ErrAltTextTooLong
		}
		existing, upload := strings.TrimSpace(slot.ExistingID), strings.TrimSpace(slot.UploadID)
		if (existing == "") == (upload == "") {
			return nil, ErrInvalidPost
		}
		id := existing + upload
		if seen[id] {
			return nil, ErrDuplicateImage
		}
		seen[id] = true
		if existing != "" {
			image, ok := current[existing]
			if !ok {
				return nil, ErrImageUploadUnavailable
			}
			image.Position, image.AltText = i+1, alt
			next = append(next, image)
			continue
		}
		if image, ok := current[upload]; ok {
			// Already on this post (attached earlier or added by this edit):
			// referencing it as an upload keeps it rather than re-attaching.
			image.Position, image.AltText = i+1, alt
			next = append(next, image)
			continue
		}
		next = append(next, PostImage{ID: upload, UploaderID: p.UserID, PostID: p.ID, Position: i + 1, AltText: alt})
		added = append(added, upload)
	}

	for _, image := range p.Images {
		if seen[image.ID] {
			continue
		}
		if p.pendingAttach[image.ID] {
			delete(p.pendingAttach, image.ID)
			continue
		}
		p.removedImageIDs = append(p.removedImageIDs, image.ID)
	}
	if len(added) > 0 && p.pendingAttach == nil {
		p.pendingAttach = make(map[string]bool, len(added))
	}
	for _, id := range added {
		p.pendingAttach[id] = true
	}
	p.Images = next
	return added, nil
}

// Validate checks the invariants every saved post must satisfy.
func (p *Post) Validate() error {
	if strings.TrimSpace(p.Title) == "" {
		return ErrInvalidPost
	}
	if len(p.Images) > MaxImagesPerPost {
		return ErrTooManyImages
	}
	if strings.TrimSpace(p.Content) == "" && len(p.Images) == 0 {
		return ErrPostContentRequired
	}
	return nil
}

// PendingAttachments returns the images SetImages added that are not yet persisted.
func (p *Post) PendingAttachments() []PostImage {
	if len(p.pendingAttach) == 0 {
		return nil
	}
	pending := make([]PostImage, 0, len(p.pendingAttach))
	for _, image := range p.Images {
		if p.pendingAttach[image.ID] {
			pending = append(pending, image)
		}
	}
	return pending
}

// IsPendingAttachment reports whether the image was added since the last persisted state.
func (p *Post) IsPendingAttachment(id string) bool { return p.pendingAttach[id] }

// RemovedImageIDs returns the persisted images SetImages dropped.
func (p *Post) RemovedImageIDs() []string { return p.removedImageIDs }

// MarkImagesPersisted clears pending changes after a successful save.
func (p *Post) MarkImagesPersisted() {
	for i := range p.Images {
		p.Images[i].PostID = p.ID
	}
	p.pendingAttach = nil
	p.removedImageIDs = nil
}
