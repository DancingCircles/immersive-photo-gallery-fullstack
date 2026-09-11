// Package recommendation creates one small, immutable public selection per day.
package recommendation

import (
	"context"
	"fmt"
	"sort"
	"time"
)

const (
	dailyLimit       = 12
	recentWorkWindow = 7 * 24 * time.Hour
)

type Candidate struct {
	WorkID       string
	QualityScore float64
	Confidence   float64
	PublishedAt  time.Time
}
type Item struct{ WorkID, Reason string }
type Repository interface {
	Candidates(context.Context, time.Time) ([]Candidate, error)
	Save(context.Context, string, []Item) error
}
type Service struct{ repository Repository }

func NewService(repository Repository) *Service { return &Service{repository: repository} }

// Generate creates an immutable daily recommendation from work published in
// the previous seven days. Newness is weighted above quality, with confidence
// and publication time used only as stable tiebreakers.
func (s *Service) Generate(ctx context.Context, date time.Time) error {
	dateString := date.Format("2006-01-02")
	candidates, err := s.repository.Candidates(ctx, date.Add(-recentWorkWindow))
	if err != nil {
		return err
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		left, right := recommendationPriority(candidates[i], date), recommendationPriority(candidates[j], date)
		if left != right {
			return left > right
		}
		if candidates[i].Confidence != candidates[j].Confidence {
			return candidates[i].Confidence > candidates[j].Confidence
		}
		if !candidates[i].PublishedAt.Equal(candidates[j].PublishedAt) {
			return candidates[i].PublishedAt.After(candidates[j].PublishedAt)
		}
		return candidates[i].WorkID < candidates[j].WorkID
	})
	if len(candidates) > dailyLimit {
		candidates = candidates[:dailyLimit]
	}
	if len(candidates) == 0 {
		return nil
	}
	items := make([]Item, 0, len(candidates))
	for _, candidate := range candidates {
		items = append(items, Item{WorkID: candidate.WorkID, Reason: fmt.Sprintf("今日精选，评分 %.1f", candidate.QualityScore)})
	}
	return s.repository.Save(ctx, dateString, items)
}

func recommendationPriority(candidate Candidate, now time.Time) float64 {
	age := now.Sub(candidate.PublishedAt)
	if age < 0 {
		age = 0
	}
	freshness := 1 - min(float64(age)/float64(recentWorkWindow), 1)
	return freshness*60 + candidate.QualityScore*.4
}
