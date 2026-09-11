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
		OCR: "GALLERY", Tags: []string{"architecture", "night", "blue"}, Commentary: strings.Repeat("冷色灯光把建筑的节奏和夜晚的静谧连在一起，线条向远处延伸并形成稳定的空间层次。", 3),
		VisualImpact: Criterion{Score: 90, Reason: "氛围明确"}, Composition: Criterion{Score: 80, Reason: "线条引导"},
		LightColor: Criterion{Score: 70, Reason: "色彩统一"}, Technical: Criterion{Score: 60, Reason: "细节尚可"}, Novelty: Criterion{Score: 50, Reason: "视角自然"},
	}}
	service, err := NewService(client, repository)
	if err != nil {
		t.Fatal(err)
	}

	result, err := service.Analyze(context.Background(), "work-1", Image{Bytes: []byte("image"), ContentType: "image/jpeg"})
	if err != nil {
		t.Fatalf("Analyze: %v", err)
	}
	if result.QualityScore != 75 {
		t.Fatalf("QualityScore = %v, want 75", result.QualityScore)
	}
	if repository.saved.WorkID != "work-1" || repository.saved.Result.OCR != "GALLERY" {
		t.Fatalf("saved = %+v", repository.saved)
	}
	if len(repository.saved.Result.Tags) != 3 {
		t.Fatalf("tags = %+v", repository.saved.Result.Tags)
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

func TestServiceAcceptsDetailedCompositionCommentary(t *testing.T) {
	repository := &recordingRepository{}
	commentary := strings.Repeat("前景以路径引向远山，主体与留白形成稳定层次。", 5)
	service, err := NewService(fakeClient{result: ModelResult{
		Tags: []string{"landscape", "mountain", "path"}, Commentary: commentary,
		VisualImpact: Criterion{Score: 90, Reason: "空间感清晰"}, Composition: Criterion{Score: 80, Reason: "路径引导"},
		LightColor: Criterion{Score: 70, Reason: "冷暖平衡"}, Technical: Criterion{Score: 60, Reason: "细节完整"}, Novelty: Criterion{Score: 50, Reason: "视角自然"},
	}}, repository)
	if err != nil {
		t.Fatal(err)
	}

	result, err := service.Analyze(context.Background(), "work-1", Image{Bytes: []byte("image"), ContentType: "image/jpeg"})
	if err != nil || result.Commentary != commentary {
		t.Fatalf("Analyze = %+v, %v", result, err)
	}
}

func TestPromptDefinesFiveCriteriaAndJSONContract(t *testing.T) {
	prompt := Prompt()
	for _, required := range []string{"视觉冲击与故事", "构图与主体", "光线与色彩", "技术完成度", "新鲜感", "构图层次", "AI 图像解读", "visualImpact", "composition", "lightColor", "technical", "novelty"} {
		if !strings.Contains(prompt, required) {
			t.Errorf("prompt missing %q", required)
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
