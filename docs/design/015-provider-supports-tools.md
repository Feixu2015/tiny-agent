# DESIGN-015: provider.SupportsTools() Static Declaration

**Created**: 2026-09-04
**Status**: Draft — awaiting review
**Author**: tiny-agent maintainer
**Related**: ISSUE-015 (open critique), provider interface, ISSUE-004
             (sentinel errors), Agent tool fallback logic

## 1. Problem Statement

Provider tool-capability detection is currently **reactive**: Agent fires
a tool-using LLM call; if the API responds with 400/422 and the error
message contains "tool" and "function", Agent wraps as sentinel error
`ErrUnsupportedTools` and falls back to tool-free mode.

Problems:

| # | Issue | Severity |
|---|-------|----------|
| 1 | First tool call wastes an entire LLM round-trip (~2-5s wasted) | High |
| 2 | Substring matching `"tool" + "function"` is fragile (422 from other reasons also fire) | Medium |
| 3 | Providers that "partially" support tools (e.g. tools with no parameters) silently fail | Medium |
| 4 | Provider metadata is potentially known at construction time — we're choosing to discover it at runtime | Design flaw |
| 5 | Status UI can't report "model uses tools" vs "model doesn't" until first failure | Low |

## 2. Requirements

| # | Requirement | Priority |
|---|-----------|---------|
| R1 | Provider declares tool support capability at construction time | MUST |
| R2 | Agent uses the static declaration to decide tool attaching BEFORE first fire | MUST |
| R3 | Agent still falls back gracefully if static declaration was wrong (runtime override) | MUST |
| R4 | All existing implementations (Ollama, OpenAI, Mock) must compile after change | MUST |
| R5 | Mock provider must be configurable to test both tool/no-tool branches easily | SHOULD |
| R6 | Capability must account for "supports tools but not N tools" parameter limits | SHOULD |

## 3. Provider Interface Change

### 3.1 Current Interface

```go
type Provider interface {
    CreateChatCompletion(ctx context.Context, req ChatCompletionRequest) (*ChatCompletionResponse, error)
    Name() string
}
```

### 3.2 Proposed Interface

```go
// Capabilities is a bitmask of provider capabilities.
type Capabilities uint64

const (
    CapTools       Capabilities = 1 << iota  // supports tool/function calling
    CapStreaming                             // supports server-sent events
    CapVision                                // supports image_inputs
    CapStructured                            // supports response_format / json_schema
    CapMultiTurn                             // tested with multi-turn tool_use
)

type Provider interface {
    CreateChatCompletion(ctx context.Context, req ChatCompletionRequest) (*ChatCompletionResponse, error)

    // Capabilities returns the static capability declaration.
    // Called once after construction. SHOULD NOT perform network I/O.
    Capabilities() Capabilities

    Name() string
}
```

### 3.3 Idempotent Extension: Optional Warm-Up Verification

For providers whose static declaration needs a one-time network check
(e.g. pull model metadata from `/api/show`), add an optional interface:

```go
// WarmUper optionally verifies declarations via a single handshake.
// Not called by default; Agent can call it in a background goroutine.
type WarmUper interface {
    WarmUp(ctx context.Context) error  // must not block CreateChatCompletion
}
```

Most providers (Ollama, OpenAI) don't need this — their declaration is
from configuration, not runtime probing. Providers that DO need it can
opt in without forcing everyone to implement a no-op `WarmUp`.

## 4. Implementation — Per-Provider

### 4.1 OpenAI Provider (openai.go)

```go
func (c *OpenAIOllamaClient) Capabilities() Capabilities {
    return CapTools | CapStreaming | CapStructured
}

// Name stays "openai-compatible".
```

Rationale: All OpenAI-API-compatible servers (including llama-server,
vLLM, LocalAI, Together) support tools and streaming. Structured output
is supported by recent API versions.

### 4.2 Ollama Provider (ollama.go)

```go
func (c *OllamaClient) Capabilities() Capabilities {
    // Ollama 0.1.27+ supports tools but not all models loaded into Ollama
    // advertise it. We still claim CapTools here — runtime call will
    // verify and Agent will downgrade if needed.
    //
    // Future: this could be parameterized per-model via NewOllamaClient.
    return CapTools | CapStreaming
}
```

### 4.3 Mock Provider (for tests)

```go
type MockProvider struct {
    Capabilities Capabilities
    // ...
}

func (m *MockProvider) Capabilities() Capabilities { return m.Capabilities }
```

## 5. Agent Integration

### 5.1 Current Flow (Reactive)

```
Agent.Run()
  ↓
  include tools in request (optimistic)
  ↓
  provider returns 400 "tools not supported"
  ↓
  wrap as ErrUnsupportedTools
  ↓
  strip tools from toolMap, retry
```

### 5.2 New Flow (Proactive)

```
Agent(provider, model, ...)
  ↓
  if provider.Capabilities() & CapTools != 0 {
      a.toolRegistration = "full"       // attach tools as usual
  } else if a.skillRegistry.hasAny() {
      a.toolRegistration = "skill-commands-only"  // keep /aidlc etc.
  } else {
      a.toolRegistration = "none"        // bare LLM
  }
  // Still install sentinel-error fallback in case Capabilities was wrong.

Agent.Run()
  ↓
  use a.toolRegistration to decide tool inclusion immediately
  ↓
  if provider errors with unsupported-tool AND we had registered tools:
      retroactively set a.capOverride = false, retry
```

### 5.3 Sentinel Error Compatibility

The `ErrUnsupportedTools` sentinel (ISSUE-004) remains as a **last-line
defense** for cases where the static declaration was incorrect (user
started Agent with `granite4:3b` from Ollama which advertises tool support
but the model doesn't actually support it — some gguf variants fail anyway).

```go
func (a *Agent) Run(ctx, input) (string, error) {
    req := a.buildRequest(input)

    resp, err := a.provider.CreateChatCompletion(ctx, req)
    if err != nil && errors.Is(err, provider.ErrUnsupportedTools) &&
       a.capOverride == nil && len(a.tools) > 0 {
        // Runtime correction: provider lied about capabilities.
        a.capOverride = false
        req.Tools = nil  // drop tools
        resp, err = a.provider.CreateChatCompletion(ctx, req)
    }
    // ...
}
```

## 6. Backward Compatibility

### 6.1 Interface Extension

Adding a method to the `Provider` interface **breaks all existing
implementations**. Mitigation:

```go
// provider.go — include an embeddable struct so implementers don't
// need to implement every method.

type BaseProvider struct{}

func (BaseProvider) Capabilities() Capabilities { CapTools }

// Implementers that embed BaseProvider get CapTools for free.
type MyProvider struct {
    BaseProvider
    // ... only CreateChatCompletion needs to be overridden
}
```

> **Trade-off**: Embedding keeps the API stable but silently defaults
> to "supports tools". Providers that genuinely don't support tools MUST
> override `Capabilities()` to return 0. Acceptable because: (a) most
> LLM backends do support tools now, (b) the runtime fallback catches
> the rare case where the silent default is wrong.

### 6.2 Alternatives Rejected

| Alternative | Rejected Because |
|-------------|-----------------|
| Add `SupportsTools() bool` only (no Capabilities) | Too narrow; we'll want to add CapVision, CapStructured later and wouldn't want another breaking change |
| Add capability as a field on the Provider struct (interface stays same) | Fields can't go on interfaces in Go; would require turning Provider into a struct, which breaks the mock-based testing model |
| Query provider over HTTP (`/v1/models`) at construction | Adds network dependency to what should be a static declaration; breaks offline tests |

## 7. UI Integration

StatusBar gains a new line:

```
[tools: YES] [streaming: YES] [model: granite4:3b]  (from Capabilities)
```

When capability is downgraded at runtime:

```
[tools: NO*] [model: granite4:3b]  (*declared YES, runtime fallback)
```

## 8. Testing Plan

1. **TestProviderCapabilitiesOpenAI**: OpenAI provider reports CapTools +
   CapStreaming + CapStructured.
2. **TestProviderCapabilitiesOllama**: Ollama provider reports CapTools +
   CapStreaming.
3. **TestMockProviderConfigurable**: Mock provider with Capabilities=0
   makes Agent not attach tools.
4. **TestAgentProactiveNoTools**: Agent with provider(Capabilities=0) sends
   zero tools in first request (count via MockProvider).
5. **TestRuntimeFallback**: Provider declares CapTools but returns 400
   anyway → Agent drops tools and retries with success.
6. **TestBaseProviderDefault**: A provider embedding BaseProvider
   without overriding gets CapTools for free (compile-time check).
7. **TestStatusUI-tools-flag**: StatusBar shows "tools: NO*" when
   runtime-fallback happened.

## 9. Migration Steps

| Step | Action | Impact |
|------|--------|--------|
| 1 | Add `Capabilities()` to `Provider` interface + `BaseProvider` default | All impls gain method for free |
| 2 | `OllamaClient` overrides `Capabilities()` if it wants tighter bounds | Optional |
| 3 | `Agent` reads `Capabilities()` at construction, decides toolRegistration | Reduces wasted round-trips |
| 4 | `OpenAIOllamaClient` overrides `Capabilities()` to add CapStructured | Optional enhancement |
| 5 | Update mock_provider in tests | Straightforward |
| 6 | Add `*` indicator on StatusBar for runtime overrides | Cosmetic |

## 10. Open Questions

1. Should `Capabilities()` be allowed to return different values over
   time (e.g. after a loading a new model into Ollama)? **Answer: yes**,
   but only at the sub-minute timescale. Agent caches capability for a
   Run session. Document "do not change within a single Agent lifetime."

2. Should we expose Capabilities to hooks/user for runtime queries?
   **Answer: yes**, via a new `HookInput.ProviderCapabilities` field
   on the `SessionStart` hook input. Deferred.

3. Do we need a `String()` method for pretty-printing capabilities in
   logs/UI? Maybe, but bitmask + a helper `Capabilities.String()` is
   sufficient. For now just use `%08b` formatting where needed.
