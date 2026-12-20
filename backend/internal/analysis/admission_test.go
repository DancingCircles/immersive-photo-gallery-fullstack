package analysis

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/DancingCircles/immersive-photo-gallery-api/internal/ingestion"
)

func TestAdmissionCuratorPersistsAcceptedResultAfterWorkExists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preview.webp")
	if err := os.WriteFile(path, []byte("preview"), 0o600); err != nil {
		t.Fatal(err)
	}
	repository := &recordingAdmissionRepository{}
	curator, err := NewAdmissionCurator(admissionClient{result: acceptedAdmissionResult()}, repository)
	if err != nil {
		t.Fatal(err)
	}

	decision, err := curator.Review(context.Background(), path, "image/webp")
	if err != nil || !decision.Accepted || decision.ReviewToken == "" {
		t.Fatalf("Review = %+v, %v", decision, err)
	}
	if err := curator.Persist(context.Background(), "work-1", decision); err != nil {
		t.Fatalf("Persist() error = %v", err)
	}
	if repository.workID != "work-1" || repository.result.QualityScore == 0 {
		t.Fatalf("saved result = %+v", repository)
	}
	if err := curator.Persist(context.Background(), "work-1", decision); err == nil {
		t.Fatal("Persist() succeeded twice for a consumed review token")
	}
}

func TestAdmissionCuratorRejectsWithoutRetainingScore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "preview.webp")
	if err := os.WriteFile(path, []byte("preview"), 0o600); err != nil {
		t.Fatal(err)
	}
	repository := &recordingAdmissionRepository{}
	curator, err := NewAdmissionCurator(admissionClient{result: AdmissionResult{Accepted: false, Reason: "普通大头照"}}, repository)
	if err != nil {
		t.Fatal(err)
	}

	decision, err := curator.Review(context.Background(), path, "image/webp")
	if err != nil || decision.Accepted || decision.ReviewToken != "" {
		t.Fatalf("Review = %+v, %v", decision, err)
	}
	curator.Discard(decision)
	if repository.workID != "" {
		t.Fatalf("rejected image was saved as %q", repository.workID)
	}
}

type admissionClient struct{ result AdmissionResult }

func (c admissionClient) Assess(context.Context, Image) (AdmissionResult, error) {
	return c.result, nil
}

type recordingAdmissionRepository struct {
	workID string
	result Result
}

func (r *recordingAdmissionRepository) Save(_ context.Context, workID string, result Result) error {
	r.workID, r.result = workID, result
	return nil
}

func acceptedAdmissionResult() AdmissionResult {
	return AdmissionResult{Accepted: true, Reason: "具有完整环境叙事", ModelResult: ModelResult{
		Tags: []string{"山脉", "沙漠", "日落"}, Confidence: .9,
		Composition: Criterion{Score: 80, Reason: "层次清晰"}, LightColor: Criterion{Score: 75, Reason: "色彩统一"},
		Technical: Criterion{Score: 70, Reason: "细节完整"}, SubjectNarrative: Criterion{Score: 90, Reason: "主题明确"},
		Novelty: Criterion{Score: 65, Reason: "视角鲜明"}, EditingFinish: Criterion{Score: 85, Reason: "处理克制"},
	}}
}

var _ ingestion.CombinedAdmissionGate = (*AdmissionCurator)(nil)
