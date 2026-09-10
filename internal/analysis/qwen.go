package analysis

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

// QwenClient uses Qwen's OpenAI-compatible chat-completions endpoint.
type QwenClient struct {
	endpoint, apiKey, model string
	httpClient              *http.Client
}

func NewQwenClient(baseURL, apiKey, model string, httpClient *http.Client) (*QwenClient, error) {
	baseURL, apiKey, model = strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(apiKey), strings.TrimSpace(model)
	if baseURL == "" || apiKey == "" || model == "" {
		return nil, fmt.Errorf("analysis: qwen base URL, API key, and model are required")
	}
	if !strings.HasSuffix(baseURL, "/chat/completions") {
		baseURL += "/chat/completions"
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &QwenClient{endpoint: baseURL, apiKey: apiKey, model: model, httpClient: httpClient}, nil
}

func (c *QwenClient) Analyze(ctx context.Context, image Image) (ModelResult, error) {
	payload := map[string]any{
		"model": c.model, "response_format": map[string]string{"type": "json_object"},
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": Prompt()},
			map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + image.ContentType + ";base64," + base64.StdEncoding.EncodeToString(image.Bytes)}},
		}}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: encode qwen request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: create qwen request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: call qwen: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: read qwen response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return ModelResult{}, fmt.Errorf("analysis: qwen status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &envelope); err != nil {
		return ModelResult{}, fmt.Errorf("analysis: decode qwen envelope: %w", err)
	}
	if len(envelope.Choices) == 0 || strings.TrimSpace(envelope.Choices[0].Message.Content) == "" {
		return ModelResult{}, fmt.Errorf("analysis: qwen returned no content")
	}
	var result ModelResult
	if err := json.Unmarshal([]byte(envelope.Choices[0].Message.Content), &result); err != nil {
		return ModelResult{}, fmt.Errorf("analysis: decode qwen JSON: %w", err)
	}
	return result, nil
}
