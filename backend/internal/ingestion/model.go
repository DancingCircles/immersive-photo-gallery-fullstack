// Package ingestion contains source-policy and job-processing rules. The
// records in this file are passed by value across persistence and adapter
// boundaries so callers can treat a processing decision as an immutable
// snapshot.
package ingestion

import (
	"context"
	"time"
)

type JobState string

const (
	Queued    JobState = "queued"
	Claimed   JobState = "claimed"
	Completed JobState = "completed"
	Rejected  JobState = "rejected"
	Failed    JobState = "failed"
)

type SourceRecord struct {
	ID              string
	Provider        string
	ExternalID      string
	Title           string
	Description     string
	SourceURL       string
	MediaURL        string
	CreatorName     string
	CreatorURL      string
	LicenseName     string
	LicenseURL      string
	AttributionText string
	LicenseSnapshot string
	RetrievedAt     time.Time
}

type Job struct {
	ID            string
	SourceID      string
	Source        SourceRecord
	State         JobState
	AttemptCount  int
	NextAttemptAt time.Time
	LeaseOwner    string
	LeaseUntil    time.Time
}

// Rejection is intentionally metadata-only: rejected binary paths and object
// keys cannot cross the repository boundary or enter the audit table.
type Rejection struct {
	JobID        string
	SourceID     string
	State        JobState
	ReasonCode   string
	AttemptCount int
}

// InspectedMedia is transient processing state. TempPath must never cross the
// completion/rejection repository boundary.
type InspectedMedia struct {
	TempPath          string
	ContentType       string
	Extension         string
	SHA256            string
	PerceptualHash    string
	Width             int
	Height            int
	ByteSize          int64
	ProcessingVersion string
}

// ProcessedMedia is persistable media state and deliberately has no temporary
// path. Objects is cloned before crossing service/error boundaries.
type ProcessedMedia struct {
	SHA256            string
	PerceptualHash    string
	Width             int
	Height            int
	ByteSize          int64
	ProcessingVersion string
	Objects           []MediaObject
}

// MediaObject describes one stored original or derivative. Object-store
// behavior stays behind Store; this value only carries persistence metadata.
type MediaObject struct {
	Kind              string
	ObjectKey         string
	ContentType       string
	Format            string
	Width             int
	Height            int
	ByteSize          int64
	SHA256            string
	PerceptualHash    string
	ProcessingVersion string
}

// StoreResult reports both persistable media and exactly the objects newly
// created by this attempt. CreatedObjects remains meaningful with an error.
type StoreResult struct {
	Media          ProcessedMedia
	CreatedObjects []MediaObject
}

// JobResult is the atomic completion payload consumed by persistence.
type JobResult struct {
	Job                     Job
	Source                  SourceRecord
	WorkID                  string
	Media                   ProcessedMedia
	AdmissionScoringPending bool
	CompletedAt             time.Time
}

// JobRepository owns leases and all terminal/retry state persistence. Claim
// atomically transitions queued -> claimed, increments AttemptCount, and
// returns the current 1-based attempt in the configured range 1..MaxAttempts.
type JobRepository interface {
	Claim(context.Context, string, time.Duration) (Job, error)
	Complete(context.Context, JobResult) error
	Reject(context.Context, Rejection) error
	Retry(context.Context, Job, error) error
}
