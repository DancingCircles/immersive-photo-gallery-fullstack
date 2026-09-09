// Package media validates source images and creates deterministic metadata.
package media

import (
	"crypto/sha256"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"os"
	"path/filepath"

	"github.com/corona10/goimagehash"
)

const MinDimension = 320

type Inspection struct {
	Width, Height                                  int
	SHA256, PerceptualHash, Extension, ContentType string
	ByteSize                                       int64
}

func Inspect(path string) (Inspection, error) {
	f, err := os.Open(path)
	if err != nil {
		return Inspection{}, fmt.Errorf("media: open: %w", err)
	}
	defer f.Close()
	img, format, err := image.Decode(f)
	if err != nil {
		return Inspection{}, fmt.Errorf("media: decode: %w", err)
	}
	b := img.Bounds()
	if b.Dx() < MinDimension || b.Dy() < MinDimension {
		return Inspection{}, fmt.Errorf("media: dimensions %dx%d below minimum %d", b.Dx(), b.Dy(), MinDimension)
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return Inspection{}, fmt.Errorf("media: read: %w", err)
	}
	hash, err := goimagehash.PerceptionHash(img)
	if err != nil {
		return Inspection{}, fmt.Errorf("media: hash: %w", err)
	}
	return Inspection{Width: b.Dx(), Height: b.Dy(), SHA256: fmt.Sprintf("%x", sha256.Sum256(bytes)), PerceptualHash: fmt.Sprintf("%016x", hash.GetHash()), Extension: extension(format), ContentType: contentType(format), ByteSize: int64(len(bytes))}, nil
}
func extension(format string) string {
	if format == "jpeg" {
		return "jpg"
	}
	return format
}
func contentType(format string) string {
	if format == "jpeg" {
		return "image/jpeg"
	}
	return "image/" + format
}
func ObjectKeys(workID, sha, ext string) Keys {
	return Keys{Original: filepath.ToSlash(filepath.Join("originals", workID, sha+"."+ext)), Thumbnail: filepath.ToSlash(filepath.Join("derivatives", workID, "thumb-480-v1.webp")), Display: filepath.ToSlash(filepath.Join("derivatives", workID, "display-1600-v1.webp"))}
}

type Keys struct{ Original, Thumbnail, Display string }
