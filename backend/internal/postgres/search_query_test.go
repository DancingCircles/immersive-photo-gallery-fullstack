package postgres

import (
	"strings"
	"testing"
	"time"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
)

func TestPaginationMatchesSearchOrder(t *testing.T) {
	anchor := encodeCursor(content.WorkSummary{ID: "work-1", PublishedAt: time.Unix(123, 0)})
	for _, tc := range []struct {
		name, term string
	}{
		{"browse", ""},
		{"keyword", "森林"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, args, err := listWorksQuery(content.WorkFilters{Query: tc.term, Cursor: anchor, Limit: 12})
			if err != nil {
				t.Fatal(err)
			}
			if args[len(args)-2] != "work-1" || args[len(args)-1] != 13 {
				t.Fatalf("bad cursor arguments: %v", args)
			}
			if tc.term == "" {
				if strings.Contains(q, "anchor_work") || !strings.Contains(q, "(w.published_at, w.public_id) < ($1, $2)") {
					t.Fatal(q)
				}
				return
			}
			_, order, ok := strings.Cut(q, " ORDER BY ")
			rank, _, ranked := strings.Cut(order, " DESC, w.published_at DESC, w.public_id DESC")
			if !ok || !ranked || !strings.Contains(q, "("+rank+", w.published_at, w.public_id) < ((SELECT "+rank+" FROM works anchor_work") {
				t.Fatal(q)
			}
		})
	}
}
