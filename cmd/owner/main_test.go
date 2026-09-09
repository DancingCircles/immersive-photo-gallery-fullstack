package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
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
	if !strings.Contains(output.String(), "owner source sync") || !strings.Contains(output.String(), "owner import") {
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

func TestManualImportQueuesCompleteProvenance(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "owned image.jpg")
	if err := os.WriteFile(path, []byte("image bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	repository := &fakeOwnerRepository{}
	var output bytes.Buffer

	err := manualImport(context.Background(), repository, []string{
		"--file", path,
		"--source-url", "https://example.com/owned-image",
		"--license", "CC BY",
		"--license-url", "https://creativecommons.org/licenses/by/4.0/",
		"--creator", "Example Creator",
	}, &output)
	if err != nil {
		t.Fatalf("manualImport: %v", err)
	}
	if len(repository.records) != 1 || len(repository.enqueuedSourceIDs) != 1 {
		t.Fatalf("upserted=%d enqueued=%d, want 1 each", len(repository.records), len(repository.enqueuedSourceIDs))
	}
	record := repository.records[0]
	if record.Provider != "owner" || record.ExternalID == "" || record.SourceURL != "https://example.com/owned-image" || record.CreatorName != "Example Creator" || record.LicenseName != "CC BY" || record.LicenseURL == "" || !strings.HasPrefix(record.MediaURL, "file:///") {
		t.Fatalf("record = %+v", record)
	}
	if got := output.String(); got != "queued job=job-1 source=source-1\n" {
		t.Fatalf("output = %q", got)
	}
}

func TestManualImportRejectsMissingProvenance(t *testing.T) {
	var output bytes.Buffer
	err := manualImport(context.Background(), &fakeOwnerRepository{}, []string{
		"--file", "photo.jpg",
		"--source-url", "https://example.com/photo",
		"--license", "CC BY",
		"--creator", "Example Creator",
	}, &output)
	if err == nil || !strings.Contains(err.Error(), "usage: owner import") {
		t.Fatalf("manualImport error = %v, want provenance usage error", err)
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
