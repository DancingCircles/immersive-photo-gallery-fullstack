package ingestion

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/media"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

// MediaPipelineStore converts one inspected local file into the immutable
// original plus its versioned derivatives. It does not retain paths after the
// caller's workspace is removed.
type MediaPipelineStore struct{ objects storage.ObjectStore }

func NewMediaPipelineStore(objects storage.ObjectStore) (*MediaPipelineStore, error) {
	if objects == nil {
		return nil, fmt.Errorf("ingestion: object store is required")
	}
	return &MediaPipelineStore{objects: objects}, nil
}

func (s *MediaPipelineStore) Store(ctx context.Context, workID string, inspected InspectedMedia) (StoreResult, error) {
	if workID == "" || inspected.TempPath == "" || inspected.SHA256 == "" || inspected.Extension == "" {
		return StoreResult{}, fmt.Errorf("ingestion: incomplete media storage input")
	}
	keys := media.ObjectKeys(workID, inspected.SHA256, inspected.Extension)
	result := StoreResult{Media: ProcessedMedia{
		SHA256: inspected.SHA256, PerceptualHash: inspected.PerceptualHash, Width: inspected.Width,
		Height: inspected.Height, ByteSize: inspected.ByteSize, ProcessingVersion: inspected.ProcessingVersion,
	}}

	original, err := s.uploadFile(ctx, keys.Original, inspected.TempPath, MediaObject{
		Kind: "original", ObjectKey: keys.Original, ContentType: inspected.ContentType, Format: inspected.Extension,
		Width: inspected.Width, Height: inspected.Height, SHA256: inspected.SHA256, PerceptualHash: inspected.PerceptualHash,
		ProcessingVersion: inspected.ProcessingVersion,
	})
	if err != nil {
		return result, err
	}
	result.Media.Objects = append(result.Media.Objects, original)
	result.CreatedObjects = append(result.CreatedObjects, original)

	derivativeDir := filepath.Join(filepath.Dir(inspected.TempPath), "derivatives")
	derivatives, err := media.CreateDerivatives(inspected.TempPath, derivativeDir)
	if err != nil {
		return result, fmt.Errorf("ingestion: create derivatives: %w", err)
	}
	for _, derivative := range derivatives {
		key := keys.Thumbnail
		if derivative.Kind == "display" {
			key = keys.Display
		}
		object, err := s.uploadFile(ctx, key, derivative.Path, MediaObject{
			Kind: derivative.Kind, ObjectKey: key, ContentType: "image/webp", Format: "webp",
			Width: derivative.Width, Height: derivative.Height, ProcessingVersion: inspected.ProcessingVersion,
		})
		if err != nil {
			return result, err
		}
		result.Media.Objects = append(result.Media.Objects, object)
		result.CreatedObjects = append(result.CreatedObjects, object)
	}
	return result, nil
}

func (s *MediaPipelineStore) Delete(ctx context.Context, objects []MediaObject) error {
	var result error
	for _, object := range objects {
		if object.ObjectKey == "" {
			continue
		}
		result = errors.Join(result, s.objects.Delete(ctx, object.ObjectKey))
	}
	return result
}

func (s *MediaPipelineStore) uploadFile(ctx context.Context, key, path string, object MediaObject) (MediaObject, error) {
	file, err := os.Open(path)
	if err != nil {
		return MediaObject{}, fmt.Errorf("ingestion: open %s: %w", object.Kind, err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return MediaObject{}, fmt.Errorf("ingestion: stat %s: %w", object.Kind, err)
	}
	stored, err := s.objects.PutImmutable(ctx, key, file, info.Size(), object.ContentType)
	if err != nil {
		return MediaObject{}, fmt.Errorf("ingestion: store %s: %w", object.Kind, err)
	}
	object.ByteSize = stored.Size
	return object, nil
}
