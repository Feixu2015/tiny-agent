// Policy: a built-in PreToolUse block-list hook. This is the L1 fix — a
// mechanism that lets operators block dangerous tools by env var.
// defaultBlockedTools is intentionally empty: operators opt-in by setting
// TINY_AGENT_TOOLS_BLOCK. L2/L3 in docs/issues/010-mcp-no-policy.md.

package hooks

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"
)

// DefaultPolicyHookName is a sentinel — used by tests to verify the handler exists.
const DefaultPolicyHookName = "tiny-agent/built-in-policy"

// defaultBlockedTools starts empty. Operators opt-in by setting env var.
// Example: TINY_AGENT_TOOLS_BLOCK="execute_command,filesystem__delete_file,mcp__delete"
var defaultBlockedTools = []string{}

// policyConfig holds the parsed block-list (with unblock exclusions).
type policyConfig struct {
	mu      sync.RWMutex
	blocked map[string]bool // normalized tool name -> true
}

var globalPolicy = &policyConfig{blocked: make(map[string]bool)}

// loadPolicy parses environment into the blocked map. Called once at init.
func loadPolicy() {
	globalPolicy.mu.Lock()
	defer globalPolicy.mu.Unlock()

	// L1: start with the default set
	for _, t := range defaultBlockedTools {
		globalPolicy.blocked[t] = true
	}

	// L2: env-var extension
	if v := os.Getenv("TINY_AGENT_TOOLS_BLOCK"); v != "" {
		for _, name := range strings.Split(v, ",") {
			name = strings.TrimSpace(name)
			if name != "" {
				globalPolicy.blocked[name] = true
			}
		}
	}

	// L2: env-var unblock (operators can carve out exceptions)
	if v := os.Getenv("TINY_AGENT_TOOLS_UNBLOCK"); v != "" {
		for _, name := range strings.Split(v, ",") {
			name = strings.TrimSpace(name)
			if name != "" {
				delete(globalPolicy.blocked, name)
			}
		}
	}
}

// normalizeToolName makes matching order-agnostic for MCP tools
// (filesystem__delete and delete are both blocked).
func normalizeToolName(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

// BlockedToolCount returns the number of tools currently on the block-list.
// Used by Agent to print a startup policy summary.
func BlockedToolCount() int {
	globalPolicy.mu.RLock()
	defer globalPolicy.mu.RUnlock()
	return len(globalPolicy.blocked)
}

// BlockedToolList returns a sorted snapshot of currently-blocked entries.
// Useful for startup logging and audit.
func BlockedToolList() []string {
	globalPolicy.mu.RLock()
	defer globalPolicy.mu.RUnlock()
	out := make([]string, 0, len(globalPolicy.blocked))
	for t := range globalPolicy.blocked {
		out = append(out, t)
	}
	return out
}

// IsBlocked returns true if the tool name matches the current policy.
func IsBlocked(toolName string) bool {
	globalPolicy.mu.RLock()
	defer globalPolicy.mu.RUnlock()

	normalized := normalizeToolName(toolName)
	if globalPolicy.blocked[normalized] {
		return true
	}
	// Also check the trailing half of MCP names ("filesystem__delete" → check "delete")
	if idx := strings.LastIndex(normalized, "__"); idx >= 0 {
		suffix := normalized[idx+2:]
		if globalPolicy.blocked[suffix] {
			return true
		}
	}
	return false
}

// BlockListHandler returns a PreToolUse Handler that blocks tools matching
// the current policy. It emits an advisory-style Allow=false with Reason
// including the env vars the operator must set to unblock.
func BlockListHandler(environmentVariableDoc string) Handler {
	return func(ctx context.Context, input HookInput) (HookOutput, error) {
		if input.HookType != PreToolUse {
			return HookOutput{Allow: true}, nil
		}
		toolName := normalizeToolName(input.ToolName)
		if toolName == "" {
			return HookOutput{Allow: true}, nil
		}
		if IsBlocked(toolName) {
			return HookOutput{
				Allow:  false,
				Reason: fmt.Sprintf(
					"[policy] tool %q is blocked by default. Set TINY_AGENT_TOOLS_UNBLOCK=%q to allow.",
					input.ToolName, input.ToolName),
			}, nil
		}
		return HookOutput{Allow: true}, nil
	}
}

// RegisterDefaultPolicy adds the built-in block-list handler to the Registry,
// if it is not already present (idempotent).
func RegisterDefaultPolicy(r *Registry, environmentVariableDoc string) {
	// Check if already registered (by comparing handler identity is hard in Go;
	// we use a sentinel flag instead).
	if policyHandlerRegistered {
		return
	}

	r.Register(PreToolUse, BlockListHandler(environmentVariableDoc))
	policyHandlerRegistered = true
}

var policyHandlerRegistered = false

func init() {
	loadPolicy()
}
