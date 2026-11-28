package handler

import (
	"github.com/billykore/project-one/internal/publishing/api/dto"
	"github.com/billykore/project-one/internal/publishing/domain"
)

// toPostImageResponses maps a post's images; it returns nil for a post
// without images so the images key is omitted from its JSON.
func toPostImageResponses(images []domain.PostImage) []dto.PostImageResponse {
	if len(images) == 0 {
		return nil
	}
	out := make([]dto.PostImageResponse, 0, len(images))
	for _, image := range images {
		out = append(out, dto.PostImageResponse{
			ID:       image.ID,
			Position: image.Position,
			Width:    image.Width,
			Height:   image.Height,
			AltText:  image.AltText,
			URLs: dto.PostImageURLs{
				Thumb:   image.Path(domain.VariantThumb),
				Display: image.Path(domain.VariantDisplay),
				Full:    image.Path(domain.VariantFull),
			},
		})
	}
	return out
}
