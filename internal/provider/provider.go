// DESIGN-015 — provider capability declarations.
//
// Each Provider statically declares which features it supports. Agent uses
// this to decide tool attachment BEFORE the first LLM call, eliminating the
// wasted round-trip inherent in the old reactive (sentinel-error) approach.
package provider

import (
	"context"
	"strings"

	"tiny-agent/pkg/api"
)

// Capabilities is a bitmask of static provider capabilities.
// A Provider SHOULD declare features it has baked in; runtime probing
// (sentinel errors) remains as a last-line fallback.
type Capabilities uint64

const (
	CapTools       Capabilities = 1 << iota // supports tool/function calling
	CapStreaming                            // supports server-sent events
	CapVision                               // supports image_inputs
	CapStructured                           // supports response_format / JSON schema
	CapMultiTurn                            // tested with multi-turn tool_use
)

// String formats the capability set as a human-readable list.
func (c Capabilities) String() string {
	if c == 0 {
		return "none"
	}
	var parts []string
	if c&CapTools != 0 {
		parts = append(parts, "tools")
	}
	if c&CapStreaming != 0 {
		parts = append(parts, "streaming")
	}
	if c&CapVision != 0 {
		parts = append(parts, "vision")
	}
	if c&CapStructured != 0 {
		parts = append(parts, "structured")
	}
	if c&CapMultiTurn != 0 {
		parts = append(parts, "multi-turn")
	}
	return strings.Join(parts, ",")
}

// Provider is the interface for AI model backends.
type Provider interface {
	// CreateChatCompletion sends a chat completion request.
	CreateChatCompletion(ctx context.Context, req api.ChatCompletionRequest) (*api.ChatCompletionResponse, error)

	// Capabilities returns the static capability declaration.
	// Called once after construction. MUST NOT perform network I/O.
	Capabilities() Capabilities

	// Name is a human-readable provider identifier ("ollama", "openai", ...).
	Name() string
}

// BaseProvider provides default method implementations so that simple
// providers don't need to hand-write every function.
type BaseProvider struct{}

// Capabilities (default) advertises CapTools. Providers that genuinely
// don't support tools MUST override this to return 0 (or other relevant
// bits).
func (BaseProvider) Capabilities() Capabilities { return CapTools }

// Name (default) returns "base". Providers SHOULD override.
func (BaseProvider) Name() string { return "base" }

