package analysis

import (
	"context"
	"strings"
	"testing"
)

func TestWriteInterpretationUsesTextEvidenceWithoutImage(t *testing.T) {
	client := &textClient{response: `{"localizedTitle":"山谷","localizedDescription":"来源说明","content":"` + strings.Repeat("画面以斜向路径引导视线，近景的纹理与远处的山体形成清晰层次；主体落在右侧三分线附近，留白让云层和明暗变化获得呼吸空间。冷灰色天空压低整体色温，绿色坡地提供稳定的中间调，光线没有夸张对比，却让视线沿着河谷缓慢移动，画面因此呈现出安静而有秩序的节奏。", 2) + `"}`}
	interpretation, err := WriteInterpretation(context.Background(), client, "Valley", "来源说明", ModelResult{Composition: Criterion{Score: 80, Reason: "路径引导"}})
	if err != nil {
		t.Fatalf("WriteInterpretation: %v", err)
	}
	if len([]rune(interpretation.Content)) < 140 || interpretation.LocalizedTitle != "山谷" || interpretation.LocalizedDescription != "来源说明" || !strings.Contains(client.prompt, "可见画面证据") || strings.Contains(client.prompt, "data:image") {
		t.Fatalf("interpretation/prompt = %+v / %q", interpretation, client.prompt)
	}
}

type textClient struct{ response, prompt string }

func (c *textClient) Generate(_ context.Context, prompt string) (string, error) {
	c.prompt = prompt
	return c.response, nil
}
