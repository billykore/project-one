//go:build ignore

// generate writes the synthetic post-image fixtures to a directory, for API
// collections and manual checks. Go tests build the same fixtures in memory
// through internal/testkit/imagefixtures, so nothing here is needed to run them.
//
//	go run ./internal/publishing/adapters/imageprocessor/testdata/generate.go -out test/api/fixtures/images
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"github.com/billykore/project-one/internal/testkit/imagefixtures"
)

func main() {
	out := flag.String("out", "test/api/fixtures/images", "output directory")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	files := map[string][]byte{
		// Synthetic GPS/camera EXIF with Orientation=6; must come back upright and clean.
		"gps-orientation6.jpg": imagefixtures.JPEGWithEXIF(160, 90, 6),
		"plain.png":            imagefixtures.PNG(imagefixtures.Marked(120, 80)),
		"opaque.webp":          imagefixtures.OpaqueWebP(),
		"animated.png":         imagefixtures.APNG(),
		"animated.webp":        imagefixtures.AnimatedWebP(),
		// Claims 10000×6000 (60 MP) in its header; rejected before decoding.
		"header-only-60mp.png": imagefixtures.HeaderOnlyPNG(10000, 6000),
		// Plain text with an image extension; rejected by content sniffing.
		"not-an-image.jpg": []byte("This file is text, not a JPEG.\n"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(*out, name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}
