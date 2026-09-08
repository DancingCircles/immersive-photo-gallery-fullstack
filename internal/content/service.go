package content

import (
	"context"
	"errors"
	"strings"
	"time"
)

var (
	// ErrNotFound indicates no public record exists for the requested identifier.
	ErrNotFound = errors.New("content: not found")
	// ErrRetired indicates a record intentionally removed from the public gallery.
	ErrRetired = errors.New("content: retired")
	// ErrRecommendationUnavailable indicates no recommendation snapshot is published.
	ErrRecommendationUnavailable = errors.New("content: recommendation unavailable")
	// ErrInvalidDate indicates a request date is not in ISO 8601 calendar format.
	ErrInvalidDate = errors.New("content: invalid recommendation date")
	// ErrInvalidRecommendation indicates a stored snapshot violates its 12-item invariant.
	ErrInvalidRecommendation = errors.New("content: invalid recommendation")
)

// Service applies public query rules before delegating to the repository.
type Service struct {
	repository Repository
}

// NewService creates a content query service.
func NewService(repository Repository) *Service {
	return &Service{repository: repository}
}

// ListWorks normalizes public filters and enforces the pagination limit range.
func (s *Service) ListWorks(ctx context.Context, filters WorkFilters) (CursorPage[WorkSummary], error) {
	filters = normalizeFilters(filters)
	return s.repository.ListWorks(ctx, filters)
}

// GetWork returns a public work by its stable identifier.
func (s *Service) GetWork(ctx context.Context, id string) (WorkDetail, error) {
	return s.repository.GetWork(ctx, strings.TrimSpace(id))
}

// GetRecommendation returns the immutable recommendation for an ISO date.
func (s *Service) GetRecommendation(ctx context.Context, date string) (Recommendation, error) {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return Recommendation{}, ErrInvalidDate
	}
	return s.validRecommendation(ctx, func() (Recommendation, error) {
		return s.repository.GetRecommendation(ctx, date)
	})
}

// GetCurrentRecommendation returns the latest published recommendation snapshot.
func (s *Service) GetCurrentRecommendation(ctx context.Context) (Recommendation, error) {
	return s.validRecommendation(ctx, func() (Recommendation, error) {
		return s.repository.GetCurrentRecommendation(ctx)
	})
}

func (s *Service) validRecommendation(_ context.Context, fetch func() (Recommendation, error)) (Recommendation, error) {
	recommendation, err := fetch()
	if err != nil {
		return Recommendation{}, err
	}
	if len(recommendation.Items) != 12 {
		return Recommendation{}, ErrInvalidRecommendation
	}
	return recommendation, nil
}

func normalizeFilters(filters WorkFilters) WorkFilters {
	if filters.Limit <= 0 {
		filters.Limit = 48
	}
	if filters.Limit > 60 {
		filters.Limit = 60
	}
	filters.Cursor = strings.TrimSpace(filters.Cursor)
	filters.Query = strings.TrimSpace(filters.Query)
	filters.Subject = strings.TrimSpace(filters.Subject)
	filters.Composition = strings.TrimSpace(filters.Composition)
	filters.Color = strings.TrimSpace(filters.Color)
	filters.Light = strings.TrimSpace(filters.Light)
	filters.Orientation = strings.TrimSpace(filters.Orientation)
	return filters
}
