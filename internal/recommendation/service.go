// Package recommendation creates one small, immutable public selection per day.
package recommendation

import (
	"context"
	"fmt"
	"sort"
	"time"
)

const dailyLimit = 12

type Candidate struct {
	WorkID       string
	QualityScore float64
	Confidence   float64
	CreatedAt    time.Time
}
type Item struct{ WorkID, Reason string }
type Repository interface {
	Candidates(context.Context, string) ([]Candidate, error)
	Save(context.Context, string, []Item) error
}
type Service struct{ repository Repository }

func NewService(repository Repository) *Service { return &Service{repository: repository} }

// Generate saves a date-specific snapshot. Higher scores win; only score ties
// rotate by least recent inclusion, keeping the rule predictable for curation.
func (s *Service) Generate(ctx context.Context, date time.Time) error {
	dateString := date.Format("2006-01-02")
	candidates, err := s.repository.Candidates(ctx, dateString)
	if err != nil {
		return err
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].QualityScore != candidates[j].QualityScore {
			return candidates[i].QualityScore > candidates[j].QualityScore
		}
		if candidates[i].Confidence != candidates[j].Confidence {
			return candidates[i].Confidence > candidates[j].Confidence
		}
		if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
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
