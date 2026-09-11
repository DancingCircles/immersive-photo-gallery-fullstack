package ingestion

import (
	"testing"
	"time"
)

func TestAdaptivePacerSlowsDownAfterRateLimitAndRecoversGradually(t *testing.T) {
	pacer := NewAdaptivePacer()
	if got := pacer.Delay(); got != 5*time.Second {
		t.Fatalf("initial delay = %s, want 5s", got)
	}
	pacer.RateLimited(time.Minute)
	if got := pacer.Delay(); got != 10*time.Second {
		t.Fatalf("rate-limited delay = %s, want 10s", got)
	}
	for range 8 {
		pacer.Succeeded()
	}
	if got := pacer.Delay(); got != 9*time.Second {
		t.Fatalf("recovered delay = %s, want 9s", got)
	}
}
