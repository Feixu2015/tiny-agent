package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"tiny-agent/internal/config"
	"tiny-agent/internal/provider"
	"tiny-agent/pkg/api"
)

func TestParseTextToolCallsSparkFormat(t *testing.T) {
	content := "<tool_call>execute<arg_key>args</arg_key><arg_value>[\"date\"]</arg_value><arg_key>description</arg_key><arg_value>获取当前系统时间</arg_value></tool_call>"

	calls, rest, ok := parseTextToolCalls(content)
	if !ok {
		t.Fatal("expected tool call to be detected")
	}
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if calls[0].Function.Name != "execute" {
		t.Fatalf("wrong name: %s", calls[0].Function.Name)
	}
	if calls[0].ID == "" {
		t.Fatal("synthesized ID must not be empty")
	}

	var args map[string]any
	if err := json.Unmarshal(calls[0].Function.Arguments, &args); err != nil {
		t.Fatalf("arguments not valid JSON: %v", err)
	}
	arr, ok := args["args"].([]any)
	if !ok || len(arr) != 1 || arr[0] != "date" {
		t.Fatalf("args should be [\"date\"], got %v", args["args"])
	}
	if args["description"] != "获取当前系统时间" {
		t.Fatalf("description mismatch: %v", args["description"])
	}
	if rest != "" {
		t.Fatalf("rest should be empty, got %q", rest)
	}
}

func TestParseTextToolCallsNameAttribute(t *testing.T) {
	content := `<tool_call name="execute_command"><arg_key>command</arg_key><arg_value>ls -la</arg_value></tool_call>`

	calls, _, ok := parseTextToolCalls(content)
	if !ok || len(calls) != 1 {
		t.Fatalf("expected 1 call, ok=%v", ok)
	}
	if calls[0].Function.Name != "execute_command" {
		t.Fatalf("wrong name: %s", calls[0].Function.Name)
	}
	var args map[string]any
	if err := json.Unmarshal(calls[0].Function.Arguments, &args); err != nil {
		t.Fatal(err)
	}
	if args["command"] != "ls -la" {
		t.Fatalf("command mismatch: %v", args["command"])
	}
}

func TestParseTextToolCallsRawJSONBody(t *testing.T) {
	content := `<tool_call>execute_command{"command": "pwd"}</tool_call>`

	calls, _, ok := parseTextToolCalls(content)
	if !ok || len(calls) != 1 {
		t.Fatalf("expected 1 call, ok=%v", ok)
	}
	var args map[string]any
	if err := json.Unmarshal(calls[0].Function.Arguments, &args); err != nil {
		t.Fatal(err)
	}
	if args["command"] != "pwd" {
		t.Fatalf("command mismatch: %v", args["command"])
	}
}

func TestParseTextToolCallsNoBlock(t *testing.T) {
	content := "The date command prints the current time."
	calls, rest, ok := parseTextToolCalls(content)
	if ok || calls != nil || rest != content {
		t.Fatalf("no tool call expected: ok=%v calls=%v rest=%q", ok, calls, rest)
	}
}

func TestParseTextToolCallsTextBeforeAndAfter(t *testing.T) {
	content := "Let me check.\n<tool_call>execute_command<arg_key>command</arg_key><arg_value>date</arg_value></tool_call>\nDone."
	calls, rest, ok := parseTextToolCalls(content)
	if !ok || len(calls) != 1 {
		t.Fatalf("expected 1 call, ok=%v", ok)
	}
	if strings.Contains(rest, "<tool_call>") {
		t.Fatalf("tool_call block must be stripped from rest: %q", rest)
	}
	if !strings.Contains(rest, "Let me check.") || !strings.Contains(rest, "Done.") {
		t.Fatalf("surrounding text must survive: %q", rest)
	}
}

func TestResolveToolNamePrefix(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "m", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	if got := ag.resolveToolName("execute_command"); got != "execute_command" {
		t.Fatalf("exact match failed: %s", got)
	}
	if got := ag.resolveToolName("execute"); got != "execute_command" {
		t.Fatalf("prefix match failed: %s", got)
	}
	if got := ag.resolveToolName("read"); got != "read_file" {
		t.Fatalf("prefix match failed: %s", got)
	}
	if got := ag.resolveToolName("nonexistent"); got != "nonexistent" {
		t.Fatalf("unknown name must be preserved: %s", got)
	}
}

type fakeProvider struct {
	provider.BaseProvider
	responses []string
	calls     int
	lastReq   api.ChatCompletionRequest
}

func (f *fakeProvider) CreateChatCompletion(ctx context.Context, req api.ChatCompletionRequest) (*api.ChatCompletionResponse, error) {
	f.lastReq = req
	content := f.responses[f.calls]
	f.calls++
	return &api.ChatCompletionResponse{
		Choices: []api.Choice{{Message: api.Message{Role: "assistant", Content: content}}},
	}, nil
}

func (f *fakeProvider) Name() string { return "fake" }

func TestRunExecutesTextFormatToolCall(t *testing.T) {
	fp := &fakeProvider{responses: []string{
		`<tool_call>execute<arg_key>command</arg_key><arg_value>echo hello</arg_value></tool_call>`,
		"done",
	}}
	ag := NewAgent(fp, "m", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	resp, err := ag.Run(context.Background(), "what time is it?")
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if resp != "done" {
		t.Fatalf("wrong final response: %q", resp)
	}
	if ag.ToolCallCount() != 1 {
		t.Fatalf("tool should have executed once, count=%d", ag.ToolCallCount())
	}

	// The follow-up request must contain the tool result so the model can
	// answer, and the raw <tool_call> XML must be gone from the assistant turn.
	var sawToolResult bool
	for _, m := range fp.lastReq.Messages {
		if m.Role == "tool" && strings.Contains(m.Content, "hello") {
			sawToolResult = true
		}
		if m.Role == "assistant" && strings.Contains(m.Content, "<tool_call>") {
			t.Fatal("assistant message should not retain raw <tool_call> XML")
		}
	}
	if !sawToolResult {
		t.Fatal("tool result not fed back to model")
	}
}

func TestRunExecutesSparkFormatToolCall(t *testing.T) {
	// Exact shape produced by Spark-X2.5: tool name "execute", real payload
	// nested under an "args" key as a single-element JSON array.
	fp := &fakeProvider{responses: []string{
		`<tool_call>execute<arg_key>args</arg_key><arg_value>["echo hello"]</arg_value><arg_key>description</arg_key><arg_value>print greeting</arg_value></tool_call>`,
		"hello",
	}}
	ag := NewAgent(fp, "m", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	resp, err := ag.Run(context.Background(), "say hello")
	if err != nil {
		t.Fatalf("Run failed: %v", err)
	}
	if resp != "hello" {
		t.Fatalf("wrong final response: %q", resp)
	}
	if ag.ToolCallCount() != 1 {
		t.Fatalf("tool should have executed once, count=%d", ag.ToolCallCount())
	}

	var sawToolResult bool
	for _, m := range fp.lastReq.Messages {
		if m.Role == "tool" && strings.Contains(m.Content, "hello") && !strings.Contains(m.Content, "missing command") {
			sawToolResult = true
		}
	}
	if !sawToolResult {
		t.Fatal("nested args payload was not normalized into the command parameter")
	}
}
