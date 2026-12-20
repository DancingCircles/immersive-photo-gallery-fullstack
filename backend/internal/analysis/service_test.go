package analysis

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestServiceCalculatesWeightedScoreAndSavesResult(t *testing.T) {
	repository := &recordingRepository{}
	client := fakeClient{result: ModelResult{
		OCR: "GALLERY", Tags: []string{"architecture", "night", "blue"}, Confidence: .82,
		Composition: Criterion{Score: 80, Reason: "线条引导"}, LightColor: Criterion{Score: 70, Reason: "色彩统一"}, Technical: Criterion{Score: 60, Reason: "细节尚可"}, SubjectNarrative: Criterion{Score: 90, Reason: "主体明确"}, Novelty: Criterion{Score: 50, Reason: "视角自然"}, EditingFinish: Criterion{Score: 75, Reason: "处理克制"},
	}}
	service, err := NewService(client, repository)
	if err != nil {
		t.Fatal(err)
	}

	result, err := service.Analyze(context.Background(), "work-1", Image{Bytes: []byte("image"), ContentType: "image/jpeg"})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if result.QualityScore != 72.55 {
		t.Fatalf("QualityScore = %v, want 72.55", result.QualityScore)
	}
	if repository.saved.WorkID != "work-1" || repository.saved.Result.OCR != "GALLERY" {
		t.Fatalf("saved = %+v", repository.saved)
	}
	if len(repository.saved.Result.Tags) != 3 {
		t.Fatalf("tags = %+v", repository.saved.Result.Tags)
	}
	if result.Confidence != .82 {
		t.Fatalf("Confidence = %v, want .82", result.Confidence)
	}
}

func TestServiceRejectsInvalidModelResultWithoutSaving(t *testing.T) {
	repository := &recordingRepository{}
	service, err := NewService(fakeClient{result: ModelResult{Tags: []string{"only-one"}}}, repository)
	if err != nil {
		t.Fatal(err)
	}

	_, err = service.Analyze(context.Background(), "work-1", Image{Bytes: []byte("image"), ContentType: "image/jpeg"})
	if !errors.Is(err, ErrInvalidResult) {
		t.Fatalf("Analyze error = %v, want invalid result", err)
	}
	if repository.saved.WorkID != "" {
		t.Fatalf("unexpected saved result = %+v", repository.saved)
	}
}

func TestServiceAcceptsVisibleScoringEvidence(t *testing.T) {
	repository := &recordingRepository{}
	service, err := NewService(fakeClient{result: ModelResult{
		Tags: []string{"landscape", "mountain", "path"}, Confidence: .9,
		Composition: Criterion{Score: 80, Reason: "路径引导"}, LightColor: Criterion{Score: 70, Reason: "冷暖平衡"}, Technical: Criterion{Score: 60, Reason: "细节完整"}, SubjectNarrative: Criterion{Score: 90, Reason: "空间感清晰"}, Novelty: Criterion{Score: 50, Reason: "视角自然"}, EditingFinish: Criterion{Score: 75, Reason: "处理自然"},
	}}, repository)
	if err != nil {
		t.Fatal(err)
	}

	result, err := service.Analyze(context.Background(), "work-1", Image{Bytes: []byte("image"), ContentType: "image/jpeg"})
	if err != nil || !strings.Contains(result.Rubric.Composition.Reason, "路径") {
		t.Fatalf("Analyze = %+v, %v", result, err)
	}
}

func TestPromptDefinesSixCriteriaAndJSONContract(t *testing.T) {
	prompt := Prompt()
	for _, required := range []string{"构图", "光线与色彩", "技术完成度", "主体与叙事", "新鲜感", "后期与完成度", "confidence", "composition", "lightColor", "technical", "subjectNarrative", "editingFinish"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("prompt missing %q", required)
		}
	}
}

func TestCurationPromptProtectsAuthoredPortraitureAndRejectsOrdinaryHeadshots(t *testing.T) {
	prompt := CurationPrompt()
	for _, required := range []string{"人物都可以入选", "普通大头照", "单纯摆拍写真", "孤立昆虫/蚂蝗", "accepted", "reason"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("curation prompt missing %q", required)
		}
	}
}

type fakeClient struct {
	result ModelResult
	err    error
}

func (f fakeClient) Analyze(context.Context, Image) (ModelResult, error) { return f.result, f.err }

type savedResult struct {
	WorkID string
	Result Result
}
type recordingRepository struct{ saved savedResult }

func (r *recordingRepository) Save(_ context.Context, workID string, result Result) error {
	r.saved = savedResult{workID, result}
	return nil
}
