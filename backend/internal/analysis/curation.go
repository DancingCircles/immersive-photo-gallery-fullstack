package analysis

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
)

// CurationResult is the intentionally small result of the pre-ingestion gate.
// It is separate from the later exhibition analysis, which is persisted only
// for selected works.
type CurationResult struct {
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason"`
}

// CurationClient is implemented by a vision provider capable of judging one
// image against the gallery's exhibition-selection policy.
type CurationClient interface {
	Curate(context.Context, Image) (CurationResult, error)
}

// ExhibitionCurator adapts a vision client to the ingestion gate. It reads the
// transient file only; rejected bytes are deleted by the ingestion workflow.
type ExhibitionCurator struct{ client CurationClient }

func NewExhibitionCurator(client CurationClient) (*ExhibitionCurator, error) {
	if client == nil {
		return nil, fmt.Errorf("analysis: curation client is required")
	}
	return &ExhibitionCurator{client: client}, nil
}

func (c *ExhibitionCurator) Review(ctx context.Context, path, contentType string) (ingestion.CurationDecision, error) {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(contentType) == "" {
		return ingestion.CurationDecision{}, ErrInvalidResult
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return ingestion.CurationDecision{}, fmt.Errorf("analysis: read curation image: %w", err)
	}
	if len(bytes) == 0 {
		return ingestion.CurationDecision{}, ErrInvalidResult
	}
	result, err := c.client.Curate(ctx, Image{Bytes: bytes, ContentType: contentType})
	if err != nil {
		return ingestion.CurationDecision{}, fmt.Errorf("analysis: curate image: %w", err)
	}
	if err := validateCurationResult(&result); err != nil {
		return ingestion.CurationDecision{}, ErrInvalidResult
	}
	return ingestion.CurationDecision{Accepted: result.Accepted, Reason: result.Reason}, nil
}

func validateCurationResult(result *CurationResult) error {
	result.Reason = strings.TrimSpace(result.Reason)
	if result.Reason == "" || len([]rune(result.Reason)) > 160 {
		return ErrInvalidResult
	}
	return nil
}

var _ ingestion.ExhibitionGate = (*ExhibitionCurator)(nil)
