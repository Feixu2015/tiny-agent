package provider

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"tiny-agent/pkg/api"
)

func streamBody(chunks ...string) string {
	var b strings.Builder
	for _, c := range chunks {
		b.WriteString("data: " + c + "\n\n")
	}
	b.WriteString("data: [DONE]\n\n")
	return b.String()
}

func TestCreateChatCompletionStreaming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
			t.Errorf("expected Accept: text/event-stream, got %q", r.Header.Get("Accept"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, streamBody(
			`{"id":"c1","object":"chat.completion.chunk","model":"m","choices":[{"index":0,"delta":{"role":"assistant","content":"he"}}]}`,
			`{"id":"c1","choices":[{"index":0,"delta":{"content":"llo"}}],"usage":{"prompt_tokens":3,"completion_tokens":2,"total_tokens":5}}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		))
	}))
	defer srv.Close()

	c := NewOpenAIClient(srv.URL, "k")
	resp, err := c.CreateChatCompletion(context.Background(), api.ChatCompletionRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Choices[0].Message.Content != "hello" {
		t.Fatalf("content = %q", resp.Choices[0].Message.Content)
	}
	if resp.Choices[0].Message.Role != "assistant" {
		t.Fatalf("role = %q", resp.Choices[0].Message.Role)
	}
	if resp.Choices[0].FinishReason != "stop" {
		t.Fatalf("finish_reason = %q", resp.Choices[0].FinishReason)
	}
	if resp.Usage.TotalTokens != 5 {
		t.Fatalf("usage = %+v", resp.Usage)
	}
}

func TestCreateChatCompletionStreamingToolCalls(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w,
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"role\":\"assistant\",\"tool_calls\":[{\"index\":0,\"id\":\"call_1\",\"type\":\"function\",\"function\":{\"name\":\"write_file\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n",
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"\\\"a.txt\\\"}\"}}]}}]}\n\n",
			"data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":1,\"id\":\"call_2\",\"type\":\"function\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{}\"}}]}}]}\n\n",
			"data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n",
			"data: [DONE]\n\n")
	}))
	defer srv.Close()

	c := NewOpenAIClient(srv.URL, "k")
	resp, err := c.CreateChatCompletion(context.Background(), api.ChatCompletionRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	tcs := resp.Choices[0].Message.ToolCalls
	if len(tcs) != 2 {
		t.Fatalf("tool calls = %d", len(tcs))
	}
	if tcs[0].ID != "call_1" || tcs[0].Function.Name != "write_file" || string(tcs[0].Function.Arguments) != `{"path":"a.txt"}` {
		t.Fatalf("tc0 = %+v", tcs[0])
	}
	if tcs[1].ID != "call_2" || tcs[1].Function.Name != "read_file" {
		t.Fatalf("tc1 = %+v", tcs[1])
	}
}

// A mid-stream drop must retry from scratch; only after all attempts fail is
// the partial response returned, marked Truncated.
func TestCreateChatCompletionMidStreamDropReturnsPartial(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		w.Write([]byte("data: " + `{"choices":[{"index":0,"delta":{"role":"assistant","content":"partial"}}]}` + "\n\n"))
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		// Simulate server abort: no [DONE], no finish_reason, just close.
	}))
	defer srv.Close()

	c := NewOpenAIClient(srv.URL, "k")
	resp, err := c.CreateChatCompletion(context.Background(), api.ChatCompletionRequest{Model: "m"})
	if err != nil {
		t.Fatalf("expected partial response, got error %v", err)
	}
	if resp.Choices[0].Message.Content != "partial" {
		t.Fatalf("content = %q", resp.Choices[0].Message.Content)
	}
	if !resp.Truncated {
		t.Fatal("expected Truncated flag on partial response")
	}
	if calls.Load() != maxAttempts {
		t.Fatalf("calls = %d, want %d (retry until attempts exhausted)", calls.Load(), maxAttempts)
	}
}

// A drop before any content arrives must retry and eventually succeed.
func TestCreateChatCompletionRetriesOnEarlyDrop(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		if n < 3 {
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			return // empty stream, connection closes
		}
		fmt.Fprint(w, streamBody(
			`{"choices":[{"index":0,"delta":{"role":"assistant","content":"ok"}}]}`,
			`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		))
	}))
	defer srv.Close()

	c := NewOpenAIClient(srv.URL, "k")
	resp, err := c.CreateChatCompletion(context.Background(), api.ChatCompletionRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Choices[0].Message.Content != "ok" {
		t.Fatalf("content = %q", resp.Choices[0].Message.Content)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

// Non-retriable API errors (e.g. tool unsupported) must surface immediately
// without retrying.
func TestCreateChatCompletionNoRetryOnBadRequest(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":"tools not supported by model"}`))
	}))
	defer srv.Close()

	c := NewOpenAIClient(srv.URL, "k")
	_, err := c.CreateChatCompletion(context.Background(), api.ChatCompletionRequest{Model: "m", Tools: []api.ToolDefinition{{}}})
	if err == nil {
		t.Fatal("expected error")
	}
	if !errors.Is(err, ErrUnsupportedTools) {
		t.Fatalf("err = %v, want ErrUnsupportedTools", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("retried non-retriable error: %d calls", calls.Load())
	}
}
