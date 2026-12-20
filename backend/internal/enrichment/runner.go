package enrichment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

type Handler func(context.Context, Job) error

const defaultConcurrency = 2

// Run claims independent skill jobs with a small bounded concurrency. A failed
// interpretation never re-runs the visual scorer, and vice versa.
func Run(ctx context.Context, repository Repository, owner string, logger *slog.Logger, scoring, interpretation Handler) {
	if logger == nil {
		logger = slog.Default()
	}
	var workers sync.WaitGroup
	for index := 0; index < defaultConcurrency; index++ {
		workers.Add(1)
		go func(index int) {
			defer workers.Done()
			consume(ctx, repository, fmt.Sprintf("%s-%d", owner, index+1), logger, scoring, interpretation)
		}(index)
	}
	workers.Wait()
}

func consume(ctx context.Context, repository Repository, owner string, logger *slog.Logger, scoring, interpretation Handler) {
	for {
		job, err := repository.Claim(ctx, owner, 2*time.Minute)
		if err == nil {
			var handle Handler
			switch job.Skill {
			case AestheticScoring:
				handle = scoring
			case AIInterpretation:
				handle = interpretation
			default:
				err = errors.New("unknown enrichment skill")
			}
			if err == nil && handle != nil {
				err = handle(ctx, job)
			}
			if err == nil {
				err = repository.Succeeded(ctx, job)
			}
			if err != nil && ctx.Err() == nil {
				logger.Warn("enrichment job failed", "skill", job.Skill, "work", job.WorkID, "error", err)
				if retryErr := repository.Retry(ctx, job, err); retryErr != nil && ctx.Err() == nil {
					logger.Error("schedule enrichment retry", "skill", job.Skill, "work", job.WorkID, "error", retryErr)
				}
			}
			continue
		}
		if !errors.Is(err, ErrNoJob) && ctx.Err() == nil {
			logger.Error("claim enrichment job", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
}
