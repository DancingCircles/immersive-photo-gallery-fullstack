package ingestion

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

var (
	ErrLicenseRejected     = errors.New("ingestion: license rejected")
	ErrInvalidTransition   = errors.New("ingestion: invalid state transition")
	ErrRetryExhausted      = errors.New("ingestion: retry exhausted")
	ErrExactDuplicate      = errors.New("ingestion: exact duplicate")
	ErrPerceptualDuplicate = errors.New("ingestion: perceptual duplicate")
	ErrInvalidMedia        = errors.New("ingestion: invalid media")
	ErrNoJob               = errors.New("ingestion: no claimable job")
	ErrInvalidAttempt      = errors.New("ingestion: invalid attempt count")
	ErrInvalidRetryPolicy  = errors.New("ingestion: invalid retry policy")
	ErrCurationRejected    = errors.New("ingestion: rejected by exhibition curation")
)

const (
	DefaultMaxAttempts    = 3
	DefaultBaseRetryDelay = time.Minute
	DefaultMaxRetryDelay  = 30 * time.Minute
	DefaultRateLimitPause = 5 * time.Minute
)

// RetryPolicy is an immutable, explicitly configured total-attempt policy.
type RetryPolicy struct {
	maxAttempts int
	baseDelay   time.Duration
	maxDelay    time.Duration
}

// NewRetryPolicy constructs the policy from config.IngestionConfig.MaxAttempts.
func NewRetryPolicy(maxAttempts int) (RetryPolicy, error) {
	if maxAttempts < 1 {
		return RetryPolicy{}, ErrInvalidRetryPolicy
	}
	return RetryPolicy{maxAttempts: maxAttempts, baseDelay: DefaultBaseRetryDelay, maxDelay: DefaultMaxRetryDelay}, nil
}

func (p RetryPolicy) MaxAttempts() int { return p.maxAttempts }

func (p RetryPolicy) valid() bool {
	return p.maxAttempts > 0 && p.baseDelay > 0 && p.maxDelay >= p.baseDelay
}

// HTTPError exposes an HTTP response status without binding the domain to one
// downloader implementation.
type HTTPError struct {
	StatusCode int
	RetryAfter time.Duration
	Err        error
}

func (e *HTTPError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("http status %d: %v", e.StatusCode, e.Err)
	}
	return fmt.Sprintf("http status %d", e.StatusCode)
}

func (e *HTTPError) Unwrap() error { return e.Err }

// RetryDelay returns the server-specified pause for a temporary HTTP failure.
func RetryDelay(err error) time.Duration {
	var httpErr *HTTPError
	if errors.As(err, &httpErr) && httpErr.RetryAfter > 0 {
		return httpErr.RetryAfter
	}
	return 0
}

// RateLimitPause is a worker-wide circuit-breaker pause. A source which does
// not send Retry-After still receives a conservative Commons-friendly delay.
func RateLimitPause(err error) time.Duration {
	var httpErr *HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != 429 {
		return 0
	}
	if httpErr.RetryAfter > 0 {
		return httpErr.RetryAfter
	}
	return DefaultRateLimitPause
}

func ValidateLicense(source SourceRecord) error {
	// A Commons file page is the durable attribution record. Public-domain
	// records commonly omit a separate license URL and a few older files omit
	// an author field, so neither is grounds to discard an otherwise traceable
	// freely licensed image.
	if strings.TrimSpace(source.SourceURL) == "" {
		return ErrLicenseRejected
	}
	switch strings.ToLower(strings.TrimSpace(source.LicenseName)) {
	case "public domain", "no restrictions", "cc0", "cc by", "cc by-sa", "fal":
		return nil
	default:
		return ErrLicenseRejected
	}
}

func CanTransition(from, to JobState) bool {
	return (from == Queued && to == Claimed) || (from == Claimed && (to == Completed || to == Rejected || to == Failed || to == Queued))
}

func RetryAt(attempts int, now time.Time, policy RetryPolicy) (time.Time, error) {
	if !policy.valid() {
		return time.Time{}, ErrInvalidRetryPolicy
	}
	if attempts < 1 || attempts > policy.maxAttempts {
		return time.Time{}, ErrInvalidAttempt
	}
	if attempts == policy.maxAttempts {
		return time.Time{}, ErrRetryExhausted
	}
	delay := time.Duration(1<<attempts) * policy.baseDelay
	if delay > policy.maxDelay {
		delay = policy.maxDelay
	}
	return now.Add(delay), nil
}

// ScheduleRetry returns a new job snapshot. The third failed attempt is
// terminal, giving one initial attempt plus at most two retries.
func ScheduleRetry(job Job, now time.Time, policy RetryPolicy) (Job, error) {
	if job.State != Claimed {
		return job, ErrInvalidTransition
	}
	nextAttemptAt, err := RetryAt(job.AttemptCount, now, policy)
	if err != nil {
		if errors.Is(err, ErrRetryExhausted) || errors.Is(err, ErrInvalidAttempt) {
			job.State = Failed
			job.NextAttemptAt = time.Time{}
			job.LeaseOwner = ""
			job.LeaseUntil = time.Time{}
		}
		return job, err
	}
	job.State = Queued
	job.NextAttemptAt = nextAttemptAt
	job.LeaseOwner = ""
	job.LeaseUntil = time.Time{}
	return job, nil
}

// IsRetryable accepts transient transport, HTTP timeout/rate-limit/server
// failures and errors explicitly marked as temporary by an object-store
// adapter. Explicit context cancellation is never retried, while download
// deadlines are retried.
func IsRetryable(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	// A peer can close a response before the body is fully transferred. This is
	// a transient network failure (observed on Commons downloads), rather than a
	// malformed image, so retain the normal bounded retry policy.
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}

	var httpErr *HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode == 429 || httpErr.StatusCode >= 500 && httpErr.StatusCode <= 599
	}

	var statusCode interface{ HTTPStatusCode() int }
	if errors.As(err, &statusCode) {
		status := statusCode.HTTPStatusCode()
		return status == 429 || status >= 500 && status <= 599
	}

	var requestErr *url.Error
	if errors.As(err, &requestErr) && requestErr.Timeout() {
		return true
	}

	var providerTemporary interface{ Retryable() bool }
	if errors.As(err, &providerTemporary) && providerTemporary.Retryable() {
		return true
	}

	var temporary interface{ ObjectStoreTemporary() bool }
	return errors.As(err, &temporary) && temporary.ObjectStoreTemporary()
}
