package main

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/source"
)

func TestRunHelpDoesNotRequireRuntimeConfiguration(t *testing.T) {
	var output bytes.Buffer
	if err := run(context.Background(), []string{"--help"}, &output); err != nil {
		t.Fatalf("run help: %v", err)
	}
	if !strings.Contains(output.String(), "owner source sync") || !strings.Contains(output.String(), "owner works publish") || strings.Contains(output.String(), "owner import") {
		t.Fatalf("help output = %q", output.String())
	}
}

func TestSourceSyncEnqueuesEverySourceRecord(t *testing.T) {
	repository := &fakeOwnerRepository{}
	adapter := fakeSourceAdapter{page: source.Page{
		Records: []ingestion.SourceRecord{
			{Provider: "wikimedia", ExternalID: "1"},
			{Provider: "wikimedia", ExternalID: "2"},
		},
		Continue: "20",
	}}
	var output bytes.Buffer

	if err := sourceSync(context.Background(), repository, adapter, []string{"sync", "--query", "landscape", "--limit", "2"}, &output); err != nil {
		t.Fatalf("sourceSync: %v", err)
	}
	if len(repository.records) != 2 || len(repository.enqueuedSourceIDs) != 2 {
		t.Fatalf("upserted=%d enqueued=%d, want 2 each", len(repository.records), len(repository.enqueuedSourceIDs))
	}
	if got := output.String(); got != "queued=2 continue=20\n" {
		t.Fatalf("output = %q", got)
	}
}

func TestWorkStatusPublishesAndUnpublishesByPublicID(t *testing.T) {
	repository := &fakeWorkRepository{}
	var output bytes.Buffer
	if err := setWorkStatus(context.Background(), repository, []string{"publish", "--id", "work-1"}, &output); err != nil {
		t.Fatalf("publish: %v", err)
	}
	if repository.id != "work-1" || repository.status != "published" || output.String() != "published work=work-1\n" {
		t.Fatalf("publish = %+v, %q", repository, output.String())
	}
	output.Reset()
	if err := setWorkStatus(context.Background(), repository, []string{"unpublish", "--id", "work-1"}, &output); err != nil {
		t.Fatalf("unpublish: %v", err)
	}
	if repository.status != "draft" || output.String() != "unpublished work=work-1\n" {
		t.Fatalf("unpublish = %+v, %q", repository, output.String())
	}
}

type fakeOwnerRepository struct {
	records           []ingestion.SourceRecord
	enqueuedSourceIDs []string
}

func (r *fakeOwnerRepository) UpsertSource(_ context.Context, record ingestion.SourceRecord) (ingestion.SourceRecord, error) {
	record.ID = fmt.Sprintf("source-%d", len(r.records)+1)
	r.records = append(r.records, record)
	return record, nil
}

func (r *fakeOwnerRepository) Enqueue(_ context.Context, sourceID string) (ingestion.Job, error) {
	r.enqueuedSourceIDs = append(r.enqueuedSourceIDs, sourceID)
	return ingestion.Job{ID: fmt.Sprintf("job-%d", len(r.enqueuedSourceIDs))}, nil
}

type fakeSourceAdapter struct{ page source.Page }

func (a fakeSourceAdapter) List(context.Context, source.Query) (source.Page, error) {
	return a.page, nil
}

type fakeWorkRepository struct{ id, status string }

func (r *fakeWorkRepository) SetWorkStatus(_ context.Context, id, status string) error {
	r.id, r.status = id, status
	return nil
}
