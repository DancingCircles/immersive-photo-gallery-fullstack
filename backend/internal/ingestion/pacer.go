package ingestion

import (
	"context"
	"sync"
	"time"
)

const (
	defaultDownloadDelay   = 5 * time.Second
	minimumDownloadDelay   = 2 * time.Second
	maximumDownloadDelay   = 30 * time.Second
	successesBeforeSpeedUp = 8
)

// AdaptivePacer spaces source downloads proactively. It slows down after a
// rate limit and only recovers after a run of successful source responses.
// One instance is shared by the worker's downloader, so it remains safe if
// processing concurrency is increased later.
type AdaptivePacer struct {
	mu                     sync.Mutex
	next, cooldownUntil    time.Time
	delay                  time.Duration
	successesSinceSlowdown int
}

func NewAdaptivePacer() *AdaptivePacer {
	return &AdaptivePacer{delay: defaultDownloadDelay}
}

func (p *AdaptivePacer) Wait(ctx context.Context) error {
	if p == nil {
		return nil
	}
	now := time.Now()
	p.mu.Lock()
	ready := p.next
	if p.cooldownUntil.After(ready) {
		ready = p.cooldownUntil
	}
	if ready.Before(now) {
		ready = now
	}
	p.next = ready.Add(p.delay)
	p.mu.Unlock()
	if !ready.After(now) {
		return nil
	}
	timer := time.NewTimer(ready.Sub(now))
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (p *AdaptivePacer) Succeeded() {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.successesSinceSlowdown++
	if p.successesSinceSlowdown < successesBeforeSpeedUp || p.delay <= minimumDownloadDelay {
		return
	}
	p.delay -= time.Second
	if p.delay < minimumDownloadDelay {
		p.delay = minimumDownloadDelay
	}
	p.successesSinceSlowdown = 0
}

func (p *AdaptivePacer) RateLimited(retryAfter time.Duration) {
	if p == nil {
		return
	}
	if retryAfter <= 0 {
		retryAfter = DefaultRateLimitPause
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.successesSinceSlowdown = 0
	p.delay *= 2
	if p.delay > maximumDownloadDelay {
		p.delay = maximumDownloadDelay
	}
	cooldownUntil := time.Now().Add(retryAfter)
	if cooldownUntil.After(p.cooldownUntil) {
		p.cooldownUntil = cooldownUntil
	}
}

func (p *AdaptivePacer) Delay() time.Duration {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.delay
}
