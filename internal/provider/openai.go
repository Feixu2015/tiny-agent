package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"tiny-agent/pkg/api"
)

type OpenAIClient struct {
	baseURL string
	apiKey  string
	client  *http.Client
}

func NewOpenAIClient(baseURL, apiKey string) *OpenAIClient {
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	return &OpenAIClient{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		apiKey:  apiKey,
		client: &http.Client{
			Timeout: 120 * time.Second,
			Transport: &http.Transport{
				DisableKeepAlives: true,
			},
		},
	}
}

func (c *OpenAIClient) Capabilities() Capabilities {
	return CapTools | CapStreaming | CapStructured
}

func (c *OpenAIClient) Name() string { return "openai-compatible" }

func (c *OpenAIClient) CreateChatCompletion(ctx context.Context, req api.ChatCompletionRequest) (*api.ChatCompletionResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		errMsg := string(bodyBytes)
		// Detect tool unsupported conditions: model doesn't support function calling
		if resp.StatusCode == 400 || resp.StatusCode == 422 {
			lowered := strings.ToLower(errMsg)
			if strings.Contains(lowered, "tool") || strings.Contains(lowered, "function") ||
				strings.Contains(lowered, "not support") || strings.Contains(lowered, "unsupported") {
				// Wrap with sentinel for errors.Is matching
				return nil, fmt.Errorf("%w: API error %d: %s", ErrUnsupportedTools, resp.StatusCode, errMsg)
			}
		}
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, errMsg)
	}

	var chatResp api.ChatCompletionResponse
	if err := json.NewDecoder(resp.Body).Decode(&chatResp); err != nil {
		return nil, err
	}
	return &chatResp, nil
}
