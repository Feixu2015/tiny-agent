package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"tiny-agent/internal/config"
	"tiny-agent/internal/provider"
	"tiny-agent/pkg/api"
)

func newTestAgent() *Agent {
	p := provider.NewOllamaClient("http://localhost:11434")
	return NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)
}

func TestSessionSaveLoadRoundTrip(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TINY_AGENT_SESSIONS_DIR", dir)

	ag := newTestAgent()
	ag.messages = append(ag.messages,
		api.Message{Role: "user", Content: "hello"},
		api.Message{Role: "assistant", Content: "hi", ToolCalls: []api.ToolCall{
			{ID: "call_1", Type: "function", Function: api.ToolCallFunction{Name: "read_file", Arguments: json.RawMessage(`{"path":"a.go"}`)}},
		}},
		api.Message{Role: "tool", Content: "file content", ToolCallID: "call_1"},
		api.Message{Role: "assistant", Content: "done"},
	)
	ag.AddDecision("use SQLite for storage")
	ag.apiCallCount = 3
	ag.toolCallCount = 7

	path, err := ag.SaveSession("roundtrip-1")
	if err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("session file not written: %v", err)
	}

	// Fresh agent, load the session back.
	ag2 := newTestAgent()
	n, err := ag2.LoadSession("roundtrip-1")
	if err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if n != 5 {
		t.Fatalf("expected 5 messages, got %d", n)
	}
	if len(ag2.messages) != 5 || ag2.messages[1].Content != "hello" {
		t.Fatalf("messages not restored correctly: %+v", ag2.messages)
	}
	if len(ag2.messages[2].ToolCalls) != 1 || ag2.messages[2].ToolCalls[0].Function.Name != "read_file" {
		t.Fatalf("tool calls not restored: %+v", ag2.messages[2].ToolCalls)
	}
	if ag2.messages[3].ToolCallID != "call_1" {
		t.Fatalf("tool result not restored: %+v", ag2.messages[3])
	}
	if ag2.apiCallCount != 3 || ag2.toolCallCount != 7 {
		t.Fatalf("counters not restored: api=%d tool=%d", ag2.apiCallCount, ag2.toolCallCount)
	}
	decisions := ag2.Decisions()
	if len(decisions) != 1 || decisions[0] != "use SQLite for storage" {
		t.Fatalf("decisions not restored: %v", decisions)
	}
	if ag2.estimatedTokens == 0 {
		t.Fatal("estimatedTokens should be recomputed after load")
	}
}

func TestSessionSaveLoadPreservesSystemPrompt(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TINY_AGENT_SESSIONS_DIR", dir)

	ag := newTestAgent()
	ag.messages[0].Content = "custom system prompt"
	if _, err := ag.SaveSession("sys-1"); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}

	ag2 := newTestAgent()
	if _, err := ag2.LoadSession("sys-1"); err != nil {
		t.Fatalf("LoadSession: %v", err)
	}
	if ag2.messages[0].Role != "system" || ag2.messages[0].Content != "custom system prompt" {
		t.Fatalf("system prompt not restored: %+v", ag2.messages[0])
	}
}

func TestSessionLoadMissing(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TINY_AGENT_SESSIONS_DIR", dir)

	ag := newTestAgent()
	if _, err := ag.LoadSession("does-not-exist"); err == nil {
		t.Fatal("expected error for missing session")
	}
}

func TestSanitizeSessionID(t *testing.T) {
	for _, bad := range []string{"", "../evil", "a/b", "x y", "..", `a\b`} {
		if _, err := SanitizeSessionID(bad); err == nil {
			t.Fatalf("expected rejection of %q", bad)
		}
	}
	for _, good := range []string{"20261031-153012", "my_session.v2", "a-b_c.d"} {
		if _, err := SanitizeSessionID(good); err != nil {
			t.Fatalf("expected acceptance of %q: %v", good, err)
		}
	}
}

func TestListSessions(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TINY_AGENT_SESSIONS_DIR", dir)

	ag := newTestAgent()
	if ids, err := ListSessions(); err != nil || len(ids) != 0 {
		t.Fatalf("expected empty list, got %v, err=%v", ids, err)
	}
	if _, err := ag.SaveSession("first"); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	if _, err := ag.SaveSession("second"); err != nil {
		t.Fatalf("SaveSession: %v", err)
	}
	// Stray non-json file must be ignored.
	os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("x"), 0644)

	ids, err := ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(ids) != 2 {
		t.Fatalf("expected 2 sessions, got %v", ids)
	}
	// Most recently saved first.
	if ids[0] != "second" || ids[1] != "first" {
		t.Fatalf("unexpected order: %v", ids)
	}
}
