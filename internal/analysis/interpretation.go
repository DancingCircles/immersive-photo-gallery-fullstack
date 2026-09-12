package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// MultimodalTextClient is the provider boundary for editorial copy that must
// stay grounded in the original image rather than only in earlier metadata.
type MultimodalTextClient interface {
	GenerateImage(context.Context, string, Image) (string, error)
}

// Interpretation is the Chinese editorial copy and generation guidance shown
// beside a work. The prompts are an analysis of the image, not a claim about
// the original author's hidden prompt.
type Interpretation struct {
	Content              string `json:"content"`
	LocalizedTitle       string `json:"localizedTitle"`
	LocalizedDescription string `json:"localizedDescription"`
	PromptZH             string `json:"promptZh"`
	PromptEN             string `json:"promptEn"`
	NegativePrompt       string `json:"negativePrompt"`
}

// WriteInterpretation asks the vision model to produce both professional
// photographic reading and generation-ready prompts from the actual pixels.
func WriteInterpretation(ctx context.Context, client MultimodalTextClient, image Image, title, sourceDescription string, rubric ModelResult) (Interpretation, error) {
	if client == nil {
		return Interpretation{}, fmt.Errorf("analysis: multimodal text client is required")
	}
	if len(image.Bytes) == 0 || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(image.ContentType)), "image/") {
		return Interpretation{}, ErrInvalidResult
	}
	evidence, err := json.Marshal(rubric)
	if err != nil {
		return Interpretation{}, fmt.Errorf("analysis: encode visual evidence: %w", err)
	}
	raw, err := client.GenerateImage(ctx, InterpretationPrompt(title, sourceDescription, string(evidence)), image)
	if err != nil {
		return Interpretation{}, err
	}
	var result Interpretation
	if err := decodeStructuredJSON([]byte(raw), &result); err != nil {
		return Interpretation{}, &VisionOutputError{Err: fmt.Errorf("analysis: decode interpretation: %w", err)}
	}
	result.Content = strings.TrimSpace(result.Content)
	result.LocalizedTitle = strings.TrimSpace(result.LocalizedTitle)
	result.LocalizedDescription = strings.TrimSpace(result.LocalizedDescription)
	result.PromptZH = strings.TrimSpace(result.PromptZH)
	result.PromptEN = strings.TrimSpace(result.PromptEN)
	result.NegativePrompt = strings.TrimSpace(result.NegativePrompt)
	length := len([]rune(result.Content))
	if length < 140 || length > 260 || result.LocalizedTitle == "" || len([]rune(result.LocalizedTitle)) > 60 {
		return Interpretation{}, ErrInvalidResult
	}
	if strings.TrimSpace(sourceDescription) != "" && result.LocalizedDescription == "" {
		return Interpretation{}, ErrInvalidResult
	}
	if len([]rune(result.PromptZH)) < 20 || len([]rune(result.PromptZH)) > 4000 || len([]rune(result.PromptEN)) < 20 || len([]rune(result.PromptEN)) > 4000 || len([]rune(result.NegativePrompt)) > 1600 {
		return Interpretation{}, ErrInvalidResult
	}
	return result, nil
}

// InterpretationPrompt is our own photography-focused prompt contract. It
// borrows the useful observable behavior of image-to-prompt tools while
// keeping the wording and output schema owned by this project.
func InterpretationPrompt(title, sourceDescription, evidence string) string {
	return fmt.Sprintf(`你是资深摄影编辑与视觉提示词设计师。图片像素是唯一的视觉事实来源；不要猜测原作者隐藏的提示词，也不要把标题、来源说明或模型评分当成图片中不存在的事实。先默默观察整张图片，再严格返回 JSON，不要 Markdown、不要解释 JSON 以外的内容。

请完成两项工作：
一、写专业摄影解读 content，使用 140-260 个简体中文汉字，形成一段完整、克制、可读的编辑文字。必须从摄影角度具体讨论：主体及其关系、画面结构与裁切、视觉动线和重心、前中后景或负空间、光线方向与质感、色彩与明暗层次、瞬间/节奏/叙事，以及技术完成度或观看距离（只有图片确实支持时才写）。可使用“三分法、引导线、框景、对称、重复、负空间、景深、色温、动态范围”等术语，但不能为了显得专业而套用。不要写分数，不要编造地点、时间、器材、作者意图或不可见的故事。
二、生成可用于文生图/图生图的提示词。promptZh 和 promptEn 都必须是连续、可直接复制的生成描述，不加字段标签，不写“这张图片展示了”。准确保留主体数量与外观、空间位置、视角、构图比例、裁切、前后景、颜色分布、光线、材质/媒介、细节密度和整体气质；只写图中能观察到的内容，不擅自添加相机型号、镜头、焦段或艺术家名字。两条提示词末尾都要明确写出画面宽高比。negativePrompt 只列出可能破坏该画面的通用生成瑕疵（如额外主体、重复物体、畸形、错误文字、水印、过度锐化），不得排除图片中已经存在的主体或特征。

标题：%s
来源说明（只能忠实翻译已有事实）：%s
评分阶段提供的视觉证据（仅作辅助，若与图片不一致以图片为准）：%s

返回且只返回以下 JSON：{"localizedTitle":"","localizedDescription":"","content":"","promptZh":"","promptEn":"","negativePrompt":""}`, strings.TrimSpace(title), strings.TrimSpace(sourceDescription), evidence)
}
