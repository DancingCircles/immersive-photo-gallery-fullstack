package analysis

import (
	"context"
	"fmt"
	"io"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

type Object = storage.Object
type Reader interface {
	Open(context.Context, string) (io.ReadCloser, storage.Object, error)
}

// Workflow reads the original after ingestion. Its caller can keep the image
// even when DeepSeek is unavailable because failures are persisted separately.
type Workflow struct {
	reader  Reader
	service *Service
}

func NewWorkflow(reader Reader, service *Service) (*Workflow, error) {
	if reader == nil || service == nil {
		return nil, fmt.Errorf("analysis: workflow dependencies are required")
	}
	return &Workflow{reader: reader, service: service}, nil
}

// LoadStored reads the immutable original so any post-ingestion skill can
// inspect the same pixels that were accepted and scored.
func (w *Workflow) LoadStored(ctx context.Context, objectKey, contentType string) (Image, error) {
	body, object, err := w.reader.Open(ctx, objectKey)
	if err != nil {
		return Image{}, err
	}
	defer body.Close()
	bytes, err := io.ReadAll(body)
	if err != nil {
		return Image{}, err
	}
	if contentType == "" {
		contentType = object.ContentType
	}
	if len(bytes) == 0 || contentType == "" {
		return Image{}, ErrInvalidResult
	}
	return Image{Bytes: bytes, ContentType: contentType}, nil
}

func (w *Workflow) AnalyzeStored(ctx context.Context, workID, objectKey, contentType string) error {
	image, err := w.LoadStored(ctx, objectKey, contentType)
	if err == nil {
		_, err = w.service.Analyze(ctx, workID, image)
	}
	return err
}
