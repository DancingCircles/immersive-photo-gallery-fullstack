package recommendation

import (
	"context"
	"testing"
	"time"
)

func TestServiceGeneratesRecentHighQualityWorksWithoutRandomness(t *testing.T) {
	now := time.Date(2026, 9, 10, 11, 0, 0, 0, time.UTC)
	older := now.Add(-6 * 24 * time.Hour)
	newer := now.Add(-time.Hour)
	repository := &fakeRepository{candidates: []Candidate{
		{WorkID: "recent-high", QualityScore: 90, Confidence: .8, PublishedAt: newer},
		{WorkID: "older-top", QualityScore: 100, Confidence: .9, PublishedAt: older},
		{WorkID: "recent-low", QualityScore: 70, Confidence: .9, PublishedAt: newer},
	}}
	service := NewService(repository)

	err := service.Generate(context.Background(), now)

	if err != nil {
		t.Fatal(err)
	}
	if got, want := repository.saved.Date, "2026-09-10"; got != want {
		t.Fatalf("date = %q, want %q", got, want)
	}
	if got, want := repository.saved.Items[0].WorkID, "recent-high"; got != want {
		t.Fatalf("first = %q, want %q", got, want)
	}
	if got, want := repository.saved.Items[1].WorkID, "recent-low"; got != want {
		t.Fatalf("second = %q, want %q", got, want)
	}
	if len(repository.saved.Items) != 3 {
		t.Fatalf("items = %d, want 3", len(repository.saved.Items))
	}
}

func TestServiceDoesNotSaveAnEmptyDailySnapshot(t *testing.T) {
	repository := &fakeRepository{}
	service := NewService(repository)

	if err := service.Generate(context.Background(), time.Date(2026, 9, 10, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if repository.saveCalls != 0 {
		t.Fatalf("Save calls = %d, want 0 without candidates", repository.saveCalls)
	}
}

type savedSnapshot struct {
	Date  string
	Items []Item
}
type fakeRepository struct {
	candidates []Candidate
	saved      savedSnapshot
	saveCalls  int
}

func (f *fakeRepository) Candidates(context.Context, time.Time) ([]Candidate, error) {
	return f.candidates, nil
}
func (f *fakeRepository) Save(_ context.Context, date string, items []Item) error {
	f.saveCalls++
	f.saved = savedSnapshot{date, items}
	return nil
}
