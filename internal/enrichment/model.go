// Package enrichment contains the auditable AI enrichment rules for draft works.
package enrichment

import "time"

const RubricVersion = "photography-curator/v1"

type OCRStatus string

const (
	TextDetected   OCRStatus = "text_detected"
	NoTextDetected OCRStatus = "no_text_detected"
)

type TextBlock struct {
	Text       string  `json:"text"`
	Language   string  `json:"language"`
	Confidence float64 `json:"confidence"`
}

type OCRResult struct {
	Status OCRStatus   `json:"status"`
	Blocks []TextBlock `json:"blocks"`
}

type SafetyDecision string

const (
	SafetyPass      SafetyDecision = "pass"
	SafetyReject    SafetyDecision = "reject"
	SafetyUncertain SafetyDecision = "uncertain"
)

const (
	SafetySexualContent  = "sexual_content"
	SafetySevereGore     = "severe_gore"
	SafetyAdvertisement  = "advertisement"
	SafetyMeme           = "meme"
	SafetyScreenshot     = "screenshot"
	SafetyHeavyWatermark = "heavy_watermark"
	SafetySyntheticImage = "synthetic_image"
)

const (
	ScoreTechnical   = "technical_integrity"
	ScoreComposition = "composition_intent"
	ScoreLight       = "light_tonal_control"
	ScoreColor       = "color_coherence"
	ScoreNarrative   = "visual_narrative_impact"
	ScoreOriginality = "originality_learning_value"
)

var scoreDimensions = []string{ScoreTechnical, ScoreComposition, ScoreLight, ScoreColor, ScoreNarrative, ScoreOriginality}
var safetyChecks = []string{SafetySexualContent, SafetySevereGore, SafetyAdvertisement, SafetyMeme, SafetyScreenshot, SafetyHeavyWatermark, SafetySyntheticImage}

type Score struct {
	Value      float64  `json:"score"`
	Confidence float64  `json:"confidence"`
	Evidence   string   `json:"evidence"`
	Defects    []string `json:"defects"`
}

type Review struct {
	Taxonomy map[string][]string       `json:"taxonomy"`
	Safety   map[string]SafetyDecision `json:"safety"`
	Scores   map[string]Score          `json:"scores"`
	Summary  string                    `json:"summary"`
}

type Scorecard struct {
	RubricVersion          string
	Total                  float64
	MinimumConfidence      float64
	Passed                 bool
	RecommendationEligible bool
	RejectionCode          string
	EvaluatedAt            time.Time
}

const (
	RejectionSafetyRejected  = "SAFETY_REJECTED"
	RejectionSafetyUncertain = "SAFETY_UNCERTAIN"
	RejectionLowScore        = "LOW_SCORE"
	RejectionLowConfidence   = "LOW_CONFIDENCE"
)
