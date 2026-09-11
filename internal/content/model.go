// Package content contains the public gallery read model and its business rules.
package content

import "time"

// ImageAsset is a browser-deliverable image rendition.
type ImageAsset struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Format string `json:"format"`
}

// Attribution records the provenance required to show a work publicly.
type Attribution struct {
	CreatorName string `json:"creatorName"`
	CreatorURL  string `json:"creatorUrl,omitempty"`
	SourceURL   string `json:"sourceUrl"`
	LicenseName string `json:"licenseName"`
	LicenseURL  string `json:"licenseUrl"`
}

// AIAnalysis contains versioned, reviewable enrichment data.
type AIAnalysis struct {
	QualityScore  float64  `json:"qualityScore"`
	Confidence    float64  `json:"confidence"`
	Tags          []string `json:"tags"`
	Summary       string   `json:"summary"`
	RubricVersion string   `json:"rubricVersion"`
}

// WorkSummary is the compact representation used in gallery results.
type WorkSummary struct {
	ID           string     `json:"id"`
	Title        string     `json:"title"`
	Image        ImageAsset `json:"image"`
	Photographer string     `json:"photographer"`
	PublishedAt  time.Time  `json:"publishedAt"`
	Analysis     AIAnalysis `json:"analysis"`
}

// WorkDetail extends a gallery card with provenance and full AI context.
type WorkDetail struct {
	WorkSummary
	Description          string      `json:"description,omitempty"`
	LocalizedTitle       string      `json:"localizedTitle,omitempty"`
	LocalizedDescription string      `json:"localizedDescription,omitempty"`
	PromptZH             string      `json:"promptZh,omitempty"`
	PromptEN             string      `json:"promptEn,omitempty"`
	NegativePrompt       string      `json:"negativePrompt,omitempty"`
	Attribution          Attribution `json:"attribution"`
}

// CursorPage is a keyset-paginated result. The cursor is opaque to callers.
type CursorPage[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"nextCursor,omitempty"`
}

// WorkFilters contains public search and structured filtering input.
type WorkFilters struct {
	Cursor      string
	Limit       int
	Query       string
	Subject     string
	Composition string
	Color       string
	Light       string
	Orientation string
}

// Recommendation is an immutable, ordered public selection for one date.
type Recommendation struct {
	Date      string               `json:"date"`
	Items     []RecommendationItem `json:"items"`
	CreatedAt time.Time            `json:"createdAt"`
}

// RecommendationItem links a work to its deterministic rank and explanation.
type RecommendationItem struct {
	Position int         `json:"position"`
	Work     WorkSummary `json:"work"`
	Reason   string      `json:"reason"`
}
