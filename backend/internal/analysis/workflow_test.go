package analysis

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestWorkflowReturnsFailureForDurableTaskRetry(t *testing.T) {
	service, err := NewService(fakeClient{err: errors.New("DeepSeek unavailable")}, &recordingRepository{})
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := NewWorkflow(fakeReader{}, service)
	if err != nil {
		t.Fatal(err)
	}

	err = workflow.AnalyzeStored(context.Background(), "work-1", "originals/work-1.jpg", "image/jpeg")
	if err == nil || !strings.Contains(err.Error(), "DeepSeek unavailable") {
		t.Fatalf("error = %v", err)
	}
}

type fakeReader struct{}

func (fakeReader) Open(context.Context, string) (io.ReadCloser, Object, error) {
	return io.NopCloser(strings.NewReader("image")), Object{ContentType: "image/jpeg"}, nil
}
