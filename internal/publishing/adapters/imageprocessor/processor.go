package imageprocessor

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/publishing/ports"
	"golang.org/x/image/draw"
	"golang.org/x/image/webp"
)

const jpegQuality = 85

type processor struct {
	slots chan struct{}
}

var _ ports.ImageProcessor = (*processor)(nil)

// New returns a processor that decodes at most concurrency images at once,
// which bounds peak memory (a 50 MP image needs about 200 MB as RGBA).
func New(concurrency int) ports.ImageProcessor {
	if concurrency < 1 {
		concurrency = 1
	}
	return &processor{slots: make(chan struct{}, concurrency)}
}

// Process validates data and produces metadata-free thumb, display, and full
// variants. Cheap checks (format, animation, header dimensions) run before a
// processing slot is taken, so rejected files never allocate pixel buffers.
func (p *processor) Process(ctx context.Context, data []byte) (*ports.ProcessedImage, error) {
	format, err := sniffFormat(data)
	if err != nil {
		return nil, err
	}
	if isAnimated(format, data) {
		return nil, domain.ErrImageAnimated
	}
	cfg, err := decodeConfig(format, data)
	if err != nil {
		return nil, domain.ErrImageUnreadable
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > domain.MaxImagePixels {
		return nil, domain.ErrImageTooManyPixels
	}

	select {
	case p.slots <- struct{}{}:
		defer func() { <-p.slots }()
	case <-ctx.Done():
		return nil, domain.ErrImageProcessingBusy
	}
	if ctx.Err() != nil {
		return nil, domain.ErrImageProcessingBusy
	}

	img, err := decode(format, data)
	if err != nil {
		return nil, domain.ErrImageUnreadable
	}
	outType := outputType(format, img)
	orientation := readOrientation(format, data)

	// Scale before orienting: fitting to a square bound commutes with
	// rotation, and the full-size buffer is far smaller than the original.
	full := applyOrientation(fit(img, domain.VariantFull.MaxEdge()), orientation)
	display := fit(full, domain.VariantDisplay.MaxEdge())
	thumb := fit(display, domain.VariantThumb.MaxEdge())

	variants := make(map[domain.ImageVariant][]byte, 3)
	for variant, rendition := range map[domain.ImageVariant]image.Image{domain.VariantFull: full, domain.VariantDisplay: display, domain.VariantThumb: thumb} {
		encoded, err := encode(outType, rendition)
		if err != nil {
			return nil, fmt.Errorf("encode %s variant: %w", variant, err)
		}
		variants[variant] = encoded
	}
	bounds := full.Bounds()
	return &ports.ProcessedImage{ContentType: outType, Width: bounds.Dx(), Height: bounds.Dy(), Variants: variants}, nil
}

func decodeConfig(format string, data []byte) (image.Config, error) {
	return guarded(func() (image.Config, error) {
		r := bytes.NewReader(data)
		switch format {
		case domain.ContentTypeJPEG:
			return jpeg.DecodeConfig(r)
		case domain.ContentTypePNG:
			return png.DecodeConfig(r)
		default:
			return webp.DecodeConfig(r)
		}
	})
}

func decode(format string, data []byte) (image.Image, error) {
	return guarded(func() (image.Image, error) {
		r := bytes.NewReader(data)
		switch format {
		case domain.ContentTypeJPEG:
			return jpeg.Decode(r)
		case domain.ContentTypePNG:
			return png.Decode(r)
		default:
			return webp.Decode(r)
		}
	})
}

// guarded runs a decoder and turns a panic on hostile input into an error.
func guarded[T any](fn func() (T, error)) (result T, err error) { //nolint:nonamedreturns // recover can only replace the error through a named result.
	defer func() {
		if r := recover(); r != nil {
			var zero T
			result, err = zero, fmt.Errorf("decoder panic: %v", r)
		}
	}()
	return fn()
}

// outputType keeps JPEG as JPEG and PNG as PNG. WebP, which Go cannot encode,
// becomes JPEG when fully opaque and PNG when it has transparency.
func outputType(format string, img image.Image) string {
	switch format {
	case domain.ContentTypeJPEG:
		return domain.ContentTypeJPEG
	case domain.ContentTypePNG:
		return domain.ContentTypePNG
	}
	if opaque, ok := img.(interface{ Opaque() bool }); ok && opaque.Opaque() {
		return domain.ContentTypeJPEG
	}
	return domain.ContentTypePNG
}

// fit scales img down so its longest edge is at most maxEdge. It never
// upscales; an image already within bounds is returned unchanged.
func fit(img image.Image, maxEdge int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return img
	}
	nw, nh := maxEdge, maxEdge
	// Round to nearest so cascaded variants keep the original aspect ratio.
	if w >= h {
		nh = max(1, int((int64(h)*int64(maxEdge)+int64(w)/2)/int64(w)))
	} else {
		nw = max(1, int((int64(w)*int64(maxEdge)+int64(h)/2)/int64(h)))
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

// encode writes img with the standard library encoders, which emit pixels
// only: no EXIF, XMP, ICC, text chunks, or comments.
func encode(contentType string, img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	var err error
	if contentType == domain.ContentTypeJPEG {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: jpegQuality})
	} else {
		err = png.Encode(&buf, img)
	}
	return buf.Bytes(), err
}
