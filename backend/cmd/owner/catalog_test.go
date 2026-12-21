package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/storage"
)

type snapshotFixture struct {
	detail content.WorkDetail
}

func (f snapshotFixture) ListWorks(context.Context, content.WorkFilters) (content.CursorPage[content.WorkSummary], error) {
	return content.CursorPage[content.WorkSummary]{Items: []content.WorkSummary{f.detail.WorkSummary}}, nil
}
func (f snapshotFixture) GetWork(context.Context, string) (content.WorkDetail, error) {
	return f.detail, nil
}

func TestWriteCatalogPublishesCompleteSnapshotOrLeavesNoOutput(t *testing.T) {
	asset := content.ImageAsset{Format: "webp", Width: 1, Height: 1}
	detail := content.WorkDetail{
		WorkSummary: content.WorkSummary{ID: "work-1", Title: "Forest", Photographer: "Creator",
			PublishedAt: time.Unix(100, 0), Image: asset, Analysis: content.AIAnalysis{Summary: "A foggy forest"}},
		Attribution: content.Attribution{CreatorName: "Creator", SourceURL: "https://example.org/photo",
			LicenseName: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/"},
	}
	image := func(context.Context, string) (io.ReadCloser, storage.Object, error) {
		return io.NopCloser(bytes.NewReader([]byte("RIFF0000WEBP"))), storage.Object{}, nil
	}
	unavailable := func(context.Context, string) (io.ReadCloser, storage.Object, error) {
		return nil, storage.Object{}, errors.New("object not available")
	}
	root := filepath.Join(t.TempDir(), "snapshot")
	if _, err := writeCatalog(t.Context(), root, snapshotFixture{detail}, image, unavailable); err == nil {
		t.Fatal("export succeeded with a missing derivative")
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("failed export published a directory: %v", err)
	}
	if count, err := writeCatalog(t.Context(), root, snapshotFixture{detail}, image, image); err != nil || count != 1 {
		t.Fatalf("export = %d, %v", count, err)
	}
	index, err := os.ReadFile(filepath.Join(root, "shared", "catalog", "index.json"))
	if err != nil {
		t.Fatal(err)
	}
	var works []catalogWork
	if err := json.Unmarshal(index, &works); err != nil || len(works) != 1 || works[0].ID != detail.ID {
		t.Fatalf("invalid export: %s, %v", index, err)
	}
	for _, asset := range []catalogAsset{works[0].Image, works[0].Thumbnail} {
		if _, err := os.Stat(filepath.Join(root, "frontend", "public", asset.Src)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := writeCatalog(t.Context(), root, snapshotFixture{detail}, image, image); err == nil {
		t.Fatal("export overwrote an existing destination")
	}
}
