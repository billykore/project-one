package imageprocessor

import (
	"context"
	"testing"

	"github.com/billykore/project-one/internal/publishing/domain"
	"github.com/billykore/project-one/internal/testkit/imagefixtures"
)

func seedCorpus(f *testing.F) {
	f.Add(imagefixtures.JPEGWithEXIF(16, 8, 6))
	f.Add(imagefixtures.PNGWithEXIF(imagefixtures.Marked(8, 8), 3))
	f.Add(imagefixtures.WebPWithEXIF(8))
	f.Add(imagefixtures.AlphaWebP())
	f.Add(imagefixtures.APNG())
	f.Add(imagefixtures.AnimatedWebP())
	f.Add(imagefixtures.HeaderOnlyPNG(10, 10))
	f.Add(imagefixtures.TIFF(6))
}

// FuzzOrientation checks that the EXIF and container parsers never panic and
// always report a valid orientation.
func FuzzOrientation(f *testing.F) {
	seedCorpus(f)
	f.Fuzz(func(t *testing.T, data []byte) {
		for _, format := range []string{domain.ContentTypeJPEG, domain.ContentTypePNG, domain.ContentTypeWebP} {
			if o := readOrientation(format, data); o < 1 || o > 8 {
				t.Fatalf("orientation %d out of range", o)
			}
		}
		if o := tiffOrientation(data); o < 0 {
			t.Fatalf("negative orientation %d", o)
		}
	})
}

// FuzzProcess checks that hostile input yields an error or a valid result,
// never a panic. Inputs over 64 KiB are skipped to keep runs fast.
func FuzzProcess(f *testing.F) {
	seedCorpus(f)
	p := New(1)
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 64<<10 {
			t.Skip()
		}
		out, err := p.Process(context.Background(), data)
		if err != nil {
			return
		}
		if out.Width <= 0 || out.Height <= 0 || len(out.Variants) != 3 {
			t.Fatalf("invalid result: %dx%d, %d variants", out.Width, out.Height, len(out.Variants))
		}
	})
}
