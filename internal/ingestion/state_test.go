package ingestion

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"testing"
	"time"
)

func TestLicenseAllowsOnlyApprovedSet(t *testing.T) {
	for _, license := range []string{"Public Domain", "No restrictions", "CC0", "CC BY", "CC BY-SA", "FAL"} {
		t.Run(license, func(t *testing.T) {
			source := validSource()
			source.LicenseName = license
			if err := ValidateLicense(source); err != nil {
				t.Fatalf("ValidateLicense() error = %v", err)
			}
		})
	}

	source := validSource()
	source.LicenseName = "CC BY-NC"
	if err := ValidateLicense(source); !errors.Is(err, ErrLicenseRejected) {
		t.Fatalf("ValidateLicense() error = %v, want ErrLicenseRejected", err)
	}
}

func TestLicenseRejectsMissingSourcePageOrUnknownLicense(t *testing.T) {
	tests := map[string]func(*SourceRecord){
		"source URL":      func(source *SourceRecord) { source.SourceURL = "" },
		"license name":    func(source *SourceRecord) { source.LicenseName = "" },
		"unknown license": func(source *SourceRecord) { source.LicenseName = "all rights reserved" },
	}
	for name, remove := range tests {
		t.Run(name, func(t *testing.T) {
			source := validSource()
			remove(&source)
			if err := ValidateLicense(source); !errors.Is(err, ErrLicenseRejected) {
				t.Fatalf("ValidateLicense() error = %v, want ErrLicenseRejected", err)
			}
		})
	}
}

func TestLicenseAllowsCommonsPublicDomainWithoutSeparateLicenseURLOrCreator(t *testing.T) {
	source := validSource()
	source.LicenseName = "Public Domain"
	source.LicenseURL = ""
	source.CreatorName = ""
	if err := ValidateLicense(source); err != nil {
		t.Fatalf("ValidateLicense() error = %v", err)
	}
}

func TestTransitionAllowsLifecycleSequence(t *testing.T) {
	for _, transition := range [][2]JobState{
		{Queued, Claimed},
		{Claimed, Queued},
		{Claimed, Completed},
		{Claimed, Rejected},
		{Claimed, Failed},
	} {
		if !CanTransition(transition[0], transition[1]) {
			t.Errorf("CanTransition(%q, %q) = false, want true", transition[0], transition[1])
		}
	}
}

func TestTransitionRejectsBackwardAndTerminalTransitions(t *testing.T) {
	for _, transition := range [][2]JobState{
		{Claimed, Claimed},
		{Completed, Queued},
		{Rejected, Claimed},
		{Failed, Queued},
	} {
		if CanTransition(transition[0], transition[1]) {
			t.Errorf("CanTransition(%q, %q) = true, want false", transition[0], transition[1])
		}
	}
}

func TestRetryAllowsOnlyTwoRetriesAfterInitialAttempt(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	policy := mustRetryPolicy(t, 3)
	for attempt := 1; attempt <= 2; attempt++ {
		job, err := ScheduleRetry(Job{State: Claimed, AttemptCount: attempt}, now, policy)
		if err != nil {
			t.Fatalf("ScheduleRetry(attempt %d) error = %v", attempt, err)
		}
		if job.State != Queued || !job.NextAttemptAt.After(now) {
			t.Errorf("ScheduleRetry(attempt %d) = %+v, want queued with future attempt", attempt, job)
		}
	}

	job, err := ScheduleRetry(Job{State: Claimed, AttemptCount: 3}, now, policy)
	if !errors.Is(err, ErrRetryExhausted) {
		t.Fatalf("ScheduleRetry(attempt 3) error = %v, want ErrRetryExhausted", err)
	}
	if job.State != Failed || !job.NextAttemptAt.IsZero() {
		t.Errorf("ScheduleRetry(attempt 3) = %+v, want terminal failed job", job)
	}
}

func TestRetryRejectsUnclaimedAttemptZero(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	job, err := ScheduleRetry(Job{State: Claimed, AttemptCount: 0}, now, mustRetryPolicy(t, 3))
	if !errors.Is(err, ErrInvalidAttempt) {
		t.Fatalf("ScheduleRetry(attempt 0) error = %v, want ErrInvalidAttempt", err)
	}
	if job.State != Failed || !job.NextAttemptAt.IsZero() {
		t.Fatalf("ScheduleRetry(attempt 0) = %+v, want terminal failed snapshot", job)
	}
}

func TestRetryUsesConfiguredMaximumAttempts(t *testing.T) {
	now := time.Date(2026, 9, 8, 12, 0, 0, 0, time.UTC)
	job, err := ScheduleRetry(Job{State: Claimed, AttemptCount: 2}, now, mustRetryPolicy(t, 2))
	if !errors.Is(err, ErrRetryExhausted) {
		t.Fatalf("ScheduleRetry(max attempt 2) error = %v, want ErrRetryExhausted", err)
	}
	if job.State != Failed {
		t.Fatalf("ScheduleRetry(max attempt 2) state = %q, want failed", job.State)
	}
}

func TestRetryClassifiesOnlyTemporaryFailures(t *testing.T) {
	timeout := &url.Error{Op: "Get", URL: "https://example.test/media", Err: &net.DNSError{IsTimeout: true}}
	for name, err := range map[string]error{
		"HTTP timeout":      timeout,
		"download deadline": fmt.Errorf("copy response body: %w", context.DeadlineExceeded),
		"response EOF":      fmt.Errorf("copy response body: %w", io.ErrUnexpectedEOF),
		"HTTP 429":          &HTTPError{StatusCode: 429},
		"HTTP 503":          &HTTPError{StatusCode: 503},
		"provider output":   retryableTestError{},
		"object store":      temporaryTestError{},
	} {
		t.Run(name, func(t *testing.T) {
			if !IsRetryable(err) {
				t.Fatalf("IsRetryable(%v) = false, want true", err)
			}
		})
	}

	for name, err := range map[string]error{
		"cancellation":  context.Canceled,
		"HTTP 404":      &HTTPError{StatusCode: 404},
		"invalid media": ErrInvalidMedia,
		"ordinary":      errors.New("permanent"),
	} {
		t.Run(name, func(t *testing.T) {
			if IsRetryable(err) {
				t.Fatalf("IsRetryable(%v) = true, want false", err)
			}
		})
	}
}

func TestRetryDelayUsesServerRateLimitInstruction(t *testing.T) {
	if got := RetryDelay(&HTTPError{StatusCode: 429, RetryAfter: 45 * time.Second}); got != 45*time.Second {
		t.Fatalf("RetryDelay = %s, want 45s", got)
	}
	if got := RetryDelay(&HTTPError{StatusCode: 429}); got != 0 {
		t.Fatalf("RetryDelay without header = %s, want zero", got)
	}
}

func TestRateLimitPauseUsesServerInstructionOrConservativeDefault(t *testing.T) {
	if got := RateLimitPause(&HTTPError{StatusCode: 429, RetryAfter: 45 * time.Second}); got != 45*time.Second {
		t.Fatalf("RateLimitPause = %s, want 45s", got)
	}
	if got := RateLimitPause(&HTTPError{StatusCode: 429}); got != DefaultRateLimitPause {
		t.Fatalf("RateLimitPause = %s, want default %s", got, DefaultRateLimitPause)
	}
	if got := RateLimitPause(&HTTPError{StatusCode: 503}); got != 0 {
		t.Fatalf("RateLimitPause for 503 = %s, want zero", got)
	}
}

type temporaryTestError struct{}

func (temporaryTestError) Error() string              { return "temporary store error" }
func (temporaryTestError) ObjectStoreTemporary() bool { return true }

type retryableTestError struct{}

func (retryableTestError) Error() string   { return "transient provider output" }
func (retryableTestError) Retryable() bool { return true }

func validSource() SourceRecord {
	return SourceRecord{
		ID:          "source-1",
		Provider:    "wikimedia",
		ExternalID:  "42",
		SourceURL:   "https://commons.example.test/wiki/File:Example.jpg",
		MediaURL:    "https://upload.example.test/example.jpg",
		CreatorName: "Example Creator",
		LicenseName: "CC BY",
		LicenseURL:  "https://creativecommons.org/licenses/by/4.0/",
	}
}

func mustRetryPolicy(t *testing.T, maxAttempts int) RetryPolicy {
	t.Helper()
	policy, err := NewRetryPolicy(maxAttempts)
	if err != nil {
		t.Fatalf("NewRetryPolicy(%d) error = %v", maxAttempts, err)
	}
	return policy
}
