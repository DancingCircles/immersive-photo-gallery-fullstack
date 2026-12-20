package media

import (
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"

	"github.com/gen2brain/webp"
	"github.com/nfnt/resize"
)

type Derivative struct {
	Path          string
	Width, Height int
	Kind          string
}

func CreateDerivatives(sourcePath, outputDir string) ([]Derivative, error) {
	f, err := os.Open(sourcePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("media: decode derivative: %w", err)
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return nil, err
	}
	thumb := resize.Resize(480, 0, img, resize.Lanczos3)
	display := resize.Resize(1600, 0, img, resize.Lanczos3)
	if img.Bounds().Dx() <= 1600 {
		display = img
	}
	items := []struct {
		name, kind string
		img        image.Image
	}{{"thumb-480-v1.webp", "thumbnail", thumb}, {"display-1600-v1.webp", "display", display}}
	out := make([]Derivative, 0, 2)
	for _, item := range items {
		path := filepath.Join(outputDir, item.name)
		w, err := os.Create(path)
		if err != nil {
			return nil, err
		}
		err = webp.Encode(w, item.img, webp.Options{Quality: 85, Method: 4})
		closeErr := w.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		b := item.img.Bounds()
		out = append(out, Derivative{Path: path, Width: b.Dx(), Height: b.Dy(), Kind: item.kind})
	}
	return out, nil
}

// CreateCurationPreview creates a bounded WebP for visual screening. The
// original is still retained unchanged only after the image passes curation.
func CreateCurationPreview(sourcePath, outputDir string) (string, error) {
	f, err := os.Open(sourcePath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return "", fmt.Errorf("media: decode curation preview: %w", err)
	}
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return "", err
	}
	preview := resize.Thumbnail(1280, 1280, img, resize.Lanczos3)
	path := filepath.Join(outputDir, "curation-preview.webp")
	w, err := os.Create(path)
	if err != nil {
		return "", err
	}
	err = webp.Encode(w, preview, webp.Options{Quality: 82, Method: 4})
	closeErr := w.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return path, nil
}
