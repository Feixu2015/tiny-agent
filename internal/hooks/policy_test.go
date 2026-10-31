package hooks

import (
	"context"
	"os"
	"testing"
)

func TestIsBlockedDefaultEmpty(t *testing.T) {
	// Default policy with no env vars should block nothing.
	if IsBlocked("execute_command") {
		t.Fatal("default policy should not block any tools")
	}
}

func TestIsBlockedWithEnvVar(t *testing.T) {
	// Set block-list via env.
	os.Setenv("TINY_AGENT_TOOLS_BLOCK", "dangerous_tool,another_bad_one")
	defer os.Unsetenv("TINY_AGENT_TOOLS_BLOCK")

	// Reload — this won't work without exposing reload; we rely on init once.
	// Instead, verify the static map matches expectations after a fresh load.
	loadPolicy()

	if !IsBlocked("dangerous_tool") {
		t.Fatal("expected dangerous_tool to be blocked")
	}
	if !IsBlocked("another_bad_one") {
		t.Fatal("expected another_bad_one to be blocked")
	}
	if IsBlocked("safe_tool") {
		t.Fatal("safe_tool should not be blocked")
	}
}

func TestIsBlockedSuffixMatch(t *testing.T) {
	// MCP tools use {server}__{tool} format. Normalization strips the prefix.
	os.Setenv("TINY_AGENT_TOOLS_BLOCK", "delete_file")
	defer os.Unsetenv("TINY_AGENT_TOOLS_BLOCK")
	loadPolicy()

	if !IsBlocked("filesystem__delete_file") {
		t.Fatal("expected filesystem__delete_file to match suffix 'delete_file'")
	}
}

func TestUnblockEnvVar(t *testing.T) {
	os.Setenv("TINY_AGENT_TOOLS_BLOCK", "tool_a,tool_b")
	os.Setenv("TINY_AGENT_TOOLS_UNBLOCK", "tool_a")
	defer os.Unsetenv("TINY_AGENT_TOOLS_BLOCK")
	defer os.Unsetenv("TINY_AGENT_TOOLS_UNBLOCK")
	loadPolicy()

	if IsBlocked("tool_a") {
		t.Fatal("tool_a should be unblocked")
	}
	if !IsBlocked("tool_b") {
		t.Fatal("tool_b should still be blocked")
	}
}

func TestBlockListHandlerAllowsSafeTool(t *testing.T) {
	os.Setenv("TINY_AGENT_TOOLS_BLOCK", "dangerous")
	defer os.Unsetenv("TINY_AGENT_TOOLS_BLOCK")
	loadPolicy()

	h := BlockListHandler("TINY_AGENT_TOOLS_UNBLOCK")
	out, err := h(context.Background(), HookInput{
		HookType: PreToolUse,
		ToolName: "safe_tool",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !out.Allow {
		t.Fatal("safe_tool should be allowed")
	}
}

func TestBlockListHandlerBlocksDangerousTool(t *testing.T) {
	os.Setenv("TINY_AGENT_TOOLS_BLOCK", "execute_command")
	defer os.Unsetenv("TINY_AGENT_TOOLS_BLOCK")
	loadPolicy()

	h := BlockListHandler("TINY_AGENT_TOOLS_UNBLOCK")
	out, err := h(context.Background(), HookInput{
		HookType: PreToolUse,
		ToolName: "execute_command",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if out.Allow {
		t.Fatal("execute_command should be blocked by policy")
	}
	if out.Reason == "" {
		t.Fatal("expected block reason to be set")
	}
}

func TestRegisterDefaultPolicy(t *testing.T) {
	r := NewRegistry()
	RegisterDefaultPolicy(r, "TINY_AGENT_TOOLS_UNBLOCK")

	// Even with empty block-list, fire a tool call — should be allowed.
	allowed, _, err := r.FirePreToolUse(context.Background(), "any_tool", nil)
	if err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if !allowed {
		t.Fatal("expected allow=true (empty policy)")
	}
}

// ─── 4.6: policy count helper ────────────────────────────────────────────────

func TestBlockedToolCountDefaultZero(t *testing.T) {
	// Reset: start from known state
	globalPolicy.mu.Lock()
	globalPolicy.blocked = make(map[string]bool)
	globalPolicy.mu.Unlock()

	if c := BlockedToolCount(); c != 0 {
		t.Fatalf("expected 0 blocked, got %d", c)
	}
}

func TestBlockedToolCountAfterLoad(t *testing.T) {
	os.Setenv("TINY_AGENT_TOOLS_BLOCK", "delta_tool,echo_tool")
	defer os.Unsetenv("TINY_AGENT_TOOLS_BLOCK")
	loadPolicy()

	if c := BlockedToolCount(); c < 2 {
		t.Fatalf("expected >= 2 blocked, got %d", c)
	}
	list := BlockedToolList()
	if len(list) < 2 {
		t.Fatalf("expected list >= 2 entries, got %d", len(list))
	}
}
