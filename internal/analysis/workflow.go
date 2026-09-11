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
type FailureRepository interface {
	RecordFailure(context.Context, string, error) error
}

type StoredWork struct{ WorkID, ObjectKey, ContentType string }
type PendingRepository interface {
	Pending(context.Context, int) ([]StoredWork, error)
}

// Workflow reads the original after ingestion. Its caller can keep the image
// even when DeepSeek is unavailable because failures are persisted separately.
type Workflow struct {
	reader   Reader
	service  *Service
	failures FailureRepository
}

func NewWorkflow(reader Reader, service *Service, failures FailureRepository) (*Workflow, error) {
	if reader == nil || service == nil || failures == nil {
		return nil, fmt.Errorf("analysis: workflow dependencies are required")
	}
	return &Workflow{reader: reader, service: service, failures: failures}, nil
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
	if err == nil {
		return nil
	}
	if recordErr := w.failures.RecordFailure(ctx, workID, err); recordErr != nil {
		return fmt.Errorf("analysis: %w; record failure: %v", err, recordErr)
	}
	return err
}

// RetryPending makes a bounded pass over old failures. It is intentionally a
// small periodic scan rather than another durable worker queue.
func (w *Workflow) RetryPending(ctx context.Context, repository PendingRepository, limit int) error {
	items, err := repository.Pending(ctx, limit)
	if err != nil {
		return err
	}
	for _, item := range items {
		_ = w.AnalyzeStored(ctx, item.WorkID, item.ObjectKey, item.ContentType)
	}
	return nil
}
