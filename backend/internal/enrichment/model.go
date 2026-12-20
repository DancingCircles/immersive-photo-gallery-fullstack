// Package enrichment owns independent, durable post-ingestion skills.
package enrichment

import (
	"context"
	"errors"
	"time"
)

const (
	AestheticScoring = "aesthetic-scoring"
	AIInterpretation = "ai-interpretation"
)

var ErrNoJob = errors.New("enrichment: no job")

type Job struct {
	WorkID, Skill, ObjectKey, ContentType, Title, Description string
	AttemptCount                                              int
	NextAttemptAt                                             time.Time
}

type Repository interface {
	Claim(ctx context.Context, owner string, lease time.Duration) (Job, error)
	Succeeded(ctx context.Context, job Job) error
	Retry(ctx context.Context, job Job, cause error) error
}
