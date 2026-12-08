package agent

import (
	"context"
	"log"
	"os"
	"testing"

	"tiny-agent/internal/config"
	"tiny-agent/internal/hooks"
	"tiny-agent/internal/provider"
)

func newTestLogger() *log.Logger {
	return log.New(os.Stderr, "[test] ", log.LstdFlags)
}

func TestFireSessionEnd(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	// Register a SessionEnd handler that records its invocation.
	called := false
	var gotSessionID string
	ag.hookRegistry.Register(hooks.SessionEnd, func(ctx context.Context, input hooks.HookInput) (hooks.HookOutput, error) {
		called = true
		gotSessionID = input.SessionID
		return hooks.HookOutput{}, nil
	})

	ag.FireSessionEnd(context.Background())

	if !called {
		t.Fatal("SessionEnd hook was not fired")
	}
	if gotSessionID == "" {
		t.Fatal("SessionEnd hook should receive a non-empty session ID")
	}
}

func TestFireSessionEndNilRegistry(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)
	ag.hookRegistry = nil

	// Must not panic when hookRegistry is nil.
	ag.FireSessionEnd(context.Background())
}

func TestGenSessionID(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	id := ag.genSessionID()
	if id == "" {
		t.Fatal("genSessionID returned empty string")
	}
	// Should be deterministic per agent instance.
	id2 := ag.genSessionID()
	if id != id2 {
		t.Fatalf("genSessionID not stable: %q vs %q", id, id2)
	}
}

func TestDecisionTracking(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	ag.AddDecision("Use SQLite for storage")
	ag.AddDecision("Single-file HTML deliverable")
	ag.AddDecision("") // should be ignored

	decs := ag.Decisions()
	if len(decs) != 2 {
		t.Fatalf("expected 2 decisions, got %d: %v", len(decs), decs)
	}
	if decs[0] != "Use SQLite for storage" {
		t.Fatalf("wrong first decision: %s", decs[0])
	}

	// Decisions() returns a copy.
	decs[0] = "MUTATED"
	if ag.Decisions()[0] != "Use SQLite for storage" {
		t.Fatal("Decisions() should return a copy, not a shared slice")
	}
}

func TestDecisionClearedOnHistoryClear(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	ag.AddDecision("Important decision")
	ag.ClearHistory()

	if len(ag.Decisions()) != 0 {
		t.Fatal("decisions should be cleared on ClearHistory")
	}
}

// ─── 4.4: Decision auto-extraction tests ──────────────────────────────────────

func TestDecisionExtractHookEnglish(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	// Simulate a Stop event with LLM final content.
	stopInput := hooks.HookInput{
		HookType: hooks.Stop,
		Detail:   "Okay. I'll use SQLite for storage, and deliver a single-file HTML.",
	}

	out, err := ag.decisionExtractHook(context.Background(), stopInput)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.Allow {
		t.Fatal("audit hook should never block")
	}

	decs := ag.Decisions()
	found := false
	for _, d := range decs {
		if d == "SQLite for storage" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected 'SQLite for storage' auto-decided; got: %v", decs)
	}
}

func TestDecisionExtractHookIgnoresIrrelevantStop(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	// Non-Stop hook input — decision hook must be a no-op.
	preToolInput := hooks.HookInput{HookType: hooks.PreToolUse, ToolName: "grep"}
	out, err := ag.decisionExtractHook(context.Background(), preToolInput)
	if err != nil {
		t.Fatal(err)
	}
	if !out.Allow || len(ag.Decisions()) != 0 {
		t.Fatal("decision extractor should not fire on non-Stop hooks")
	}

	// Empty Detail — no-op.
	stopEmpty := hooks.HookInput{HookType: hooks.Stop}
	_, err = ag.decisionExtractHook(context.Background(), stopEmpty)
	if err != nil {
		t.Fatal(err)
	}
	if len(ag.Decisions()) != 0 {
		t.Fatal("decision extractor should not fire on empty Detail")
	}
}

func TestDecisionExtractHookChinese(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	stopInput := hooks.HookInput{
		HookType: hooks.Stop,
		Detail:   "好,我决定用 SQLite 做存储,使用 单文件 HTML 作为交付格式。",
	}
	_, err := ag.decisionExtractHook(context.Background(), stopInput)
	if err != nil {
		t.Fatal(err)
	}

	decs := ag.Decisions()
	// Either "SQLite 做存储" or "单文件 HTML 作为交付格式" should appear.
	if len(decs) == 0 {
		t.Fatalf("expected at least one Chinese decision extracted; got none")
	}
}

func TestDecisionExtractHookDeduplicates(t *testing.T) {
	p := provider.NewOllamaClient("http://localhost:11434")
	ag := NewAgent(p, "test-model", 128000, config.DefaultPromptConfig(), config.MCPConfig{}, false, newTestLogger(), false)

	stopInput := hooks.HookInput{
		HookType: hooks.Stop,
		Detail:   "I'll use SQLite. I'll use SQLite. I'll use SQLite!",
	}
	_, err := ag.decisionExtractHook(context.Background(), stopInput)
	if err != nil {
		t.Fatal(err)
	}

	decs := ag.Decisions()
	count := 0
	for _, d := range decs {
		if d == "SQLite" {
			count++
		}
	}
	if count > 1 {
		t.Fatalf("duplicate decision registered: %d copies of 'SQLite' in %v", count, decs)
	}
}

func TestCleanDecisionTrims(t *testing.T) {
	cases := map[string]string{
		"  SQLite for storage  ": "SQLite for storage",
		"Decision：SQLite。":     "Decision：SQLite", // U+FF1A full-colon preserved during TrimRight? Actually TrimRight strips 。but not ：
		"Single-file HTML,,,,": "Single-file HTML",
	}
	for in, want := range cases {
		if got := cleanDecision(in); got != want {
			t.Errorf("cleanDecision(%q) = %q, want %q", in, got, want)
		}
	}
}
