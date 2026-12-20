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
		if !strings.Contains(string(body), "data:image/jpeg;base64,aW1hZ2U=") || !strings.Contains(string(body), "subjectNarrative") || !strings.Contains(string(body), `"model":"deepseek-v4-flash-vision-exp"`) || !strings.Contains(string(body), `"thinking":{"type":"disabled"}`) || !strings.Contains(string(body), `"max_tokens":1800`) {
			t.Fatalf("request body = %s", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"ocr\":\"SIGN\",\"tags\":[\"city\",\"night\",\"blue\"],\"confidence\":0.8,\"composition\":{\"score\":80,\"reason\":\"平衡\"},\"lightColor\":{\"score\":70,\"reason\":\"统一\"},\"technical\":{\"score\":60,\"reason\":\"清晰\"},\"subjectNarrative\":{\"score\":90,\"reason\":\"主体\"},\"novelty\":{\"score\":50,\"reason\":\"自然\"},\"editingFinish\":{\"score\":75,\"reason\":\"克制\"}}"}}]}`))
	}))
	defer server.Close()
	client, err := NewDeepSeekVisionClient(server.URL, "key", "deepseek-v4-flash-vision-exp", server.Client())
	if err != nil {
		t.Fatal(err)
	}

	result, err := client.Analyze(context.Background(), Image{Bytes: []byte("image"), ContentType: "image/jpeg"})

	if err != nil || result.OCR != "SIGN" || result.Confidence != .8 || result.SubjectNarrative.Score != 90 {
		t.Fatalf("Analyze = %+v, %v", result, err)
	}
}

func TestDeepSeekVisionClientCuratesBeforeIngestion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "普通大头照") || !strings.Contains(string(body), "data:image/jpeg;base64,aW1hZ2U=") {
			t.Fatalf("request body = %s", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"accepted\":false,\"reason\":\"普通大头照，缺少环境和创作表达\"}"}}]}`))
	}))
	defer server.Close()
	client, err := NewDeepSeekVisionClient(server.URL, "key", "deepseek-v4-flash-vision-exp", server.Client())
	if err != nil {
		t.Fatal(err)
	}

	result, err := client.Curate(context.Background(), Image{Bytes: []byte("image"), ContentType: "image/jpeg"})

	if err != nil || result.Accepted || !strings.Contains(result.Reason, "普通大头照") {
		t.Fatalf("Curate = %+v, %v", result, err)
	}
}

func TestDeepSeekVisionClientAssessesAdmissionAndRubricTogether(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(body), "accepted") || !strings.Contains(string(body), "普通大头照") || !strings.Contains(string(body), "subjectNarrative") {
			t.Fatalf("request body = %s", body)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"accepted\":true,\"reason\":\"环境叙事完整\",\"ocr\":\"SIGN\",\"tags\":[\"山脉\",\"沙漠\",\"日落\"],\"confidence\":0.8,\"composition\":{\"score\":80,\"reason\":\"平衡\"},\"lightColor\":{\"score\":70,\"reason\":\"统一\"},\"technical\":{\"score\":60,\"reason\":\"清晰\"},\"subjectNarrative\":{\"score\":90,\"reason\":\"主体\"},\"novelty\":{\"score\":50,\"reason\":\"自然\"},\"editingFinish\":{\"score\":75,\"reason\":\"克制\"}}"}}]}`))
	}))
	defer server.Close()
	client, err := NewDeepSeekVisionClient(server.URL, "key", "deepseek-v4-flash-vision-exp", server.Client())
	if err != nil {
		t.Fatal(err)
	}

	result, err := client.Assess(context.Background(), Image{Bytes: []byte("image"), ContentType: "image/jpeg"})

	if err != nil || !result.Accepted || result.SubjectNarrative.Score != 90 || result.Reason != "环境叙事完整" {
		t.Fatalf("Assess = %+v, %v", result, err)
	}
}
