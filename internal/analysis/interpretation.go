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

// Interpretation is the Chinese editorial copy shown beside a work while the
// original source title and description remain available as provenance.
type Interpretation struct {
	Content              string
	LocalizedTitle       string
	LocalizedDescription string
}

// WriteInterpretation turns independently stored visual evidence into the
// public composition reading. It intentionally has no image parameter.
func WriteInterpretation(ctx context.Context, client TextClient, title, sourceDescription string, rubric ModelResult) (Interpretation, error) {
	if client == nil {
		return Interpretation{}, fmt.Errorf("analysis: text client is required")
	}
	evidence, err := json.Marshal(rubric)
	if err != nil {
		return Interpretation{}, fmt.Errorf("analysis: encode visual evidence: %w", err)
	}
	prompt := fmt.Sprintf(`你是摄影编辑。请将下列标题和来源说明忠实译为简体中文，并根据“可见画面证据”写一段 140 到 260 字中文作品解读。标题应简洁，不超过 60 个汉字；来源说明只翻译已有事实。作品解读只写构图分析：主体位置、视觉动线、前中后景或留白、光线色彩和画面节奏。不得编造地点、时间、器材、作者意图或未被证据支持的事实；不要给分数、不要 Markdown。返回 JSON：{"localizedTitle":"","localizedDescription":"","content":""}。
标题：%s
来源说明：%s
可见画面证据：%s`, strings.TrimSpace(title), strings.TrimSpace(sourceDescription), string(evidence))
	raw, err := client.Generate(ctx, prompt)
	if err != nil {
		return Interpretation{}, err
	}
	var result struct {
		Content              string `json:"content"`
		LocalizedTitle       string `json:"localizedTitle"`
		LocalizedDescription string `json:"localizedDescription"`
	}
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return Interpretation{}, fmt.Errorf("analysis: decode interpretation: %w", err)
	}
	interpretation := Interpretation{
		Content:              strings.TrimSpace(result.Content),
		LocalizedTitle:       strings.TrimSpace(result.LocalizedTitle),
		LocalizedDescription: strings.TrimSpace(result.LocalizedDescription),
	}
	length := len([]rune(interpretation.Content))
	if length < 140 || length > 260 {
		return Interpretation{}, ErrInvalidResult
	}
	if interpretation.LocalizedTitle == "" || len([]rune(interpretation.LocalizedTitle)) > 60 {
		return Interpretation{}, ErrInvalidResult
	}
	if strings.TrimSpace(sourceDescription) != "" && interpretation.LocalizedDescription == "" {
		return Interpretation{}, ErrInvalidResult
	}
	return interpretation, nil
}
