package enrichment

import "testing"

func TestValidateOCRAcceptsNoTextOnlyWithNoBlocks(t *testing.T) {
	if err := ValidateOCR(OCRResult{Status: NoTextDetected}); err != nil {
		t.Fatalf("ValidateOCR(no text) error = %v", err)
	}
	invalid := OCRResult{Status: NoTextDetected, Blocks: []TextBlock{{Text: "sale", Language: "en", Confidence: 0.9}}}
	if err := ValidateOCR(invalid); err == nil {
		t.Fatal("ValidateOCR(no text with blocks) succeeded")
	}
}

func TestEvaluateCalculatesWeightedScoreAndPassesQualifiedReview(t *testing.T) {
	review := validReview()
	review.Scores[ScoreComposition] = Score{Value: 60, Confidence: 0.8, Evidence: "Strong diagonal framing leads to the subject."}

	card, err := Evaluate(review)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if card.Total != 75 {
		t.Fatalf("total = %.2f, want 75.00", card.Total)
	}
	if !card.Passed || card.RejectionCode != "" {
		t.Fatalf("card = %+v, want passed card", card)
	}
	if card.RecommendationEligible {
		t.Fatal("recommendation eligibility = true, want false below 78")
	}
}

func TestEvaluateFailsClosedForUncertainSyntheticImage(t *testing.T) {
	review := validReview()
	review.Safety[SafetySyntheticImage] = SafetyUncertain

	card, err := Evaluate(review)
	if err != nil {
		t.Fatalf("Evaluate() error = %v", err)
	}
	if card.Passed || card.RejectionCode != RejectionSafetyUncertain {
		t.Fatalf("card = %+v, want uncertain-safety rejection", card)
	}
}

func TestValidateReviewRejectsMissingEvidenceAndUnknownSafety(t *testing.T) {
	missingEvidence := validReview()
	missingEvidence.Scores[ScoreTechnical] = Score{Value: 80, Confidence: 0.8}
	if err := ValidateReview(missingEvidence); err == nil {
		t.Fatal("ValidateReview(missing evidence) succeeded")
	}

	unknownSafety := validReview()
	unknownSafety.Safety["unknown"] = SafetyPass
	if err := ValidateReview(unknownSafety); err == nil {
		t.Fatal("ValidateReview(unknown safety) succeeded")
	}
}

func validReview() Review {
	scores := map[string]Score{}
	for _, dimension := range scoreDimensions {
		scores[dimension] = Score{Value: 80, Confidence: 0.8, Evidence: "The image clearly supports this assessment."}
	}
	safety := map[string]SafetyDecision{}
	for _, check := range safetyChecks {
		safety[check] = SafetyPass
	}
	return Review{
		Taxonomy: map[string][]string{"subject": {"nature"}, "composition": {"leading-lines"}, "color": {"muted"}, "light": {"natural"}, "view": {"wide"}, "orientation": {"landscape"}},
		Safety:   safety,
		Scores:   scores,
		Summary:  "A carefully composed landscape photograph.",
	}
}
