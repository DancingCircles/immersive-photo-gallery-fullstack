package analysis

import (
	"context"
	"strings"
	"testing"
)

func TestWriteInterpretationUsesOriginalImage(t *testing.T) {
	client := &multimodalClient{response: `{"localizedTitle":"山谷","localizedDescription":"来源说明","content":"` + strings.Repeat("画面以斜向路径引导视线，近景的纹理与远处的山体形成清晰层次；主体落在右侧三分线附近，留白让云层和明暗变化获得呼吸空间。冷灰色天空压低整体色温，绿色坡地提供稳定的中间调，光线没有夸张对比，却让视线沿着河谷缓慢移动，画面因此呈现出安静而有秩序的节奏。", 2) + `","promptZh":"山谷中的道路与云层，层次分明，柔和自然光，横构图，宽高比 3:2","promptEn":"A valley road beneath layered clouds, clear depth, soft natural light, landscape composition, aspect ratio 3:2","negativePrompt":"额外主体、重复物体、错误文字、水印"}`}
	interpretation, err := WriteInterpretation(context.Background(), client, Image{Bytes: []byte("image"), ContentType: "image/jpeg"}, "Valley", "来源说明", ModelResult{Composition: Criterion{Score: 80, Reason: "路径引导"}})
	if err != nil {
		t.Fatalf("WriteInterpretation: %v", err)
	}
	if len([]rune(interpretation.Content)) < 140 || interpretation.LocalizedTitle != "山谷" || interpretation.LocalizedDescription != "来源说明" || interpretation.PromptZH == "" || !strings.Contains(client.prompt, "图片像素") || len(client.image.Bytes) == 0 {
		t.Fatalf("interpretation/prompt = %+v / %q", interpretation, client.prompt)
	}
}

type multimodalClient struct {
	response, prompt string
	image            Image
}

func (c *multimodalClient) GenerateImage(_ context.Context, prompt string, image Image) (string, error) {
	c.prompt = prompt
	c.image = image
	return c.response, nil
}
