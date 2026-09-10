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
	WorkID            string
	QualityScore      float64
	LastRecommendedAt time.Time
}
type Item struct{ WorkID, Reason string }
type Repository interface {
	Candidates(context.Context) ([]Candidate, error)
	Save(context.Context, string, []Item) error
}
type Service struct{ repository Repository }

func NewService(repository Repository) *Service { return &Service{repository: repository} }

// Generate saves a date-specific snapshot. Higher scores win; only score ties
// rotate by least recent inclusion, keeping the rule predictable for curation.
func (s *Service) Generate(ctx context.Context, date time.Time) error {
	candidates, err := s.repository.Candidates(ctx)
	if err != nil {
		return err
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].QualityScore != candidates[j].QualityScore {
			return candidates[i].QualityScore > candidates[j].QualityScore
		}
		if !candidates[i].LastRecommendedAt.Equal(candidates[j].LastRecommendedAt) {
			return candidates[i].LastRecommendedAt.Before(candidates[j].LastRecommendedAt)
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
	return s.repository.Save(ctx, date.Format("2006-01-02"), items)
}
