package content

import (
	"context"
	"errors"
	"testing"
)

func TestServiceListWorksNormalizesFilters(t *testing.T) {
	repo := &fakeRepository{}
	service := NewService(repo)

	_, err := service.ListWorks(context.Background(), WorkFilters{
		Limit:       99,
		Query:       "  rain on glass  ",
		Composition: "  leading-lines  ",
		Color:       "  blue  ",
	})

	if err != nil {
		t.Fatalf("ListWorks() error = %v", err)
	}
	if repo.filters.Limit != 60 {
		t.Errorf("Limit = %d, want 60", repo.filters.Limit)
	}
	if repo.filters.Query != "rain on glass" {
		t.Errorf("Query = %q, want trimmed query", repo.filters.Query)
	}
	if repo.filters.Composition != "leading-lines" || repo.filters.Color != "blue" {
		t.Errorf("filters = %+v, want trimmed structured values", repo.filters)
	}
}

func TestServiceListWorksDefaultsLimit(t *testing.T) {
	repo := &fakeRepository{}
	service := NewService(repo)

	_, err := service.ListWorks(context.Background(), WorkFilters{})

	if err != nil {
		t.Fatalf("ListWorks() error = %v", err)
	}
	if repo.filters.Limit != 48 {
		t.Errorf("Limit = %d, want 48", repo.filters.Limit)
	}
}

func TestServiceGetWorkPreservesRetiredError(t *testing.T) {
	repo := &fakeRepository{getWorkErr: ErrRetired}
	service := NewService(repo)

	_, err := service.GetWork(context.Background(), "work-1")

	if !errors.Is(err, ErrRetired) {
		t.Fatalf("GetWork() error = %v, want ErrRetired", err)
	}
}

func TestServiceGetRecommendationRejectsMalformedDate(t *testing.T) {
	service := NewService(&fakeRepository{})

	_, err := service.GetRecommendation(context.Background(), "2026/09/08")

	if !errors.Is(err, ErrInvalidDate) {
		t.Fatalf("GetRecommendation() error = %v, want ErrInvalidDate", err)
	}
}

func TestServiceGetRecommendationRejectsMoreThanTwelveItems(t *testing.T) {
	service := NewService(&fakeRepository{recommendation: Recommendation{Items: make([]RecommendationItem, 13)}})

	_, err := service.GetRecommendation(context.Background(), "2026-09-08")

	if !errors.Is(err, ErrInvalidRecommendation) {
		t.Fatalf("GetRecommendation() error = %v, want ErrInvalidRecommendation", err)
	}
}

func TestServiceGetRecommendationAllowsFewerThanTwelveItems(t *testing.T) {
	service := NewService(&fakeRepository{recommendation: Recommendation{Items: make([]RecommendationItem, 3)}})

	result, err := service.GetRecommendation(context.Background(), "2026-09-08")

	if err != nil || len(result.Items) != 3 {
		t.Fatalf("GetRecommendation() = %+v, %v; want 3-item recommendation", result, err)
	}
}

type fakeRepository struct {
	filters        WorkFilters
	getWorkErr     error
	recommendation Recommendation
}

func (f *fakeRepository) ListWorks(_ context.Context, filters WorkFilters) (CursorPage[WorkSummary], error) {
	f.filters = filters
	return CursorPage[WorkSummary]{}, nil
}

func (f *fakeRepository) GetWork(_ context.Context, _ string) (WorkDetail, error) {
	return WorkDetail{}, f.getWorkErr
}

func (f *fakeRepository) GetRecommendation(_ context.Context, _ string) (Recommendation, error) {
	return f.recommendation, nil
}

func (f *fakeRepository) GetCurrentRecommendation(_ context.Context) (Recommendation, error) {
	return f.recommendation, nil
}
