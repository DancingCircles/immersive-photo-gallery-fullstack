// Package analysis evaluates a stored exhibition image with the project rubric.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

var ErrInvalidResult = errors.New("analysis: invalid model result")

// Image is the immutable original supplied to a vision model.
type Image struct {
	Bytes       []byte
	ContentType string
}

// Criterion is one 0-100 model judgment with its short explanation.
type Criterion struct {
	Score  float64 `json:"score"`
	Reason string  `json:"reason"`
}

// ModelResult is the fixed JSON response requested from DeepSeek. It deliberately
// has no overall score: that calculation belongs to the backend.
type ModelResult struct {
	OCR          string    `json:"ocr"`
	Tags         []string  `json:"tags"`
	Commentary   string    `json:"commentary"`
	VisualImpact Criterion `json:"visualImpact"`
	Composition  Criterion `json:"composition"`
	LightColor   Criterion `json:"lightColor"`
	Technical    Criterion `json:"technical"`
	Novelty      Criterion `json:"novelty"`
}

// Result is the stored, backend-scored image analysis.
type Result struct {
	OCR          string      `json:"ocr"`
	Tags         []string    `json:"tags"`
	Commentary   string      `json:"commentary"`
	QualityScore float64     `json:"qualityScore"`
	Rubric       ModelResult `json:"rubric"`
}

// Client is the vision-provider boundary.
type Client interface {
	Analyze(context.Context, Image) (ModelResult, error)
}

// Repository persists a completed analysis without owning model transport.
type Repository interface {
	Save(context.Context, string, Result) error
}

type Service struct {
	client     Client
	repository Repository
}

func NewService(client Client, repository Repository) (*Service, error) {
	if client == nil || repository == nil {
		return nil, fmt.Errorf("analysis: client and repository are required")
	}
	return &Service{client: client, repository: repository}, nil
}

func (s *Service) Analyze(ctx context.Context, workID string, image Image) (Result, error) {
	if strings.TrimSpace(workID) == "" || len(image.Bytes) == 0 || strings.TrimSpace(image.ContentType) == "" {
		return Result{}, ErrInvalidResult
	}
	raw, err := s.client.Analyze(ctx, image)
	if err != nil {
		return Result{}, fmt.Errorf("analysis: qwen: %w", err)
	}
	if err := validate(raw); err != nil {
		return Result{}, err
	}
	result := Result{OCR: strings.TrimSpace(raw.OCR), Tags: append([]string(nil), raw.Tags...), Commentary: strings.TrimSpace(raw.Commentary), Rubric: raw}
	result.QualityScore = raw.VisualImpact.Score*.30 + raw.Composition.Score*.25 + raw.LightColor.Score*.20 + raw.Technical.Score*.15 + raw.Novelty.Score*.10
	if err := s.repository.Save(ctx, workID, result); err != nil {
		return Result{}, fmt.Errorf("analysis: save: %w", err)
	}
	return result, nil
}

func validate(result ModelResult) error {
	commentaryLength := len([]rune(strings.TrimSpace(result.Commentary)))
	if len(result.Tags) < 3 || len(result.Tags) > 8 || commentaryLength < 80 || commentaryLength > 240 {
		return ErrInvalidResult
	}
	for _, tag := range result.Tags {
		if strings.TrimSpace(tag) == "" {
			return ErrInvalidResult
		}
	}
	for _, item := range []Criterion{result.VisualImpact, result.Composition, result.LightColor, result.Technical, result.Novelty} {
		if item.Score < 0 || item.Score > 100 || strings.TrimSpace(item.Reason) == "" {
			return ErrInvalidResult
		}
	}
	return nil
}
