package recommendation

import (
	"context"
	"testing"
	"time"
)

func TestServiceGeneratesUpToTwelveByScoreThenRotation(t *testing.T) {
	older := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 9, 9, 0, 0, 0, 0, time.UTC)
	repository := &fakeRepository{candidates: []Candidate{
		{WorkID: "equal-new", QualityScore: 90, Confidence: .8, CreatedAt: newer},
		{WorkID: "low", QualityScore: 80},
		{WorkID: "top", QualityScore: 95},
		{WorkID: "equal-old", QualityScore: 90, Confidence: .9, CreatedAt: older},
	}}
	service := NewService(repository)

	err := service.Generate(context.Background(), time.Date(2026, 9, 10, 11, 0, 0, 0, time.FixedZone("+8", 8*60*60)))

	if err != nil {
		t.Fatal(err)
	}
	if got, want := repository.saved.Date, "2026-09-10"; got != want {
		t.Fatalf("date = %q, want %q", got, want)
	}
	if got, want := repository.saved.Items[0].WorkID, "top"; got != want {
		t.Fatalf("first = %q, want %q", got, want)
	}
	if got, want := repository.saved.Items[1].WorkID, "equal-old"; got != want {
		t.Fatalf("second = %q, want %q", got, want)
	}
	if len(repository.saved.Items) != 4 {
		t.Fatalf("items = %d, want 4", len(repository.saved.Items))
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

func (f *fakeRepository) Candidates(context.Context, string) ([]Candidate, error) {
	return f.candidates, nil
}
func (f *fakeRepository) Save(_ context.Context, date string, items []Item) error {
	f.saveCalls++
	f.saved = savedSnapshot{date, items}
	return nil
}
