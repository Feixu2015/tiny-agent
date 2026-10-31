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

type OllamaClient struct {
	baseURL string
	client  *http.Client
}

func NewOllamaClient(baseURL string) *OllamaClient {
	if baseURL == "" {
		baseURL = "http://localhost:11434"
	}
	return &OllamaClient{
		baseURL: strings.TrimSuffix(baseURL, "/"),
		client:  &http.Client{Timeout: 120 * time.Second},
	}
}

func (c *OllamaClient) Capabilities() Capabilities {
	// Ollama 0.1.27+ supports tool/function calling; streaming too.
	return CapTools | CapStreaming
}

func (c *OllamaClient) Name() string { return "ollama" }

func (c *OllamaClient) CreateChatCompletion(ctx context.Context, req api.ChatCompletionRequest) (*api.ChatCompletionResponse, error) {
	ollamaReq := map[string]interface{}{
		"model":    req.Model,
		"messages": req.Messages,
		"stream":   false,
	}
	if len(req.Tools) > 0 {
		ollamaReq["tools"] = req.Tools
	}

	body, err := json.Marshal(ollamaReq)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		bodyBytes, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("Ollama API error %d: %s", resp.StatusCode, string(bodyBytes))
	}

	var ollamaResp struct {
		Model   string      `json:"model"`
		Message api.Message `json:"message"`
		Done    bool        `json:"done"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&ollamaResp); err != nil {
		return nil, err
	}

	// Ollama tool_calls lack id and type; fill them in.
	for i := range ollamaResp.Message.ToolCalls {
		if ollamaResp.Message.ToolCalls[i].ID == "" {
			ollamaResp.Message.ToolCalls[i].ID = fmt.Sprintf("call_%d", i)
		}
		if ollamaResp.Message.ToolCalls[i].Type == "" {
			ollamaResp.Message.ToolCalls[i].Type = "function"
		}
	}

	chatResp := &api.ChatCompletionResponse{
		Model: ollamaResp.Model,
		Choices: []api.Choice{
			{
				Message:      ollamaResp.Message,
				FinishReason: "stop",
			},
		},
	}
	return chatResp, nil
}
