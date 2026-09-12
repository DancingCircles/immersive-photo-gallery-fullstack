package daily

import (
	"context"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/source"
)

func TestCuratorIsIdempotentAndHonorsCandidateLimit(t *testing.T) {
	batches := &fakeBatches{}
	queue := &fakeQueue{}
	adapter := &fakeAdapter{records: []ingestion.SourceRecord{{ID: "1"}, {ID: "2"}, {ID: "3"}}}
	curator, err := NewCurator(adapter, batches, queue, 2, 2)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := curator.Collect(context.Background(), time.Date(2026, 9, 12, 0, 10, 0, 0, time.FixedZone("CST", 8*60*60))); err != nil {
		t.Fatal(err)
	}
	if len(queue.enqueued) != 2 || len(batches.attached) != 2 {
		t.Fatalf("queued/attached = %d/%d, want 2", len(queue.enqueued), len(batches.attached))
	}
	if _, err := curator.Collect(context.Background(), time.Date(2026, 9, 12, 0, 10, 0, 0, time.FixedZone("CST", 8*60*60))); err != nil {
		t.Fatal(err)
	}
	if adapter.calls != 1 {
		t.Fatalf("adapter calls = %d, want one while candidate window is full", adapter.calls)
	}
}

func TestRefillReplacesProcessedCandidatesWithNextThemePage(t *testing.T) {
	batches := &fakeBatches{active: 0, attachedCount: 25}
	queue := &fakeQueue{}
	adapter := &fakeAdapter{records: []ingestion.SourceRecord{{ID: "26"}, {ID: "27"}}}
	curator, err := NewCurator(adapter, batches, queue, 20, 25)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := curator.Refill(context.Background(), time.Date(2026, 9, 12, 1, 0, 0, 0, time.FixedZone("CST", 8*60*60))); err != nil {
		t.Fatal(err)
	}
	if len(queue.enqueued) != 6 || adapter.calls != 3 {
		t.Fatalf("queued/calls = %d/%d, want 6/3", len(queue.enqueued), adapter.calls)
	}
	if got := adapter.queries[0]; got.Continue != "0" || got.Limit != 25 {
		t.Fatalf("first refill query = %+v, want next theme at offset 0", got)
	}
}

func TestThemeForIsStableAndRotates(t *testing.T) {
	first, _ := ThemeFor(time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC))
	second, _ := ThemeFor(time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC))
	if first == second {
		t.Fatalf("themes did not rotate: %q", first)
	}
}

func TestRefreshDiscardsQueuedCandidatesAfterTargetIsReady(t *testing.T) {
	batches := &fakeBatches{ready: true}
	curator, err := NewCurator(&fakeAdapter{}, batches, &fakeQueue{}, 20, 25)
	if err != nil {
		t.Fatal(err)
	}
	ready, err := curator.Refresh(context.Background(), time.Date(2026, 9, 12, 1, 0, 0, 0, time.FixedZone("CST", 8*60*60)))
	if err != nil || !ready || !batches.discarded {
		t.Fatalf("Refresh() = %t, %v; discarded=%t", ready, err, batches.discarded)
	}
}

type fakeAdapter struct {
	records []ingestion.SourceRecord
	calls   int
	queries []source.Query
}

func (f *fakeAdapter) List(_ context.Context, query source.Query) (source.Page, error) {
	f.calls++
	f.queries = append(f.queries, query)
	return source.Page{Records: f.records}, nil
}

type fakeBatches struct {
	created       bool
	attached      []string
	discarded     bool
	ready         bool
	active        int
	attachedCount int
}

func (f *fakeBatches) Start(_ context.Context, date, theme string, target, limit int) (Batch, bool, error) {
	if f.created {
		return Batch{ID: "b", Date: date, Theme: theme, Target: target, CandidateLimit: limit}, false, nil
	}
	f.created = true
	return Batch{ID: "b", Date: date, Theme: theme, Target: target, CandidateLimit: limit}, true, nil
}
func (f *fakeBatches) Attach(_ context.Context, _ string, sourceID string) error {
	f.attached = append(f.attached, sourceID)
	f.attachedCount++
	return nil
}
func (f *fakeBatches) AttachedCount(context.Context, string) (int, error) {
	return f.attachedCount, nil
}
func (f *fakeBatches) ActiveCount(context.Context, string) (int, error) { return f.active, nil }
func (f *fakeBatches) Refresh(context.Context, string) (bool, error)    { return f.ready, nil }
func (f *fakeBatches) DiscardPending(context.Context, string) error     { f.discarded = true; return nil }

type fakeQueue struct{ enqueued []string }

func (f *fakeQueue) UpsertSource(_ context.Context, record ingestion.SourceRecord) (ingestion.SourceRecord, error) {
	if record.ID == "" {
		record.ID = "new"
	}
	return record, nil
}
func (f *fakeQueue) Enqueue(_ context.Context, id string) (ingestion.Job, error) {
	f.enqueued = append(f.enqueued, id)
	return ingestion.Job{State: ingestion.Queued}, nil
}
