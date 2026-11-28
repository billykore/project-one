package imageprocessor

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"image/png"
	"runtime"
	"testing"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/testkit/imagefixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func process(t *testing.T, data []byte) (*processedResult, error) {
	t.Helper()
	out, err := New(2).Process(context.Background(), data)
	if err != nil {
		return nil, err
	}
	return &processedResult{t: t, ContentType: out.ContentType, Width: out.Width, Height: out.Height, Variants: out.Variants}, nil
}

type processedResult struct {
	t           *testing.T
	ContentType string
	Width       int
	Height      int
	Variants    map[domain.ImageVariant][]byte
}

func (r *processedResult) decode(v domain.ImageVariant) image.Image {
	r.t.Helper()
	var img image.Image
	var err error
	if r.ContentType == domain.ContentTypeJPEG {
		img, err = jpeg.Decode(bytes.NewReader(r.Variants[v]))
	} else {
		img, err = png.Decode(bytes.NewReader(r.Variants[v]))
	}
	require.NoError(r.t, err)
	return img
}

// forbiddenMarkers must never survive processing.
var forbiddenMarkers = []string{"Exif", "eXIf", "http://ns.adobe.com/xap", imagefixtures.CameraMake, imagefixtures.CameraModel, imagefixtures.GPSMarker}

func assertNoMetadata(t *testing.T, r *processedResult) {
	t.Helper()
	require.Len(t, r.Variants, 3)
	for variant, data := range r.Variants {
		for _, marker := range forbiddenMarkers {
			assert.False(t, bytes.Contains(data, []byte(marker)), "%s variant contains %q", variant, marker)
		}
		if r.ContentType == domain.ContentTypeJPEG {
			assert.False(t, bytes.Contains(data, []byte{0xFF, 0xE1}), "%s variant contains an APP1 segment", variant)
		}
	}
}

func TestProcessAcceptsEachFormat(t *testing.T) {
	cases := map[string]struct {
		data []byte
		want string
	}{
		"jpeg":         {imagefixtures.JPEGWithEXIF(40, 20, 1), domain.ContentTypeJPEG},
		"png":          {imagefixtures.PNG(imagefixtures.Marked(40, 20)), domain.ContentTypePNG},
		"opaque webp":  {imagefixtures.OpaqueWebP(), domain.ContentTypeJPEG},
		"alpha webp":   {imagefixtures.AlphaWebP(), domain.ContentTypePNG},
		"webp w/ exif": {imagefixtures.WebPWithEXIF(1), domain.ContentTypeJPEG},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			r, err := process(t, tc.data)
			require.NoError(t, err)
			assert.Equal(t, tc.want, r.ContentType)
			assert.Positive(t, r.Width)
			assert.Positive(t, r.Height)
			assertNoMetadata(t, r)
		})
	}
}

func TestProcessRejections(t *testing.T) {
	jpegBytes := imagefixtures.JPEG(imagefixtures.Marked(64, 64))
	cases := map[string]struct {
		data []byte
		want error
	}{
		"text named like an image": {[]byte("this is not an image, despite the .jpg name"), domain.ErrImageUnsupportedFormat},
		"gif":                      {[]byte("GIF89a\x01\x00\x01\x00\x00\x00\x00;"), domain.ErrImageUnsupportedFormat},
		"empty":                    {nil, domain.ErrImageUnsupportedFormat},
		"apng":                     {imagefixtures.APNG(), domain.ErrImageAnimated},
		"animated webp":            {imagefixtures.AnimatedWebP(), domain.ErrImageAnimated},
		"60 megapixels":            {imagefixtures.HeaderOnlyPNG(10000, 6000), domain.ErrImageTooManyPixels},
		"zero width (malformed)":   {imagefixtures.HeaderOnlyPNG(0, 10), domain.ErrImageUnreadable},
		"header without pixels":    {imagefixtures.HeaderOnlyPNG(100, 100), domain.ErrImageUnreadable},
		"truncated jpeg":           {jpegBytes[:len(jpegBytes)/2], domain.ErrImageUnreadable},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := New(1).Process(context.Background(), tc.data)
			assert.ErrorIs(t, err, tc.want)
		})
	}
}

func TestPixelCapRejectsBeforeAllocatingPixels(t *testing.T) {
	data := imagefixtures.HeaderOnlyPNG(10000, 6000) // 60 MP: ~240 MB if decoded
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := New(1).Process(context.Background(), data)
	runtime.ReadMemStats(&after)
	require.ErrorIs(t, err, domain.ErrImageTooManyPixels)
	assert.Less(t, after.TotalAlloc-before.TotalAlloc, uint64(1<<20), "rejection must not allocate a pixel buffer")
}

// inverse returns the orientation that undoes o (6 and 8 are each other's
// inverse; every other orientation is its own inverse).
func inverse(o int) int {
	switch o {
	case 6:
		return 8
	case 8:
		return 6
	default:
		return o
	}
}

func assertUpright(t *testing.T, img image.Image, w, h int) {
	t.Helper()
	b := img.Bounds()
	require.Equal(t, w, b.Dx(), "width")
	require.Equal(t, h, b.Dy(), "height")
	r, g, bl, _ := img.At(b.Min.X+w/8, b.Min.Y+h/8).RGBA()
	assert.True(t, r>>8 > 180 && g>>8 < 90 && bl>>8 < 90, "top-left should be red, got %d,%d,%d", r>>8, g>>8, bl>>8)
	r, _, bl, _ = img.At(b.Min.X+w-1-w/8, b.Min.Y+h-1-h/8).RGBA()
	assert.True(t, bl>>8 > 180 && r>>8 < 90, "bottom-right should be blue, got r=%d b=%d", r>>8, bl>>8)
}

func TestProcessAppliesEveryOrientation(t *testing.T) {
	upright := imagefixtures.Marked(64, 32)
	for o := 1; o <= 8; o++ {
		stored := applyOrientation(upright, inverse(o))
		t.Run("jpeg orientation "+string(rune('0'+o)), func(t *testing.T) {
			r, err := process(t, imagefixtures.JPEGWithEXIFImage(stored, o))
			require.NoError(t, err)
			assert.Equal(t, 64, r.Width)
			assert.Equal(t, 32, r.Height)
			assertUpright(t, r.decode(domain.VariantFull), 64, 32)
			assertNoMetadata(t, r)
		})
		t.Run("png orientation "+string(rune('0'+o)), func(t *testing.T) {
			r, err := process(t, imagefixtures.PNGWithEXIF(stored, o))
			require.NoError(t, err)
			assertUpright(t, r.decode(domain.VariantFull), 64, 32)
			assertNoMetadata(t, r)
		})
	}
}

func TestProcessOrientsWebP(t *testing.T) {
	plain, err := process(t, imagefixtures.OpaqueWebP())
	require.NoError(t, err)
	rotated, err := process(t, imagefixtures.WebPWithEXIF(6))
	require.NoError(t, err)
	assert.Equal(t, plain.Width, rotated.Height)
	assert.Equal(t, plain.Height, rotated.Width)
	assertNoMetadata(t, rotated)
}

func TestProcessVariantSizes(t *testing.T) {
	r, err := process(t, imagefixtures.PNG(imagefixtures.Marked(5000, 1000)))
	require.NoError(t, err)
	assert.Equal(t, 4096, r.Width)
	assert.Equal(t, 819, r.Height)
	for variant, want := range map[domain.ImageVariant][2]int{domain.VariantFull: {4096, 819}, domain.VariantDisplay: {1280, 256}, domain.VariantThumb: {640, 128}} {
		b := r.decode(variant).Bounds()
		assert.Equal(t, want, [2]int{b.Dx(), b.Dy()}, "variant %s", variant)
	}

	small, err := process(t, imagefixtures.PNG(imagefixtures.Marked(100, 300)))
	require.NoError(t, err)
	for _, variant := range domain.ImageVariants {
		b := small.decode(variant).Bounds()
		assert.Equal(t, [2]int{100, 300}, [2]int{b.Dx(), b.Dy()}, "variant %s must not be upscaled", variant)
	}
}

func TestProcessBusyWhenNoSlotFrees(t *testing.T) {
	p := New(1).(*processor)
	p.slots <- struct{}{} // another upload holds the only slot
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := p.Process(ctx, imagefixtures.PNG(imagefixtures.Marked(8, 8)))
	assert.ErrorIs(t, err, domain.ErrImageProcessingBusy)
}

func TestReadOrientationIgnoresMalformedExif(t *testing.T) {
	assert.Equal(t, 1, readOrientation(domain.ContentTypeJPEG, []byte{0xFF, 0xD8, 0xFF, 0xE1, 0x00, 0x08, 'E', 'x', 'i', 'f', 0, 0}))
	assert.Equal(t, 0, tiffOrientation(nil), "absent orientation")
	assert.Equal(t, 6, readOrientation(domain.ContentTypeJPEG, imagefixtures.JPEGWithEXIF(8, 8, 6)))
	assert.Equal(t, 3, readOrientation(domain.ContentTypePNG, imagefixtures.PNGWithEXIF(imagefixtures.Marked(8, 8), 3)))
	assert.Equal(t, 8, readOrientation(domain.ContentTypeWebP, imagefixtures.WebPWithEXIF(8)))
	assert.Equal(t, 1, readOrientation(domain.ContentTypeJPEG, imagefixtures.JPEGWithEXIF(8, 8, 42)), "out-of-range orientation is ignored")
}

// BenchmarkProcess12MP measures processing a typical 12-megapixel photo-sized
// upload (plan target: p95 within 2 s on the deployment host).
func BenchmarkProcess12MP(b *testing.B) {
	jpegData := imagefixtures.JPEG(imagefixtures.Marked(4000, 3000))
	p := New(1)
	b.ResetTimer()
	for b.Loop() {
		if _, err := p.Process(context.Background(), jpegData); err != nil {
			b.Fatal(err)
		}
	}
}
