package analysis

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestWorkflowRecordsFailureAndKeepsWorkAvailableForRetry(t *testing.T) {
	failures := &recordingFailures{}
	service, err := NewService(fakeClient{err: errors.New("qwen unavailable")}, &recordingRepository{})
	if err != nil {
		t.Fatal(err)
	}
	workflow, err := NewWorkflow(fakeReader{}, service, failures)
	if err != nil {
		t.Fatal(err)
	}

	err = workflow.AnalyzeStored(context.Background(), "work-1", "originals/work-1.jpg", "image/jpeg")
	if err == nil || !strings.Contains(failures.cause, "qwen unavailable") {
		t.Fatalf("error/failure = %v/%q", err, failures.cause)
	}
}

type fakeReader struct{}

func (fakeReader) Open(context.Context, string) (io.ReadCloser, Object, error) {
	return io.NopCloser(strings.NewReader("image")), Object{ContentType: "image/jpeg"}, nil
}

type recordingFailures struct{ cause string }

func (r *recordingFailures) RecordFailure(_ context.Context, _ string, cause error) error {
	r.cause = cause.Error()
	return nil
}
