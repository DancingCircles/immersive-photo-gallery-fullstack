package media

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestInspectAndCreateDerivatives(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.png")
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 640; x++ {
			img.Set(x, y, color.RGBA{uint8(x), uint8(y), 100, 255})
		}
	}
	f, err := os.Create(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	first, err := Inspect(source)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Inspect(source)
	if err != nil {
		t.Fatal(err)
	}
	if first.SHA256 != second.SHA256 || first.PerceptualHash != second.PerceptualHash {
		t.Fatal("hashes are not deterministic")
	}
	if len(first.PerceptualHash) != 16 {
		t.Fatalf("perceptual hash = %q, want 16 hexadecimal digits", first.PerceptualHash)
	}
	if _, err := strconv.ParseUint(first.PerceptualHash, 16, 64); err != nil {
		t.Fatalf("perceptual hash = %q, want raw hexadecimal: %v", first.PerceptualHash, err)
	}
	items, err := CreateDerivatives(source, filepath.Join(dir, "output"))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Width != 480 || items[1].Width > 1600 {
		t.Fatalf("derivatives=%+v", items)
	}
	for _, item := range items {
		if _, err := os.Stat(item.Path); err != nil {
			t.Fatal(err)
		}
	}
}
func TestInspectRejectsBrokenAndUndersized(t *testing.T) {
	dir := t.TempDir()
	broken := filepath.Join(dir, "broken.jpg")
	os.WriteFile(broken, []byte("no"), 0o600)
	if _, err := Inspect(broken); err == nil {
		t.Fatal("broken image accepted")
	}
	small := filepath.Join(dir, "small.png")
	f, _ := os.Create(small)
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, 100, 100)))
	f.Close()
	if _, err := Inspect(small); err == nil {
		t.Fatal("undersized image accepted")
	}
}
