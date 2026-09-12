package analysis

import "testing"

func TestDecodeStructuredJSONAcceptsFencedModelOutput(t *testing.T) {
	var result struct {
		Title string `json:"title"`
	}
	if err := decodeStructuredJSON([]byte("模型输出如下：\n```json\n{\"title\":\"山谷\"}\n```"), &result); err != nil {
		t.Fatalf("decodeStructuredJSON: %v", err)
	}
	if result.Title != "山谷" {
		t.Fatalf("title = %q, want 山谷", result.Title)
	}
}

func TestDecodeStructuredJSONRejectsMissingObject(t *testing.T) {
	var result map[string]string
	if err := decodeStructuredJSON([]byte("暂无可用 JSON"), &result); err == nil {
		t.Fatal("decodeStructuredJSON accepted output without a JSON object")
	}
}
