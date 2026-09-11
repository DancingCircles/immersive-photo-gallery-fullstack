package analysis

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeepSeekVisionClientPostsImageWithNonThinkingModeAndDecodesFixedJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" {
			t.Fatalf("Authorization = %q", r.Header.Get("Authorization"))
		}
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "data:image/jpeg;base64,aW1hZ2U=") || !strings.Contains(string(body), "visualImpact") || !strings.Contains(string(body), `"model":"deepseek-v4-flash-vision-exp"`) || !strings.Contains(string(body), `"thinking":{"type":"disabled"}`) {
			t.Fatalf("request body = %s", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ocr\":\"SIGN\",\"tags\":[\"city\",\"night\",\"blue\"],\"commentary\":\"夜色里的城市节奏清晰。\",\"visualImpact\":{\"score\":90,\"reason\":\"有氛围\"},\"composition\":{\"score\":80,\"reason\":\"平衡\"},\"lightColor\":{\"score\":70,\"reason\":\"统一\"},\"technical\":{\"score\":60,\"reason\":\"清晰\"},\"novelty\":{\"score\":50,\"reason\":\"自然\"}}"}}]}`))
	}))
	defer server.Close()
	client, err := NewDeepSeekVisionClient(server.URL, "key", "deepseek-v4-flash-vision-exp", server.Client())
	if err != nil {
		t.Fatal(err)
	}

	result, err := client.Analyze(context.Background(), Image{Bytes: []byte("image"), ContentType: "image/jpeg"})

	if err != nil || result.OCR != "SIGN" || result.VisualImpact.Score != 90 {
		t.Fatalf("Analyze = %+v, %v", result, err)
	}
}
