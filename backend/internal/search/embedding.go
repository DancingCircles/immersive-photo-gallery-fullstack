package search

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// EmbeddingProvider turns searchable text into a dense vector. It is kept
// behind a small interface so providers can be swapped without changing API
// or database search behavior.
type EmbeddingProvider interface {
	Embed(context.Context, string) ([]float32, error)
}

// ImageEmbeddingProvider is implemented by providers that put image and text
// inputs into the same vector space. The worker uses it to index the actual
// image bytes while the API uses Embed for a user's text query.
type ImageEmbeddingProvider interface {
	EmbedImage(context.Context, []byte, string) ([]float32, error)
}

// NamedEmbeddingProvider lets the indexer avoid recomputing vectors that were
// already produced by the same model after a routine worker restart.
type NamedEmbeddingProvider interface {
	EmbeddingModel() string
}

type HTTPEmbeddingProvider struct {
	baseURL string
	apiKey  string
	model   string
	client  *http.Client
}

func NewHTTPEmbeddingProvider(baseURL, apiKey, model string, client *http.Client) (*HTTPEmbeddingProvider, error) {
	if strings.TrimSpace(baseURL) == "" || strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("search: embedding base URL and model are required")
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &HTTPEmbeddingProvider{baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"), apiKey: strings.TrimSpace(apiKey), model: strings.TrimSpace(model), client: client}, nil
}

func (p *HTTPEmbeddingProvider) Embed(ctx context.Context, text string) ([]float32, error) {
	payload, err := json.Marshal(map[string]any{"model": p.model, "input": text})
	if err != nil {
		return nil, fmt.Errorf("search: encode embedding request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/embeddings", bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("search: create embedding request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("search: embedding request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("search: embedding response status %s", response.Status)
	}
	var decoded struct {
		Data []struct {
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
	}
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("search: decode embedding response: %w", err)
	}
	if len(decoded.Data) == 0 || len(decoded.Data[0].Embedding) == 0 {
		return nil, fmt.Errorf("search: embedding response contains no vector")
	}
	return decoded.Data[0].Embedding, nil
}

func (p *HTTPEmbeddingProvider) EmbeddingModel() string { return p.model }

// HTTPMultimodalEmbeddingProvider calls the DashScope multimodal embedding
// endpoint. Its Embed and EmbedImage methods intentionally share the same
// model so text-to-image similarity is meaningful.
type HTTPMultimodalEmbeddingProvider struct {
	endpoint string
	apiKey   string
	model    string
	client   *http.Client
}

func NewHTTPMultimodalEmbeddingProvider(endpoint, apiKey, model string, client *http.Client) (*HTTPMultimodalEmbeddingProvider, error) {
	if strings.TrimSpace(endpoint) == "" || strings.TrimSpace(model) == "" {
		return nil, fmt.Errorf("search: multimodal embedding endpoint and model are required")
	}
	if client == nil {
		client = http.DefaultClient
	}
	return &HTTPMultimodalEmbeddingProvider{
		endpoint: strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		apiKey:   strings.TrimSpace(apiKey),
		model:    strings.TrimSpace(model),
		client:   client,
	}, nil
}

func (p *HTTPMultimodalEmbeddingProvider) Embed(ctx context.Context, text string) ([]float32, error) {
	return p.embedContents(ctx, []map[string]string{{"text": text}})
}

func (p *HTTPMultimodalEmbeddingProvider) EmbeddingModel() string { return p.model }

func (p *HTTPMultimodalEmbeddingProvider) EmbedImage(ctx context.Context, data []byte, contentType string) ([]float32, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("search: image embedding input is empty")
	}
	if strings.TrimSpace(contentType) == "" {
		contentType = http.DetectContentType(data)
	}
	if !strings.HasPrefix(strings.ToLower(contentType), "image/") {
		return nil, fmt.Errorf("search: image embedding content type %q is not an image", contentType)
	}
	dataURI := "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(data)
	return p.embedContents(ctx, []map[string]string{{"image": dataURI}})
}

func (p *HTTPMultimodalEmbeddingProvider) embedContents(ctx context.Context, contents []map[string]string) ([]float32, error) {
	payload, err := json.Marshal(map[string]any{
		"model": p.model,
		"input": map[string]any{"contents": contents},
	})
	if err != nil {
		return nil, fmt.Errorf("search: encode multimodal embedding request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("search: create multimodal embedding request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		request.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("search: multimodal embedding request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < http.StatusOK || response.StatusCode >= http.StatusMultipleChoices {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return nil, fmt.Errorf("search: multimodal embedding response status %s: %s", response.Status, strings.TrimSpace(string(body)))
	}
	var decoded struct {
		Output struct {
			Embeddings []struct {
				Embedding []float32 `json:"embedding"`
			} `json:"embeddings"`
		} `json:"output"`
	}
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		return nil, fmt.Errorf("search: decode multimodal embedding response: %w", err)
	}
	if len(decoded.Output.Embeddings) == 0 || len(decoded.Output.Embeddings[0].Embedding) == 0 {
		return nil, fmt.Errorf("search: multimodal embedding response contains no vector")
	}
	return decoded.Output.Embeddings[0].Embedding, nil
}
