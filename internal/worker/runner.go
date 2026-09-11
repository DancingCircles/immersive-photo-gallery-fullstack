// Package worker hosts asynchronous pipeline processing.
package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
)

// Run owns the worker lifecycle. Job consumers are added with the ingestion pipeline.
func Run(ctx context.Context, logger *slog.Logger) error {
	logger.Info("worker started")
	<-ctx.Done()
	logger.Info("worker stopped", "reason", ctx.Err())
	return ctx.Err()
}

// Processor is the job-execution boundary used by the runner.
type Processor interface {
	Process(context.Context, ingestion.Job) error
}

// Runner claims leased jobs and processes them with bounded concurrency.
type Runner struct {
	repository  ingestion.JobRepository
	processor   Processor
	concurrency int
	logger      *slog.Logger
	owner       string
	lease       time.Duration
	poll        time.Duration
	jobDelay    time.Duration
}

func NewRunner(repository ingestion.JobRepository, processor Processor, concurrency int, logger *slog.Logger) *Runner {
	if concurrency < 1 {
		concurrency = 1
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Runner{
		repository: repository, processor: processor, concurrency: concurrency, logger: logger,
		owner: fmt.Sprintf("worker-%d", os.Getpid()), lease: time.Minute, poll: 250 * time.Millisecond, jobDelay: 250 * time.Millisecond,
	}
}

func (r *Runner) Run(ctx context.Context) error {
	if r.repository == nil || r.processor == nil {
		return fmt.Errorf("worker: repository and processor are required")
	}
	var workers sync.WaitGroup
	for index := 0; index < r.concurrency; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			r.consume(ctx, fmt.Sprintf("%s-%d", r.owner, index+1))
		}(index)
	}
	<-ctx.Done()
	workers.Wait()
	return ctx.Err()
}

func (r *Runner) consume(ctx context.Context, owner string) {
	for {
		if err := ctx.Err(); err != nil {
			return
		}
		job, err := r.repository.Claim(ctx, owner, r.lease)
		if errorsIsNoJob(err) {
			if !wait(ctx, r.poll) {
				return
			}
			continue
		}
		if err != nil {
			r.logger.Error("worker claim failed", "error", err)
			if !wait(ctx, r.poll) {
				return
			}
			continue
		}
		if err := r.processor.Process(ctx, job); err != nil && ctx.Err() == nil {
			r.logger.Warn("worker job failed", "job_id", job.ID, "error", err)
			if pause := ingestion.RateLimitPause(err); pause > 0 {
				r.logger.Warn("worker cooling down after source rate limit", "pause", pause)
				if !wait(ctx, pause) {
					return
				}
				continue
			}
		}
		if !wait(ctx, r.jobDelay) {
			return
		}
	}
}

func errorsIsNoJob(err error) bool { return errors.Is(err, ingestion.ErrNoJob) }

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
