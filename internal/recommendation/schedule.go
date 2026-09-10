package recommendation

import (
	"context"
	"log/slog"
	"time"
)

// Run creates a non-empty Shanghai daily snapshot. Before the first candidate
// arrives it checks again every five minutes; after a snapshot exists, Save is
// immutable and these checks cannot reorder the day's recommendation.
func Run(ctx context.Context, service *Service, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		location = time.FixedZone("CST", 8*60*60)
	}
	for {
		now := time.Now().In(location)
		if err := service.Generate(ctx, now); err != nil && ctx.Err() == nil {
			logger.Error("generate daily recommendations", "error", err)
		}
		next := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 5, 0, location)
		if retryAt := now.Add(5 * time.Minute); retryAt.Before(next) {
			next = retryAt
		}
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
