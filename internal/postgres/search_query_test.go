package postgres

import (
	"strings"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/content"
)

func TestLexicalResultsExist(t *testing.T) {
	page := content.CursorPage[content.WorkSummary]{Items: make([]content.WorkSummary, 1)}
	if !lexicalResultsExist(page) {
		t.Fatal("one lexical result should avoid a vector request")
	}
	page.Items = nil
	if lexicalResultsExist(page) {
		t.Fatal("an empty lexical result should fall back to a vector request")
	}
	page.NextCursor = "next"
	if !lexicalResultsExist(page) {
		t.Fatal("a paginated lexical result should avoid a vector request")
	}
}

func TestListWorksQueryAddsVectorFallbackAndRanking(t *testing.T) {
	query, args, err := listWorksQuery(content.WorkFilters{Query: "蓝色夜景", Limit: 12}, []float32{0.1, 0.2, 0.3}, false)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "<=>") || !strings.Contains(query, "GREATEST") {
		t.Fatalf("query does not contain semantic retrieval: %s", query)
	}
	if len(args) < 3 {
		t.Fatalf("args = %#v, want query terms, vector, and limit", args)
	}
}

func TestListWorksQueryUsesSemanticOnlyForDescriptiveSearch(t *testing.T) {
	query, _, err := listWorksQuery(content.WorkFilters{Query: "有倒影的蓝绿色高山湖泊", Limit: 12}, []float32{0.1, 0.2, 0.3}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(query, "embedding IS NOT NULL") || strings.Contains(query, "ILIKE") {
		t.Fatalf("query should use similarity without broad lexical matches: %s", query)
	}
}
