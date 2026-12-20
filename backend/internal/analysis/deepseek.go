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

// VisionHTTPError keeps provider availability failures retryable for the
// pre-ingestion gate without leaking a provider-specific client into ingestion.
type VisionHTTPError struct {
	StatusCode int
	Body       string
}

func (e *VisionHTTPError) Error() string {
	return fmt.Sprintf("analysis: DeepSeek status %d: %s", e.StatusCode, e.Body)
}

func (e *VisionHTTPError) HTTPStatusCode() int { return e.StatusCode }

// VisionOutputError marks a provider response that was syntactically
// incomplete despite a successful HTTP request. These are transient model
// generation failures and should use the ingestion retry policy instead of
// permanently failing an otherwise valid candidate.
type VisionOutputError struct{ Err error }

func (e *VisionOutputError) Error() string   { return e.Err.Error() }
func (e *VisionOutputError) Unwrap() error   { return e.Err }
func (e *VisionOutputError) Retryable() bool { return true }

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
	raw, err := c.visionJSON(ctx, Prompt(), image)
	if err != nil {
		return ModelResult{}, err
	}
	var result ModelResult
	if err := decodeStructuredJSON(raw, &result); err != nil {
		return ModelResult{}, &VisionOutputError{Err: fmt.Errorf("analysis: decode DeepSeek JSON: %w", err)}
	}
	return result, nil
}

// GenerateImage sends a structured editorial/prompt request together with the
// original image. It is kept separate from Analyze so the scoring contract and
// the editorial contract can evolve independently while sharing one vision
// transport.
func (c *DeepSeekVisionClient) GenerateImage(ctx context.Context, prompt string, image Image) (string, error) {
	raw, err := c.visionJSON(ctx, prompt, image)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// Curate performs the shortlisting pass before ingestion stores any image.
func (c *DeepSeekVisionClient) Curate(ctx context.Context, image Image) (CurationResult, error) {
	raw, err := c.visionJSON(ctx, CurationPrompt(), image)
	if err != nil {
		return CurationResult{}, err
	}
	var result CurationResult
	if err := decodeStructuredJSON(raw, &result); err != nil {
		return CurationResult{}, &VisionOutputError{Err: fmt.Errorf("analysis: decode DeepSeek curation JSON: %w", err)}
	}
	if err := validateCurationResult(&result); err != nil {
		return CurationResult{}, err
	}
	return result, nil
}

// AdmissionResult is the one-pass response used before storage. Scoring data
// exists only for accepted candidates and is persisted after a work ID exists.
type AdmissionResult struct {
	Accepted bool   `json:"accepted"`
	Reason   string `json:"reason"`
	ModelResult
}

func (c *DeepSeekVisionClient) Assess(ctx context.Context, image Image) (AdmissionResult, error) {
	raw, err := c.visionJSON(ctx, AdmissionPrompt(), image)
	if err != nil {
		return AdmissionResult{}, err
	}
	var result AdmissionResult
	if err := decodeStructuredJSON(raw, &result); err != nil {
		return AdmissionResult{}, &VisionOutputError{Err: fmt.Errorf("analysis: decode DeepSeek admission JSON: %w", err)}
	}
	curation := CurationResult{Accepted: result.Accepted, Reason: result.Reason}
	if err := validateCurationResult(&curation); err != nil {
		return AdmissionResult{}, err
	}
	result.Reason = curation.Reason
	if result.Accepted {
		if _, err := CompileResult(result.ModelResult); err != nil {
			return AdmissionResult{}, err
		}
	}
	return result, nil
}

func (c *DeepSeekVisionClient) visionJSON(ctx context.Context, prompt string, image Image) ([]byte, error) {
	payload := map[string]any{
		"model": c.model, "thinking": map[string]string{"type": "disabled"}, "response_format": map[string]string{"type": "json_object"}, "max_tokens": 1800,
		"messages": []any{map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "text", "text": prompt},
			map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + image.ContentType + ";base64," + base64.StdEncoding.EncodeToString(image.Bytes)}},
		}}},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("analysis: encode DeepSeek request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("analysis: create DeepSeek request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+c.apiKey)
	request.Header.Set("Content-Type", "application/json")
	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, fmt.Errorf("analysis: call DeepSeek: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 2<<20))
	if err != nil {
		return nil, fmt.Errorf("analysis: read DeepSeek response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return nil, &VisionHTTPError{StatusCode: response.StatusCode, Body: strings.TrimSpace(string(responseBody))}
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(responseBody, &envelope); err != nil {
		return nil, fmt.Errorf("analysis: decode DeepSeek envelope: %w", err)
	}
	if len(envelope.Choices) == 0 || strings.TrimSpace(envelope.Choices[0].Message.Content) == "" {
		return nil, fmt.Errorf("analysis: DeepSeek returned no content")
	}
	return []byte(envelope.Choices[0].Message.Content), nil
}

// Generate sends text only for callers that do not need visual grounding.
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
