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

func (w *Workflow) AnalyzeStored(ctx context.Context, workID, objectKey, contentType string) error {
	body, object, err := w.reader.Open(ctx, objectKey)
	if err == nil {
		defer body.Close()
		bytes, readErr := io.ReadAll(body)
		if readErr != nil {
			err = readErr
		} else {
			if contentType == "" {
				contentType = object.ContentType
			}
			_, err = w.service.Analyze(ctx, workID, Image{Bytes: bytes, ContentType: contentType})
		}
	}
	return err
}
