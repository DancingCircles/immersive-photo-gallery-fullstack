package analysis

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
	"github.com/google/uuid"
)

// AdmissionClient supplies the combined curation and scoring response from a
// single visual read.
type AdmissionClient interface {
	Assess(context.Context, Image) (AdmissionResult, error)
}

// AdmissionCurator keeps an accepted scoring result in memory only until the
// ingestion transaction has created its work ID. Rejected bytes and scores are
// discarded with the worker's temporary directory.
type AdmissionCurator struct {
	client     AdmissionClient
	repository Repository
	pending    sync.Map // map[string]Result
}

func NewAdmissionCurator(client AdmissionClient, repository Repository) (*AdmissionCurator, error) {
	if client == nil || repository == nil {
		return nil, fmt.Errorf("analysis: admission client and repository are required")
	}
	return &AdmissionCurator{client: client, repository: repository}, nil
}

func (c *AdmissionCurator) Review(ctx context.Context, path, contentType string) (ingestion.CurationDecision, error) {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(contentType) == "" {
		return ingestion.CurationDecision{}, ErrInvalidResult
	}
	bytes, err := os.ReadFile(path)
	if err != nil {
		return ingestion.CurationDecision{}, fmt.Errorf("analysis: read admission image: %w", err)
	}
	result, err := c.client.Assess(ctx, Image{Bytes: bytes, ContentType: contentType})
	if err != nil {
		return ingestion.CurationDecision{}, fmt.Errorf("analysis: assess image: %w", err)
	}
	curation := CurationResult{Accepted: result.Accepted, Reason: result.Reason}
	if err := validateCurationResult(&curation); err != nil {
		return ingestion.CurationDecision{}, err
	}
	decision := ingestion.CurationDecision{Accepted: curation.Accepted, Reason: curation.Reason}
	if !decision.Accepted {
		return decision, nil
	}
	compiled, err := CompileResult(result.ModelResult)
	if err != nil {
		return ingestion.CurationDecision{}, err
	}
	token := uuid.NewString()
	c.pending.Store(token, compiled)
	decision.ReviewToken = token
	return decision, nil
}

func (c *AdmissionCurator) Persist(ctx context.Context, workID string, decision ingestion.CurationDecision) error {
	if strings.TrimSpace(workID) == "" || strings.TrimSpace(decision.ReviewToken) == "" {
		return ErrInvalidResult
	}
	value, ok := c.pending.LoadAndDelete(decision.ReviewToken)
	if !ok {
		return ErrInvalidResult
	}
	result, ok := value.(Result)
	if !ok {
		return ErrInvalidResult
	}
	if err := c.repository.Save(ctx, workID, result); err != nil {
		return fmt.Errorf("analysis: save admission score: %w", err)
	}
	return nil
}

func (c *AdmissionCurator) Discard(decision ingestion.CurationDecision) {
	if decision.ReviewToken != "" {
		c.pending.Delete(decision.ReviewToken)
	}
}

var _ ingestion.CombinedAdmissionGate = (*AdmissionCurator)(nil)
