package enrichment

import (
	"fmt"
	"math"
	"strings"
	"time"
)

var canonicalTaxonomy = map[string]map[string]struct{}{
	"subject":     {"nature": {}, "architecture": {}, "people": {}, "animals": {}, "still-life": {}, "street": {}, "abstract": {}, "landscape": {}},
	"composition": {"leading-lines": {}, "rule-of-thirds": {}, "symmetry": {}, "minimalism": {}, "framing": {}, "negative-space": {}},
	"color":       {"vibrant": {}, "muted": {}, "monochrome": {}, "warm": {}, "cool": {}},
	"light":       {"natural": {}, "dramatic": {}, "soft": {}, "low-key": {}, "high-key": {}},
	"view":        {"wide": {}, "medium": {}, "close-up": {}, "aerial": {}},
	"orientation": {"landscape": {}, "portrait": {}, "square": {}, "panoramic": {}},
}

func ValidateOCR(result OCRResult) error {
	switch result.Status {
	case NoTextDetected:
		if len(result.Blocks) != 0 {
			return fmt.Errorf("enrichment: no-text OCR must not contain blocks")
		}
		return nil
	case TextDetected:
		if len(result.Blocks) == 0 {
			return fmt.Errorf("enrichment: text-detected OCR requires blocks")
		}
		for _, block := range result.Blocks {
			if strings.TrimSpace(block.Text) == "" {
				return fmt.Errorf("enrichment: OCR block text is required")
			}
			if block.Language != "zh" && block.Language != "en" && block.Language != "und" {
				return fmt.Errorf("enrichment: invalid OCR language %q", block.Language)
			}
			if block.Confidence < 0 || block.Confidence > 1 {
				return fmt.Errorf("enrichment: OCR confidence out of range")
			}
		}
		return nil
	default:
		return fmt.Errorf("enrichment: invalid OCR status %q", result.Status)
	}
}

func ValidateReview(review Review) error {
	if strings.TrimSpace(review.Summary) == "" {
		return fmt.Errorf("enrichment: review summary is required")
	}
	for group := range review.Taxonomy {
		if _, ok := canonicalTaxonomy[group]; !ok {
			return fmt.Errorf("enrichment: unknown taxonomy group %q", group)
		}
	}
	for safety, decision := range review.Safety {
		if !isSafetyCheck(safety) {
			return fmt.Errorf("enrichment: unknown safety check %q", safety)
		}
		if decision != SafetyPass && decision != SafetyReject && decision != SafetyUncertain {
			return fmt.Errorf("enrichment: invalid safety decision %q", decision)
		}
	}
	for _, safety := range safetyChecks {
		if _, ok := review.Safety[safety]; !ok {
			return fmt.Errorf("enrichment: missing safety check %q", safety)
		}
	}
	for _, dimension := range scoreDimensions {
		score, ok := review.Scores[dimension]
		if !ok {
			return fmt.Errorf("enrichment: missing score %q", dimension)
		}
		if score.Value < 0 || score.Value > 100 || score.Confidence < 0 || score.Confidence > 1 {
			return fmt.Errorf("enrichment: score %q is out of range", dimension)
		}
		if strings.TrimSpace(score.Evidence) == "" {
			return fmt.Errorf("enrichment: score %q requires evidence", dimension)
		}
	}
	for dimension := range review.Scores {
		if !isScoreDimension(dimension) {
			return fmt.Errorf("enrichment: unknown score %q", dimension)
		}
	}
	return nil
}

func Evaluate(review Review) (Scorecard, error) {
	if err := ValidateReview(review); err != nil {
		return Scorecard{}, err
	}
	card := Scorecard{RubricVersion: RubricVersion, MinimumConfidence: 1, EvaluatedAt: time.Now().UTC()}
	for _, safety := range safetyChecks {
		switch review.Safety[safety] {
		case SafetyReject:
			card.RejectionCode = RejectionSafetyRejected
			return card, nil
		case SafetyUncertain:
			card.RejectionCode = RejectionSafetyUncertain
			return card, nil
		}
	}
	weights := map[string]float64{ScoreTechnical: .15, ScoreComposition: .25, ScoreLight: .15, ScoreColor: .15, ScoreNarrative: .20, ScoreOriginality: .10}
	for _, dimension := range scoreDimensions {
		score := review.Scores[dimension]
		card.Total += weights[dimension] * score.Value
		if score.Confidence < card.MinimumConfidence {
			card.MinimumConfidence = score.Confidence
		}
	}
	card.Total = math.Round(card.Total*100) / 100
	if card.MinimumConfidence < .70 {
		card.RejectionCode = RejectionLowConfidence
		return card, nil
	}
	if card.Total < 60 {
		card.RejectionCode = RejectionLowScore
		return card, nil
	}
	card.Passed = true
	card.RecommendationEligible = card.Total >= 78
	return card, nil
}

func ProjectedTaxonomy(review Review) map[string][]string {
	projected := make(map[string][]string, len(review.Taxonomy))
	for group, slugs := range review.Taxonomy {
		allowed, ok := canonicalTaxonomy[group]
		if !ok {
			continue
		}
		for _, slug := range slugs {
			if _, ok := allowed[slug]; ok {
				projected[group] = append(projected[group], slug)
			}
		}
	}
	return projected
}

func isSafetyCheck(value string) bool {
	for _, check := range safetyChecks {
		if value == check {
			return true
		}
	}
	return false
}

func isScoreDimension(value string) bool {
	for _, dimension := range scoreDimensions {
		if value == dimension {
			return true
		}
	}
	return false
}
