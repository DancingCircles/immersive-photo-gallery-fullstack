// Package daily creates one idempotent Wikimedia candidate batch per day.
package daily

import (
	"context"
	"fmt"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/DancingCircles/immersive-photo-gallery-api/internal/source"
)

type Batch struct {
	ID, Date, Theme        string
	Target, CandidateLimit int
}
type BatchRepository interface {
	Start(context.Context, string, string, int, int) (Batch, bool, error)
	Attach(context.Context, string, string) error
	Refresh(context.Context, string) (bool, error)
}
type QueueRepository interface {
	UpsertSource(context.Context, ingestion.SourceRecord) (ingestion.SourceRecord, error)
	Enqueue(context.Context, string) (ingestion.Job, error)
}

type Curator struct {
	adapter       source.Adapter
	batches       BatchRepository
	queue         QueueRepository
	target, limit int
}

func NewCurator(adapter source.Adapter, batches BatchRepository, queue QueueRepository, target, limit int) (*Curator, error) {
	if adapter == nil || batches == nil || queue == nil || target < 1 || limit < target {
		return nil, fmt.Errorf("daily: invalid curator dependencies")
	}
	return &Curator{adapter: adapter, batches: batches, queue: queue, target: target, limit: limit}, nil
}

var themes = [][]string{
	{"mountain landscape", "river valley", "forest landscape"},
	{"street photography", "urban life", "city street"},
	{"architecture exterior", "modern architecture", "historic building"},
	{"portrait photography", "people portrait", "human expression"},
	{"wildlife photography", "botanical photography", "nature closeup"},
	{"still life photography", "food still life", "objects composition"},
	{"abstract photography", "geometric pattern", "light and shadow"},
	{"documentary photography", "travel landscape", "everyday life"},
}

func ThemeFor(date time.Time) (string, []string) {
	index := int(date.UTC().Unix()/86400) % len(themes)
	if index < 0 {
		index += len(themes)
	}
	names := []string{"自然风景", "街头人文", "建筑", "人物", "动植物", "静物", "抽象", "纪实旅行"}
	return names[index], append([]string(nil), themes[index]...)
}

// Collect queues at most CandidateLimit records. Acceptance happens later in
// the existing downloader/license/deduplication pipeline.
func (c *Curator) Collect(ctx context.Context, date time.Time) (Batch, error) {
	date = date.In(time.FixedZone("CST", 8*60*60))
	day := date.Format("2006-01-02")
	theme, terms := ThemeFor(date)
	batch, created, err := c.batches.Start(ctx, day, theme, c.target, c.limit)
	if err != nil || !created {
		return batch, err
	}
	queued := 0
	for _, term := range terms {
		if queued >= batch.CandidateLimit {
			break
		}
		limit := 50
		if left := batch.CandidateLimit - queued; left < limit {
			limit = left
		}
		page, err := c.adapter.List(ctx, source.Query{Term: term, Limit: limit})
		if err != nil {
			return batch, err
		}
		for _, record := range page.Records {
			if queued >= batch.CandidateLimit {
				break
			}
			stored, err := c.queue.UpsertSource(ctx, record)
			if err != nil {
				return batch, err
			}
			if err := c.batches.Attach(ctx, batch.ID, stored.ID); err != nil {
				return batch, err
			}
			if _, err := c.queue.Enqueue(ctx, stored.ID); err != nil {
				return batch, err
			}
			queued++
		}
	}
	return batch, nil
}

func (c *Curator) Refresh(ctx context.Context, date time.Time) (bool, error) {
	return c.batches.Refresh(ctx, date.In(time.FixedZone("CST", 8*60*60)).Format("2006-01-02"))
}
