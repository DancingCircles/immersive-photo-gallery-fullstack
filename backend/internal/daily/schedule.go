package daily

import (
	"context"
	"log/slog"
	"time"
)

// ReadyHandler creates a daily recommendation after a batch reaches its
// published-work target.
type ReadyHandler func(context.Context, time.Time) error

// Run starts collection at 00:10 Shanghai time and keeps refreshing the
// current batch until it reaches its published target. It then invokes onReady
// once for that day without waiting for or blocking ingestion workers.
func Run(ctx context.Context, curator *Curator, logger *slog.Logger, onReady ReadyHandler) {
	if logger == nil {
		logger = slog.Default()
	}
	zone := time.FixedZone("CST", 8*60*60)
	var collected, recommended string
	for {
		now := time.Now().In(zone)
		day := now.Format("2006-01-02")
		if collected != day && (now.Hour() > 0 || (now.Hour() == 0 && now.Minute() >= 10)) {
			if _, err := curator.Collect(ctx, now); err != nil {
				logger.Error("collect daily Wikimedia batch", "error", err)
			} else {
				collected = day
			}
		}
		if collected == day {
			ready, err := curator.Refresh(ctx, now)
			if err != nil && ctx.Err() == nil {
				logger.Error("refresh daily batch", "error", err)
			} else if !ready {
				if _, err := curator.Refill(ctx, now); err != nil && ctx.Err() == nil {
					logger.Error("refill daily Wikimedia candidates", "error", err)
				}
			} else if ready && recommended != day && onReady != nil {
				if err := onReady(ctx, now); err != nil && ctx.Err() == nil {
					logger.Error("generate daily recommendation", "error", err)
				} else {
					recommended = day
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}
