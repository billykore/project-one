package domain

import (
	"errors"
	"strings"
	"testing"
)

func TestPostMutations(t *testing.T) {
	post := &Post{Title: "old", Content: "old", LikeCount: 0}

	post.Update(" new title ", " new content ")
	post.RemoveLike()
	post.AddLike()

	if post.Title != "new title" || post.Content != "new content" || post.LikeCount != 1 {
		t.Fatalf("unexpected post state: %#v", post)
	}
}

func persistedPost(ids ...string) *Post {
	post := &Post{ID: 9, UserID: 3, Title: "t"}
	images := make([]PostImage, 0, len(ids))
	for i, id := range ids {
		images = append(images, PostImage{ID: id, PostID: 9, UploaderID: 3, Position: i + 1})
	}
	post.RestoreImages(images)
	return post
}

func ids(images []PostImage) string {
	out := make([]string, 0, len(images))
	for _, image := range images {
		out = append(out, image.ID)
	}
	return strings.Join(out, ",")
}

func TestSetImagesDiff(t *testing.T) {
	post := persistedPost("a", "b", "c")
	added, err := post.SetImages([]ImageSlot{{UploadID: "n", AltText: "  new  "}, {ExistingID: "c"}, {ExistingID: "a", AltText: "described"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(added, ",") != "n" {
		t.Fatalf("added = %v", added)
	}
	if got := ids(post.Images); got != "n,c,a" {
		t.Fatalf("order = %s", got)
	}
	for i, image := range post.Images {
		if image.Position != i+1 {
			t.Fatalf("position of %s = %d", image.ID, image.Position)
		}
	}
	if post.Images[0].AltText != "new" || post.Images[2].AltText != "described" {
		t.Fatalf("alt text not normalized/applied: %#v", post.Images)
	}
	if got := strings.Join(post.RemovedImageIDs(), ","); got != "b" {
		t.Fatalf("removed = %s", got)
	}
	if pending := post.PendingAttachments(); len(pending) != 1 || pending[0].ID != "n" || pending[0].UploaderID != 3 {
		t.Fatalf("pending = %#v", pending)
	}
	post.MarkImagesPersisted()
	if len(post.PendingAttachments()) != 0 || len(post.RemovedImageIDs()) != 0 {
		t.Fatal("pending state not cleared")
	}
}

func TestSetImagesRejectsInvalidListsWithoutChanging(t *testing.T) {
	cases := map[string]struct {
		slots []ImageSlot
		want  error
	}{
		"fifth image":         {[]ImageSlot{{UploadID: "1"}, {UploadID: "2"}, {UploadID: "3"}, {UploadID: "4"}, {UploadID: "5"}}, ErrTooManyImages},
		"duplicate upload":    {[]ImageSlot{{UploadID: "1"}, {UploadID: "1"}}, ErrDuplicateImage},
		"duplicate existing":  {[]ImageSlot{{ExistingID: "a"}, {ExistingID: "a"}}, ErrDuplicateImage},
		"unknown existing":    {[]ImageSlot{{ExistingID: "zzz"}}, ErrImageUploadUnavailable},
		"both ids":            {[]ImageSlot{{ExistingID: "a", UploadID: "x"}}, ErrInvalidPost},
		"neither id":          {[]ImageSlot{{AltText: "x"}}, ErrInvalidPost},
		"alt text 301 runes":  {[]ImageSlot{{UploadID: "1", AltText: strings.Repeat("é", 301)}}, ErrAltTextTooLong},
		"alt text 301 ascii ": {[]ImageSlot{{ExistingID: "a", AltText: strings.Repeat("a", 301)}}, ErrAltTextTooLong},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			post := persistedPost("a", "b")
			if _, err := post.SetImages(tc.slots); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if ids(post.Images) != "a,b" || len(post.RemovedImageIDs()) != 0 || len(post.PendingAttachments()) != 0 {
				t.Fatalf("aggregate changed on failure: %#v", post.Images)
			}
		})
	}
}

func TestSetImagesAltTextBoundaries(t *testing.T) {
	post := persistedPost()
	if _, err := post.SetImages([]ImageSlot{{UploadID: "1", AltText: strings.Repeat("é", 300)}, {UploadID: "2", AltText: "   "}}); err != nil {
		t.Fatalf("300 runes should be accepted: %v", err)
	}
	if post.Images[1].AltText != "" {
		t.Fatalf("whitespace-only alt text should be empty, got %q", post.Images[1].AltText)
	}
}

func TestSetImagesReAddingDroppedPendingUploadIsNotRemoved(t *testing.T) {
	post := persistedPost("a")
	if _, err := post.SetImages([]ImageSlot{{ExistingID: "a"}, {UploadID: "n"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := post.SetImages([]ImageSlot{{ExistingID: "a"}}); err != nil {
		t.Fatal(err)
	}
	if len(post.RemovedImageIDs()) != 0 || len(post.PendingAttachments()) != 0 {
		t.Fatalf("dropping an unsaved upload must not mark it removed: removed=%v", post.RemovedImageIDs())
	}
}

func TestValidate(t *testing.T) {
	if err := (&Post{Title: "t", Content: "body"}).Validate(); err != nil {
		t.Fatalf("text post: %v", err)
	}
	if err := (&Post{Title: "t", Images: []PostImage{{ID: "a"}}}).Validate(); err != nil {
		t.Fatalf("image-only post: %v", err)
	}
	if err := (&Post{Title: "t", Content: "  "}).Validate(); !errors.Is(err, ErrPostContentRequired) {
		t.Fatalf("empty post: %v", err)
	}
	if err := (&Post{Content: "body"}).Validate(); !errors.Is(err, ErrInvalidPost) {
		t.Fatalf("no title: %v", err)
	}
}

func TestRemovingLastImageOfImageOnlyPostFailsValidation(t *testing.T) {
	post := persistedPost("a")
	if _, err := post.SetImages([]ImageSlot{}); err != nil {
		t.Fatal(err)
	}
	if err := post.Validate(); !errors.Is(err, ErrPostContentRequired) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseImageVariant(t *testing.T) {
	for _, v := range []string{"thumb", "display", "full"} {
		if _, err := ParseImageVariant(v); err != nil {
			t.Fatalf("%s: %v", v, err)
		}
	}
	if _, err := ParseImageVariant("huge"); !errors.Is(err, ErrPostImageNotFound) {
		t.Fatalf("unknown variant: %v", err)
	}
	image := PostImage{ID: "abc", StorageKey: StorageKeyFor("abc")}
	if image.Path(VariantThumb) != "/media/images/abc/thumb" || image.VariantKey(VariantFull) != "post-images/abc/full" {
		t.Fatalf("paths: %s %s", image.Path(VariantThumb), image.VariantKey(VariantFull))
	}
	if len(image.VariantKeys()) != 3 {
		t.Fatal("expected three variant keys")
	}
}
