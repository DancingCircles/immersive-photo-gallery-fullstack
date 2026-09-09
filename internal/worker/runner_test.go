package worker

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
)

func TestRunReturnsContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	err := Run(ctx, slog.Default())

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}
}

func TestRunnerClaimsAndProcessesAJob(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	repository := &runnerRepository{jobs: []ingestion.Job{{ID: "job-1", State: ingestion.Claimed, AttemptCount: 1}}}
	processor := &runnerProcessor{processed: make(chan ingestion.Job, 1)}
	runner := NewRunner(repository, processor, 1, slog.Default())

	done := make(chan error, 1)
	go func() { done <- runner.Run(ctx) }()
	select {
	case job := <-processor.processed:
		if job.ID != "job-1" {
			t.Fatalf("processed job = %+v", job)
		}
	case <-time.After(time.Second):
		t.Fatal("runner did not process the claimed job")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context cancellation", err)
	}
}

type runnerRepository struct{ jobs []ingestion.Job }

func (r *runnerRepository) Claim(_ context.Context, _ string, _ time.Duration) (ingestion.Job, error) {
	if len(r.jobs) == 0 {
		return ingestion.Job{}, ingestion.ErrNoJob
	}
	job := r.jobs[0]
	r.jobs = r.jobs[1:]
	return job, nil
}
func (r *runnerRepository) Complete(context.Context, ingestion.JobResult) error { return nil }
func (r *runnerRepository) Reject(context.Context, ingestion.Rejection) error   { return nil }
func (r *runnerRepository) Retry(context.Context, ingestion.Job, error) error   { return nil }

type runnerProcessor struct{ processed chan ingestion.Job }

func (p *runnerProcessor) Process(_ context.Context, job ingestion.Job) error {
	p.processed <- job
	return nil
}
