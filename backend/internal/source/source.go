// Package source contains metadata-only external source adapters.
package source

import (
	"context"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
)

type Query struct {
	Term     string
	Limit    int
	Continue string
}

type Page struct {
	Records  []ingestion.SourceRecord
	Continue string
}

type Adapter interface {
	List(context.Context, Query) (Page, error)
}
