package analysis

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

type TextClient interface {
	Generate(context.Context, string) (string, error)
}

// WriteInterpretation turns independently stored visual evidence into the
// public composition reading. It intentionally has no image parameter.
func WriteInterpretation(ctx context.Context, client TextClient, title, sourceDescription string, rubric ModelResult) (string, error) {
	if client == nil {
		return "", fmt.Errorf("analysis: text client is required")
	}
	evidence, err := json.Marshal(rubric)
	if err != nil {
		return "", fmt.Errorf("analysis: encode visual evidence: %w", err)
	}
	prompt := fmt.Sprintf(`你是摄影编辑。根据以下“可见画面证据”和来源说明写一段 140 到 260 字中文作品解读。只写构图分析：主体位置、视觉动线、前中后景或留白、光线色彩和画面节奏。不得编造地点、时间、器材、作者意图或未被证据支持的事实；不要给分数、不要 Markdown。返回 JSON：{"content":""}。
标题：%s
来源说明：%s
可见画面证据：%s`, strings.TrimSpace(title), strings.TrimSpace(sourceDescription), string(evidence))
	raw, err := client.Generate(ctx, prompt)
	if err != nil {
		return "", err
	}
	var result struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return "", fmt.Errorf("analysis: decode interpretation: %w", err)
	}
	content := strings.TrimSpace(result.Content)
	length := len([]rune(content))
	if length < 140 || length > 260 {
		return "", ErrInvalidResult
	}
	return content, nil
}
