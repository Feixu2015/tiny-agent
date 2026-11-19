package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"tiny-agent/pkg/api"
)

const (
	// maxAttempts is the total number of tries for one chat completion:
	// the initial attempt plus retries after transient server-side drops.
	maxAttempts = 3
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
		// No fixed Timeout: a streaming response can legitimately last
		// minutes; cancellation comes from the caller's context.
		client: &http.Client{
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

// CreateChatCompletion sends a chat completion request. The request is made
// with stream=true and the SSE chunks are aggregated into a single response,
// so gateways see an active connection instead of one long idle request.
// A mid-stream drop is retried with exponential backoff (up to maxAttempts
// total tries). If every attempt drops mid-stream, the largest partial
// response is returned with Truncated set — the caller should warn rather
// than silently treat it as a complete answer.
func (c *OpenAIClient) CreateChatCompletion(ctx context.Context, req api.ChatCompletionRequest) (*api.ChatCompletionResponse, error) {
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(attempt) * time.Second):
			}
		}
		resp, err := c.createStreaming(ctx, req)
		var drop *streamDropError
		if errors.As(err, &drop) {
			// Connection died mid-generation. Retry from scratch while
			// attempts remain; the partial text is only used as a last
			// resort, because a truncated plan looks identical to a final
			// answer downstream.
			if attempt < maxAttempts-1 {
				lastErr = err
				continue
			}
			drop.partial.Truncated = true
			return drop.partial, nil
		}
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if !isRetriable(err) {
			return nil, err
		}
	}
	return nil, lastErr
}

// createStreaming performs one streaming attempt. A mid-stream drop after
// content was received yields the partial response with a nil error — the
// caller can still use the text. A drop with no content, or a transport
// error, is returned as a retriable error.
func (c *OpenAIClient) createStreaming(ctx context.Context, req api.ChatCompletionRequest) (*api.ChatCompletionResponse, error) {
	req.Stream = true
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	httpReq.Header.Set("Accept", "text/event-stream")

	resp, err := c.client.Do(httpReq)
	if err != nil {
		return nil, retriableError{err}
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
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			return nil, retriableError{fmt.Errorf("API error %d: %s", resp.StatusCode, errMsg)}
		}
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, errMsg)
	}

	agg := &streamAggregator{}
	err = readSSE(resp.Body, func(data []byte) error {
		if bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]")) {
			agg.seenFinish = true
			return io.EOF
		}
		var chunk streamChunk
		if err := json.Unmarshal(data, &chunk); err != nil {
			// Skip malformed keep-alive chunks rather than failing the call.
			return nil
		}
		agg.add(&chunk)
		return nil
	})

	// A stream that ends without [DONE] or a finish_reason was cut short
	// (server closed the body, possibly with a clean EOF that hides it).
	// Surface that as a drop so the caller retries; only fall back to the
	// partial text when attempts run out.
	if !agg.seenFinish {
		partial := agg.response()
		if agg.hasContent() {
			return nil, &streamDropError{partial: partial, err: fmt.Errorf("stream ended without [DONE] after partial content")}
		}
		if err != nil {
			return nil, retriableError{err}
		}
		if !agg.seenChunk {
			return nil, retriableError{errors.New("empty stream: no chunks received")}
		}
		return nil, retriableError{errors.New("stream ended without [DONE] or finish_reason")}
	}
	if err != nil {
		// Read error after a complete generation: the response is usable.
		return agg.response(), nil
	}
	return agg.response(), nil
}

// streamDropError reports a connection loss mid-generation. It carries the
// partial response so the caller can return it as a last resort.
type streamDropError struct {
	partial *api.ChatCompletionResponse
	err     error
}

func (e *streamDropError) Error() string { return e.err.Error() }

// streamChunk is one SSE event of an OpenAI-compatible chat completion stream.
type streamChunk struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	Model   string `json:"model"`
	Choices []struct {
		Index int `json:"index"`
		Delta struct {
			Role             string         `json:"role"`
			Content          string         `json:"content"`
			ReasoningContent string         `json:"reasoning_content"`
			ToolCalls        []api.ToolCall `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *api.Usage `json:"usage"`
}

// streamAggregator merges stream deltas into a final ChatCompletionResponse.
// Tool-call deltas arrive per index with partial argument JSON, so they are
// accumulated by (choice, tool-call) index pair.
type streamAggregator struct {
	resp       api.ChatCompletionResponse
	seenChunk  bool
	seenFinish bool // a choice reported a finish_reason or [DONE] arrived
	toolCalls  map[int]*api.ToolCall
	toolPos    map[int]int // (choice,index) -> position within message.ToolCalls
}

func (a *streamAggregator) hasContent() bool {
	if a.resp.Choices == nil {
		return false
	}
	msg := a.resp.Choices[0].Message
	return msg.Content != "" || msg.ReasoningContent != "" || len(msg.ToolCalls) > 0
}

func (a *streamAggregator) add(chunk *streamChunk) {
	a.seenChunk = true
	if chunk.ID != "" {
		a.resp.ID = chunk.ID
	}
	a.resp.Object = chunk.Object
	if chunk.Created != 0 {
		a.resp.Created = chunk.Created
	}
	if chunk.Model != "" {
		a.resp.Model = chunk.Model
	}
	if chunk.Usage != nil {
		a.resp.Usage = *chunk.Usage
	}
	for _, ch := range chunk.Choices {
		for len(a.resp.Choices) <= ch.Index {
			a.resp.Choices = append(a.resp.Choices, api.Choice{})
		}
		choice := &a.resp.Choices[ch.Index]
		msg := &choice.Message
		if ch.Delta.Role != "" && msg.Role == "" {
			msg.Role = ch.Delta.Role
		}
		msg.Content += ch.Delta.Content
		msg.ReasoningContent += ch.Delta.ReasoningContent
		for _, d := range ch.Delta.ToolCalls {
			if a.toolCalls == nil {
				a.toolCalls = map[int]*api.ToolCall{}
				a.toolPos = map[int]int{}
			}
			key := ch.Index<<16 | d.Index
			tc, ok := a.toolCalls[key]
			if !ok {
				tc = &api.ToolCall{Type: "function"}
				a.toolCalls[key] = tc
				a.toolPos[key] = len(msg.ToolCalls)
				msg.ToolCalls = append(msg.ToolCalls, *tc)
			}
			if d.ID != "" {
				tc.ID = d.ID
			}
			if d.Type != "" {
				tc.Type = d.Type
			}
			if d.Function.Name != "" {
				tc.Function.Name = d.Function.Name
			}
			if len(d.Function.Arguments) > 0 {
				// Arguments is json.RawMessage: it holds the raw ENCODED
				// fragment (escapes included). Decode each fragment to its
				// JSON text before concatenating, so the merged value stays
				// valid JSON.
				var frag string
				if err := json.Unmarshal(d.Function.Arguments, &frag); err == nil {
					tc.Function.Arguments = append(tc.Function.Arguments, frag...)
				} else {
					tc.Function.Arguments = append(tc.Function.Arguments, d.Function.Arguments...)
				}
			}
			msg.ToolCalls[a.toolPos[key]] = *tc
		}
		if ch.FinishReason != "" {
			choice.FinishReason = ch.FinishReason
			a.seenFinish = true
		}
	}
}

func (a *streamAggregator) response() *api.ChatCompletionResponse {
	if a.resp.Object == "" {
		a.resp.Object = "chat.completion"
	}
	if len(a.resp.Choices) > 0 && a.resp.Choices[0].Message.Role == "" {
		a.resp.Choices[0].Message.Role = "assistant"
	}
	return &a.resp
}

// readSSE scans an SSE body line by line, handing each "data:" payload to fn.
// It returns io.EOF when fn signals [DONE], or the underlying read error.
func readSSE(r io.Reader, fn func(data []byte) error) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		data := bytes.TrimSpace(line[len("data:"):])
		if err := fn(data); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
	}
	return scanner.Err()
}

// retriableError marks errors worth retrying (server-side drops, 429, 5xx).
type retriableError struct{ err error }

func (e retriableError) Error() string { return e.err.Error() }
func (e retriableError) Unwrap() error { return e.err }

func isRetriable(err error) bool {
	var re retriableError
	if errors.As(err, &re) {
		return true
	}
	// Connection-level failures (unexpected EOF, reset) surface as *url.Error
	// or plain io errors; anything reaching here already passed status checks.
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}
