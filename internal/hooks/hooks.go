// Package hooks provides a lifecycle hook system inspired by Claude Code hooks.
// Hooks intercept tool calls (PreToolUse, PostToolUse), session events
// (SessionStart, SessionEnd), and user events (UserPromptSubmit) to enforce
// approval gates, audit logging, and state management for AI-DLC workflows.
package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"time"
)

// HookType enumerates the supported hook lifecycle events.
type HookType string

const (
	PreToolUse       HookType = "PreToolUse"
	PostToolUse      HookType = "PostToolUse"
	UserPromptSubmit HookType = "UserPromptSubmit"
	SessionStart     HookType = "SessionStart"
	SessionEnd       HookType = "SessionEnd"
	Stop             HookType = "Stop"
	PreCompact       HookType = "PreCompact"
	SubagentStop     HookType = "SubagentStop"
)

// Tag is a priority class for hook execution order. Tags declared earlier
// in TagOrder run first; handlers within the same tag run in registration
// order (stable).

type Tag string

const (
	// TagOverride handlers run BEFORE built-in policy. Operators register
	// overrides (env-var-driven whitelists) here to beat the safety net.
	TagOverride Tag = "override"
	// TagBuiltIn is the default for Agent-registered handlers (policy,
	// circuit-breaker observer, etc.).
	TagBuiltIn Tag = "built-in"
	// TagAudit handlers run LAST — typically advisory-only loggers that
	// must not influence Allow/deny decisions.
	TagAudit Tag = "audit"
)

// DefaultTagOrder is the built-in execution order.
var DefaultTagOrder = []Tag{TagOverride, TagBuiltIn, TagAudit}

type taggedHandler struct {
	Handler
	Tag Tag
}

// HookInput is the context passed to each hook handler.
type HookInput struct {
	HookType   HookType       `json:"hook_type"`
	ToolName   string         `json:"tool_name,omitempty"`
	ToolArgs   map[string]any `json:"tool_args,omitempty"`
	ToolResult string         `json:"tool_result,omitempty"`
	UserPrompt string         `json:"user_prompt,omitempty"`
	SessionID  string         `json:"session_id,omitempty"`
	Source     string         `json:"source,omitempty"` // startup, resume, clear, compact
	CWD        string         `json:"cwd,omitempty"`
	RawJSON    json.RawMessage `json:"raw_json,omitempty"`
	Detail     string         `json:"detail,omitempty"` // generic slot; Stop hook carries LLM final content
}

// HookOutput is what a hook handler returns.
type HookOutput struct {
	Allow    bool   `json:"allow"`              // PreToolUse: allow or block
	Reason   string `json:"reason,omitempty"`   // Block reason or advisory message
	Output   string `json:"output,omitempty"`   // Output to inject (e.g. context)
	Command  string `json:"command,omitempty"`  // Optional command to execute
	Advisory bool   `json:"advisory,omitempty"` // If true, don't enforce block (just warn)
}

// Clone returns a deep copy of HookInput so that handler mutations
// (to ToolArgs, RawJSON, or any map/slice field) do not leak to
// subsequent handlers. ToolArgs is copied via JSON round-trip so nested
// maps/slices are deep-copied, not shared (DESIGN-016 fix 4.5).
func (in HookInput) Clone() HookInput {
	clone := HookInput{
		HookType:   in.HookType,
		ToolName:   in.ToolName,
		ToolResult: in.ToolResult,
		UserPrompt: in.UserPrompt,
		SessionID:  in.SessionID,
		Source:     in.Source,
		CWD:        in.CWD,
		Detail:     in.Detail,
	}

	if in.ToolArgs != nil {
		clone.ToolArgs = deepCopyMap(in.ToolArgs)
	}
	if in.RawJSON != nil {
		clone.RawJSON = append([]byte(nil), in.RawJSON...)
	}

	return clone
}

// deepCopyMap performs a recursive deep copy of a map[string]any using JSON
// round-trip. Fall back to shallow copy on marshal failure.
func deepCopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	buf, err := json.Marshal(m)
	if err != nil {
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	var copied map[string]any
	if err := json.Unmarshal(buf, &copied); err != nil {
		for k, v := range m {
			out[k] = v
		}
		return out
	}
	return copied
}

// Handler is a function that processes a hook event.
type Handler func(ctx context.Context, input HookInput) (HookOutput, error)

// Registry holds all registered hook handlers by type.
//
// Handlers live in one of two stores:
//   - handlers[HookType] — GLOBAL hooks that always fire (backward compat).
//   - scoped[ns][HookType] — per-namespace hooks that only fire when ns is
//     on the Agent's active-namespace stack (DESIGN-013).
// Handlers carry a Tag (override / built-in / audit) that determines
// execution order within each collection.
type Registry struct {
	mu     sync.RWMutex
	handlers map[HookType][]taggedHandler
	scoped   map[string]map[HookType][]taggedHandler

	// activeNSFunc returns the current active-namespace stack (base first).
	// If nil, only global handlers fire (backward-compatible behavior).
	activeNSFunc func() []string

	// TagOrder is the priority order for tags. Defaults to DefaultTagOrder.
	TagOrder []Tag

	// L2: per-handler execution timeout (0 = default 30s)
	Timeout time.Duration

	// L3: circuit-breaker state per handler pointer
	cbMu       sync.Mutex
	panicCount map[uintptr]int       // consecutive panics per handler
	disabled   map[uintptr]time.Time // handler -> disabled until

	// ISSUE-009: goroutine bound so slow handlers cannot leak arms-length
	// goroutines without limit.
	sem       chan struct{}        // buffered semaphore, caps concurrency
	active    atomic.Int64         // currently-running handlers (for health/observability)
	totalRuns atomic.Int64         // total handler invocations ever
	totalTOs  atomic.Int64         // total timeout-triggered aborts

	// L3: cancel for all in-flight handler goroutines when Close() is called.
	ctx    context.Context
	cancel context.CancelFunc
}

// MaxConcurrentHandlers is the default cap on in-flight hook goroutines.
const MaxConcurrentHandlers = 32

// NewRegistry creates a new hook registry.
func NewRegistry() *Registry {
	ctx, cancel := context.WithCancel(context.Background())
	return &Registry{
		handlers:   make(map[HookType][]taggedHandler),
		scoped:     make(map[string]map[HookType][]taggedHandler),
		TagOrder:   append([]Tag(nil), DefaultTagOrder...),
		panicCount: make(map[uintptr]int),
		disabled:   make(map[uintptr]time.Time),
		sem:        make(chan struct{}, MaxConcurrentHandlers),
		ctx:        ctx,
		cancel:     cancel,
	}
}

// SetActiveNSFunc installs the callback that Fire uses to resolve the active
// namespace stack. Agent wires this to its own namespace push/pop machinery
// (DESIGN-013).
func (r *Registry) SetActiveNSFunc(fn func() []string) {
	r.activeNSFunc = fn
}

// ActiveHandlers returns the number of in-flight hook goroutines.
func (r *Registry) ActiveHandlers() int64 {
	return r.active.Load()
}

// Stats returns total runs and total timeout aborts.
func (r *Registry) Stats() (runs, timeouts int64) {
	return r.totalRuns.Load(), r.totalTOs.Load()
}

// Close signals all in-flight handler goroutines to halt cooperatively.
// Handlers that select on ctx.Done() will exit promptly; others run to
// completion but are bounded by MaxConcurrentHandlers semaphore.
func (r *Registry) Close() {
	r.cancel()
}

// circuitBreakerKey identifies a handler for circuit-breaking.
func circuitBreakerKey(h Handler) uintptr {
	return reflect.ValueOf(h).Pointer()
}

// maxConsecutivePanics before a handler is disabled.
const maxConsecutivePanics = 3

// disableDuration how long a tripped handler stays disabled (0 = must restart).
const disableDuration = 5 * time.Minute

// isDisabledHandler checks and clears the circuit-breaker for a raw handler.
func (r *Registry) isDisabledHandler(h Handler) bool {
	key := circuitBreakerKey(h)
	r.cbMu.Lock()
	defer r.cbMu.Unlock()

	until, ok := r.disabled[key]
	if !ok {
		return false
	}
	// If the deadline has passed, re-enable it.
	if !until.IsZero() && time.Now().After(until) {
		delete(r.disabled, key)
		r.panicCount[key] = 0
		return false
	}
	return true
}

// recordPanic updates the circuit-breaker after a panic. Returns true if now tripped.
func (r *Registry) recordPanic(th taggedHandler) bool {
	key := circuitBreakerKey(th.Handler)
	r.cbMu.Lock()
	defer r.cbMu.Unlock()

	r.panicCount[key]++
	if r.panicCount[key] >= maxConsecutivePanics {
		r.disabled[key] = time.Now().Add(disableDuration)
		return true
	}
	return false
}

// isDisabled adapts the circuit-breaker API for tagged handlers.
func (r *Registry) isDisabled(th taggedHandler) bool {
	return r.isDisabledHandler(th.Handler)
}

// recordPanicHandler updates the circuit-breaker after a panic.
func (r *Registry) recordPanicHandler(th taggedHandler) bool {
	key := circuitBreakerKey(th.Handler)
	r.cbMu.Lock()
	defer r.cbMu.Unlock()

	r.panicCount[key]++
	if r.panicCount[key] >= maxConsecutivePanics {
		r.disabled[key] = time.Now().Add(disableDuration)
		return true
	}
	return false
}

// Register adds a GLOBAL handler at the default tag (TagOverride).
// Backward compatible: existing call sites keep working unchanged;
// the hook fires regardless of which namespace is active.
func (r *Registry) Register(hookType HookType, handler Handler) {
	r.register("", hookType, TagOverride, handler)
}

// RegisterTagged adds a GLOBAL handler with an explicit execution-order tag.
func (r *Registry) RegisterTagged(hookType HookType, tag Tag, handler Handler) {
	r.register("", hookType, tag, handler)
}

// RegisterScoped adds a handler at the default tag (TagOverride) to a
// NAMESPACE. It only fires when that namespace is on the Agent's active
// namespace stack (DESIGN-013). The namespace string is typically a skill
// name like "/aidlc".
func (r *Registry) RegisterScoped(namespace string, hookType HookType, handler Handler) {
	r.register(namespace, hookType, TagOverride, handler)
}

// register is the internal helper that routes either to the global store
// (namespace == "") or a per-namespace scoped store.
func (r *Registry) register(namespace string, hookType HookType, tag Tag, handler Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()

	th := taggedHandler{Handler: handler, Tag: tag}
	if namespace == "" {
		r.handlers[hookType] = append(r.handlers[hookType], th)
		return
	}
	if r.scoped[namespace] == nil {
		r.scoped[namespace] = make(map[HookType][]taggedHandler)
	}
	r.scoped[namespace][hookType] = append(r.scoped[namespace][hookType], th)
}

func (r *Registry) SetTagOrder(order []Tag) {
	r.mu.Lock()
	r.TagOrder = append([]Tag(nil), order...)
	r.mu.Unlock()
}

// Fire executes all handlers for a hook type in tag order.
// For PreToolUse: if any handler returns Allow=false (non-advisory), the call is blocked.
// For PostToolUse: handlers run but don't block.
func (r *Registry) Fire(ctx context.Context, input HookInput) (bool, string, error) {
	r.mu.RLock()

	// Collect GLOBAL handlers (always fire).
	var handlers []taggedHandler
	handlers = append(handlers, r.handlers[input.HookType]...)

	// DESIGN-013: Collect NAMESPACED handlers from the active stack.
	// Order: base agent namespace first, then each skill bottom-to-top.
	if r.activeNSFunc != nil {
		for _, ns := range r.activeNSFunc() {
			if ns == "" {
				continue // "" is the global namespace; already added above
			}
			if scoped, ok := r.scoped[ns]; ok {
				handlers = append(handlers, scoped[input.HookType]...)
			}
		}
	}
	tagOrder := r.TagOrder
	r.mu.RUnlock()

	timeout := r.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}

	allowed := true
	var combinedOutput string

	// Group handlers by tag, preserving registration order within each tag.
	grouped := make(map[Tag][]taggedHandler)
	// Init all known tags in TagOrder, plus collect unknown tags at end.
	seenTags := make(map[Tag]bool)
	for _, th := range handlers {
		grouped[th.Tag] = append(grouped[th.Tag], th)
		seenTags[th.Tag] = true
	}
	orderedTags := make([]Tag, 0, len(tagOrder)+1)
	for _, t := range tagOrder {
		if seenTags[t] {
			orderedTags = append(orderedTags, t)
		}
	}
	for t := range seenTags {
		found := false
		for _, ot := range tagOrder {
			if ot == t {
				found = true
				break
			}
		}
		if !found {
			orderedTags = append(orderedTags, t)
		}
	}

	// hookResult is the internal channel message type.
	type hookResult struct {
		out HookOutput
		err error
	}

	// Fire handler groups in tag order (override first, built-in second, audit last).
	for _, tag := range orderedTags {
		handlersInTag := grouped[tag]

		for _, th := range handlersInTag {
			h := th.Handler // extract the handler function

			// Skip handlers that tripped the circuit-breaker.
			if r.isDisabled(th) {
				continue
			}

			// Copy-on-fire: each handler sees a private input copy.
			handlerInput := input
			if len(handlers) > 1 {
				handlerInput = input.Clone()
			}

			// ISSUE-009 L2: semaphore backpressure.
			select {
			case r.sem <- struct{}{}:
			case <-ctx.Done():
				return false, "", ctx.Err()
			}

			r.active.Add(1)
			r.totalRuns.Add(1)
			handlerCtx, handlerCancel := context.WithCancel(ctx)
			if timeout > 0 {
				handlerCtx, handlerCancel = context.WithTimeout(handlerCtx, timeout)
			}
			// ISSUE-009 L3: Close() propagates to in-flight handlers.
			go func() {
				select {
				case <-r.ctx.Done():
					handlerCancel()
				case <-handlerCtx.Done():
				}
			}()

			resultCh := make(chan hookResult, 1)
			go func(h Handler, in HookInput) {
				defer func() { <-r.sem }()
				defer handlerCancel()
				defer r.active.Add(-1)

				var out HookOutput
				var err error
				func() {
					defer func() {
						if rec := recover(); rec != nil {
							resultCh <- hookResult{err: fmt.Errorf("PANIC:%v", rec)}
						}
					}()
					out, err = h(handlerCtx, in)
				}()
				resultCh <- hookResult{out: out, err: err}
			}(h, handlerInput)

			var output HookOutput
			var err error
			panicked := false
			select {
			case <-time.After(timeout):
				err = context.DeadlineExceeded
				r.totalTOs.Add(1)
			case res := <-resultCh:
				if res.err != nil {
					if msg := res.err.Error(); len(msg) > 6 && msg[:6] == "PANIC:" {
						panicked = true
						fmt.Fprintf(os.Stderr, "[hooks] PANIC in %s handler: %v (skipped)\n", input.HookType, msg[6:])
					} else {
						err = res.err
					}
				} else {
					output = res.out
				}
			}

			if panicked {
				if r.recordPanicHandler(th) {
					fmt.Fprintf(os.Stderr, "[hooks] handler (tag=%s) disabled for %v after %d consecutive panics\n", th.Tag, disableDuration, maxConsecutivePanics)
				}
				continue
			}
			if err != nil {
				if err == context.DeadlineExceeded {
					fmt.Fprintf(os.Stderr, "[hooks] %s handler (tag=%s) timed out after %v (skipped)\n", input.HookType, th.Tag, timeout)
				} else {
					fmt.Fprintf(os.Stderr, "[hooks] %s handler (tag=%s) error: %v\n", input.HookType, th.Tag, err)
				}
				continue
			}

			if input.HookType == PreToolUse && !output.Allow && !output.Advisory {
				allowed = false
				if output.Reason != "" {
					combinedOutput += output.Reason + "\n"
				}
				break
			}

			if output.Output != "" {
				combinedOutput += output.Output + "\n"
			}
		}

		// If this tag already denied, we break out of tag order.
		// A deny from an earlier tag overrides later tags.
		if !allowed {
			break
		}
	}

	return allowed, combinedOutput, nil
}

// FirePreToolUse is a convenience for PreToolUse hooks.
func (r *Registry) FirePreToolUse(ctx context.Context, toolName string, args map[string]any) (bool, string, error) {
	cwd, _ := os.Getwd()
	return r.Fire(ctx, HookInput{
		HookType: PreToolUse,
		ToolName: toolName,
		ToolArgs: args,
		CWD:      cwd,
	})
}

// FirePostToolUse is a convenience for PostToolUse hooks.
func (r *Registry) FirePostToolUse(ctx context.Context, toolName string, args map[string]any, result string) (string, error) {
	_, output, err := r.Fire(ctx, HookInput{
		HookType:   PostToolUse,
		ToolName:   toolName,
		ToolArgs:   args,
		ToolResult: result,
	})
	return output, err
}

// FireSessionStart is a convenience for SessionStart hooks.
func (r *Registry) FireSessionStart(ctx context.Context, sessionID string, source string) (string, error) {
	cwd, _ := os.Getwd()
	_, output, err := r.Fire(ctx, HookInput{
		HookType:  SessionStart,
		SessionID: sessionID,
		Source:    source,
		CWD:       cwd,
	})
	return output, err
}

// FireUserPromptSubmit is a convenience for UserPromptSubmit hooks.
func (r *Registry) FireUserPromptSubmit(ctx context.Context, prompt string) (string, error) {
	cwd, _ := os.Getwd()
	_, output, err := r.Fire(ctx, HookInput{
		HookType:   UserPromptSubmit,
		UserPrompt: prompt,
		CWD:        cwd,
	})
	return output, err
}

// ToolListMatcher matches any tool in the given list.
func ToolListMatcher(tools []string, handler Handler) Handler {
	set := make(map[string]bool)
	for _, t := range tools {
		set[t] = true
	}
	return func(ctx context.Context, input HookInput) (HookOutput, error) {
		if !set[input.ToolName] {
			return HookOutput{Allow: true}, nil
		}
		return handler(ctx, input)
	}
}

// ResolveProjectDir derives the project root from a hook file path or CWD.
func ResolveProjectDir(hookFilePath string) string {
	if hookFilePath != "" {
		abs, err := filepath.Abs(hookFilePath)
		if err == nil {
			return filepath.Dir(filepath.Dir(abs))
		}
	}
	cwd, _ := os.Getwd()
	return cwd
}
