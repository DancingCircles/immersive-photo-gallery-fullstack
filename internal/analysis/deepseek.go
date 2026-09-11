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

// DeepSeekVisionClient uses DeepSeek's OpenAI-compatible vision endpoint.
type DeepSeekVisionClient struct {
	endpoint, apiKey, model string
	httpClient              *http.Client
}

func NewDeepSeekVisionClient(baseURL, apiKey, model string, httpClient *http.Client) (*DeepSeekVisionClient, error) {
	baseURL, apiKey, model = strings.TrimRight(strings.TrimSpace(baseURL), "/"), strings.TrimSpace(apiKey), strings.TrimSpace(model)
	if baseURL == "" || apiKey == "" || model == "" {
		return nil, fmt.Errorf("analysis: DeepSeek base URL, API key, and model are required")
	}
	if !strings.HasSuffix(baseURL, "/chat/completions") {
		baseURL += "/chat/completions"
	}
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	return &DeepSeekVisionClient{endpoint: baseURL, apiKey: apiKey, model: model, httpClient: httpClient}, nil
}

func (c *DeepSeekVisionClient) Analyze(ctx context.Context, image Image) (ModelResult, error) {
	payload := map[string]any{
		"model": c.model, "thinking": map[string]string{"type": "disabled"}, "response_format": map[string]string{"type": "json_object"},
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": Prompt()},
			map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + image.ContentType + ";base64," + base64.StdEncoding.EncodeToString(image.Bytes)}},
		}}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: encode DeepSeek request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: create DeepSeek request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: call DeepSeek: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return ModelResult{}, fmt.Errorf("analysis: read DeepSeek response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return ModelResult{}, fmt.Errorf("analysis: DeepSeek status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &envelope); err != nil {
		return ModelResult{}, fmt.Errorf("analysis: decode DeepSeek envelope: %w", err)
	}
	if len(envelope.Choices) == 0 || strings.TrimSpace(envelope.Choices[0].Message.Content) == "" {
		return ModelResult{}, fmt.Errorf("analysis: DeepSeek returned no content")
	}
	var result ModelResult
	if err := json.Unmarshal([]byte(envelope.Choices[0].Message.Content), &result); err != nil {
		return ModelResult{}, fmt.Errorf("analysis: decode DeepSeek JSON: %w", err)
	}
	return result, nil
}

// Generate sends text only.  Interpretation deliberately consumes the
// scorer's evidence instead of attaching the image a second time.
func (c *DeepSeekVisionClient) Generate(ctx context.Context, prompt string) (string, error) {
	payload := map[string]any{
		"model": c.model, "thinking": map[string]string{"type": "disabled"}, "response_format": map[string]string{"type": "json_object"},
		"messages": []any{map[string]any{"role": "user", "content": prompt}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("analysis: encode DeepSeek text request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("analysis: create DeepSeek text request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return "", fmt.Errorf("analysis: call DeepSeek text: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return "", fmt.Errorf("analysis: read DeepSeek text response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", fmt.Errorf("analysis: DeepSeek text status %d: %s", response.StatusCode, strings.TrimSpace(string(responseBody)))
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &envelope); err != nil {
		return "", fmt.Errorf("analysis: decode DeepSeek text envelope: %w", err)
	}
	if len(envelope.Choices) == 0 || strings.TrimSpace(envelope.Choices[0].Message.Content) == "" {
		return "", fmt.Errorf("analysis: DeepSeek text returned no content")
	}
	return envelope.Choices[0].Message.Content, nil
}
