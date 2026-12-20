// Package daily creates one idempotent Wikimedia candidate batch per day.
package daily

import (
	"context"
	"fmt"
	"strconv"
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
	AttachedCount(context.Context, string) (int, error)
	ActiveCount(context.Context, string) (int, error)
	Refresh(context.Context, string) (bool, error)
	DiscardPending(context.Context, string) error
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

// Collect starts the day's batch and fills the first candidate window.
// Acceptance happens later in the downloader/license/deduplication pipeline.
func (c *Curator) Collect(ctx context.Context, date time.Time) (Batch, error) {
	date = date.In(time.FixedZone("CST", 8*60*60))
	day := date.Format("2006-01-02")
	theme, terms := ThemeFor(date)
	batch, created, err := c.batches.Start(ctx, day, theme, c.target, c.limit)
	if err != nil || !created {
		return batch, err
	}
	return batch, c.fill(ctx, batch, terms)
}

// Refill keeps at most CandidateLimit candidates queued or running at a time.
// Every processed candidate opens a slot for a fresh source until the daily
// published-work target is reached, at which point Refresh discards leftovers.
func (c *Curator) Refill(ctx context.Context, date time.Time) (Batch, error) {
	date = date.In(time.FixedZone("CST", 8*60*60))
	day := date.Format("2006-01-02")
	theme, terms := ThemeFor(date)
	batch, _, err := c.batches.Start(ctx, day, theme, c.target, c.limit)
	if err != nil {
		return batch, err
	}
	return batch, c.fill(ctx, batch, terms)
}

func (c *Curator) fill(ctx context.Context, batch Batch, terms []string) error {
	active, err := c.batches.ActiveCount(ctx, batch.ID)
	if err != nil {
		return err
	}
	if active >= batch.CandidateLimit {
		return nil
	}
	attached, err := c.batches.AttachedCount(ctx, batch.ID)
	if err != nil {
		return err
	}
	slots := batch.CandidateLimit - active
	queued := 0
	for round := attached / batch.CandidateLimit; queued < slots && round < attached/batch.CandidateLimit+len(terms); round++ {
		term := terms[round%len(terms)]
		offset := (round / len(terms)) * batch.CandidateLimit
		limit := slots - queued
		if limit > 50 {
			limit = 50
		}
		page, err := c.adapter.List(ctx, source.Query{Term: term, Limit: limit, Continue: strconv.Itoa(offset)})
		if err != nil {
			return err
		}
		for _, record := range page.Records {
			if queued >= slots {
				break
			}
			stored, err := c.queue.UpsertSource(ctx, record)
			if err != nil {
				return err
			}
			if err := c.batches.Attach(ctx, batch.ID, stored.ID); err != nil {
				return err
			}
			job, err := c.queue.Enqueue(ctx, stored.ID)
			if err != nil {
				return err
			}
			if job.State == ingestion.Queued || job.State == ingestion.Claimed {
				queued++
			}
		}
	}
	return nil
}

func (c *Curator) Refresh(ctx context.Context, date time.Time) (bool, error) {
	day := date.In(time.FixedZone("CST", 8*60*60)).Format("2006-01-02")
	ready, err := c.batches.Refresh(ctx, day)
	if err != nil || !ready {
		return ready, err
	}
	// Once the daily target is published, no waiting candidate should consume
	// another download, vision call, or object-store write.
	return true, c.batches.DiscardPending(ctx, day)
}
