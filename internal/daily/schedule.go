package daily

import (
	"context"
	"log/slog"
	"time"
)

// Run starts collection at 00:10 Shanghai time and keeps refreshing the
// current batch so the recommendation service sees it only after its configured target is
// fully enriched and published.
func Run(ctx context.Context, curator *Curator, logger *slog.Logger) {
	if logger == nil {
		logger = slog.Default()
	}
	zone := time.FixedZone("CST", 8*60*60)
	var collected string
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
			if _, err := curator.Refresh(ctx, now); err != nil && ctx.Err() == nil {
				logger.Error("refresh daily batch", "error", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Minute):
		}
	}
}
