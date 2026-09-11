package enrichment

import (
	"context"
	"errors"
	"log/slog"
	"time"
)

type Handler func(context.Context, Job) error

// Run claims one independent skill job at a time. A failed interpretation
// never re-runs the visual scorer, and vice versa.
func Run(ctx context.Context, repository Repository, owner string, logger *slog.Logger, scoring, interpretation Handler) {
	if logger == nil {
		logger = slog.Default()
	}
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
				_ = repository.Retry(ctx, job, err)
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
