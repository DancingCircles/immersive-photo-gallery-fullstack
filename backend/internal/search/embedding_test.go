package search

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPEmbeddingProviderEmbedsText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/embeddings" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatalf("request = %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"data":[{"embedding":[0.1,0.2,0.3]}]}`))
	}))
	defer server.Close()
	provider, err := NewHTTPEmbeddingProvider(server.URL, "test", "embedding-test", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	vector, err := provider.Embed(context.Background(), "blue night")
	if err != nil || len(vector) != 3 {
		t.Fatalf("Embed() = %#v, %v", vector, err)
	}
}

func TestHTTPMultimodalEmbeddingProviderEmbedsTextAndImage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/multimodal" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatalf("request = %s auth=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		var request struct {
			Input struct {
				Contents []map[string]string `json:"contents"`
			} `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if len(request.Input.Contents) != 1 {
			t.Fatalf("contents = %#v", request.Input.Contents)
		}
		_, _ = w.Write([]byte(`{"output":{"embeddings":[{"type":"image","embedding":[0.4,0.5,0.6]}]}}`))
	}))
	defer server.Close()
	provider, err := NewHTTPMultimodalEmbeddingProvider(server.URL+"/multimodal", "test", "tongyi-embedding-vision-flash", server.Client())
	if err != nil {
		t.Fatal(err)
	}
	textVector, err := provider.Embed(context.Background(), "blue night")
	if err != nil || len(textVector) != 3 {
		t.Fatalf("Embed() = %#v, %v", textVector, err)
	}
	imageVector, err := provider.EmbedImage(context.Background(), []byte("fake-image"), "image/jpeg")
	if err != nil || len(imageVector) != 3 {
		t.Fatalf("EmbedImage() = %#v, %v", imageVector, err)
	}
}
