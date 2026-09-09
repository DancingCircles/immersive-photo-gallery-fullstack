package ingestion

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/media"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

func TestMediaPipelineStoreUploadsOriginalAndVersionedDerivatives(t *testing.T) {
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "source.png")
	writePipelineImage(t, sourcePath)
	inspection, err := media.Inspect(sourcePath)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	objects := &memoryObjectStore{}
	store, err := NewMediaPipelineStore(objects)
	if err != nil {
		t.Fatalf("NewMediaPipelineStore: %v", err)
	}
	result, err := store.Store(context.Background(), "work-1", InspectedMedia{
		TempPath: sourcePath, ContentType: inspection.ContentType, Extension: inspection.Extension,
		SHA256: inspection.SHA256, PerceptualHash: inspection.PerceptualHash, Width: inspection.Width,
		Height: inspection.Height, ByteSize: inspection.ByteSize, ProcessingVersion: "v1",
	})
	if err != nil {
		t.Fatalf("Store: %v", err)
	}

	keys := media.ObjectKeys("work-1", inspection.SHA256, inspection.Extension)
	if len(result.Media.Objects) != 3 || len(result.CreatedObjects) != 3 {
		t.Fatalf("stored objects = %+v, want original, thumbnail and display", result)
	}
	for _, key := range []string{keys.Original, keys.Thumbnail, keys.Display} {
		if _, ok := objects.data[key]; !ok {
			t.Errorf("missing uploaded object %q", key)
		}
	}
	if result.Media.Objects[0].Kind != "original" || result.Media.Objects[0].SHA256 != inspection.SHA256 {
		t.Errorf("original metadata = %+v", result.Media.Objects[0])
	}
	for _, object := range result.Media.Objects[1:] {
		if object.Format != "webp" || object.ContentType != "image/webp" || object.ProcessingVersion != "v1" {
			t.Errorf("derivative metadata = %+v", object)
		}
	}
}

type memoryObjectStore struct{ data map[string][]byte }

func (s *memoryObjectStore) PutImmutable(_ context.Context, key string, body io.Reader, _ int64, _ string) (storage.Object, error) {
	if s.data == nil {
		s.data = map[string][]byte{}
	}
	if _, exists := s.data[key]; exists {
		return storage.Object{}, storage.ErrImmutableObjectExists
	}
	contents, err := io.ReadAll(body)
	if err != nil {
		return storage.Object{}, err
	}
	s.data[key] = contents
	return storage.Object{Key: key, ETag: "test", Size: int64(len(contents))}, nil
}

func (s *memoryObjectStore) Delete(_ context.Context, key string) error {
	delete(s.data, key)
	return nil
}

func writePipelineImage(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for x := 0; x < 640; x++ {
		for y := 0; y < 400; y++ {
			img.Set(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 80, A: 255})
		}
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	if err := os.WriteFile(path, encoded.Bytes(), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
}
