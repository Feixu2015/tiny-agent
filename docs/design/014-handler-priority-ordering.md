# DESIGN-014: Handler Priority Ordering

**Created**: 2026-09-04
**Status**: Draft - awaiting review
**Author**: tiny-agent maintainer
**Related**: ISSUE-014 (open critique), hooks.go Register/Fire

## 1. Problem Statement

Hook handlers run in **registration order**. A handler registered first
executes first. There is no way to:

- Express "I must run BEFORE that other handler" (a high-priority
  safety check that short-circuits expensive auditing).
- Express "I am a last-resort cleanup handler; my Allow=false is advisory".
- Force a user's handler to run before the built-in block-list policy.

Concrete failure: an operator wants to register a "whitelist everything
in /tmp" handler. The default policy handler (block-list) is registered at
Agent construction and runs first. The whitelist handler runs second and
sees Allow=false already set. The operator has no way to inject their
handler ahead of the default policy without modifying Agent source.

## 2. Requirements

| # | Requirement | Priority |
|---|-----------|---------|
| R1 | Operators can express "this handler runs before the built-in policy" | MUST |
| R2 | Default ordering: user extensions first, safety nets last | MUST |
| R3 | Deterministic execution order for any set of handlers | MUST |
| R4 | Existing Register() calls continue to work without changes | MUST |
| R5 | No performance overhead for the default case (no priorities set) | SHOULD |
| R6 | Priority is a static declaration, not runtime-computed | SHOULD |

## 3. Design Options Considered

### Option A: Priority Int on Registration

```go
func (r *Registry) Register(hookType HookType, handler Handler, priority int)
```

**Pros**: Simple, numeric ordering is easy to reason about.
**Cons**: Priority ints are foot-guns (everyone picks "0", collision resolution
is undefined). Breaking API change.

### Option B: Named Priority Levels (Enum)

```go
type HandlerPriority int

const (
    PriorityOverride HandlerPriority = iota  // user overrides (run first)
    PriorityDefault                          // built-in handlers
    PriorityAudit                            // audit & observability (last)
)
```

**Cons**: Not enough levels — we frequently need "two things at the same
level, but in this order."

### Option C: Tagged Splicing (✓ chosen)

The registry maintains handler lists grouped by **tag**. Each call site
declares which tag it belongs to and the framework declares the ordering
of tags. Within a tag, handlers run in registration order (stable).

```go
// Tag names defined in the framework.
const (
    TagOverride = "override"   // user overrides (env vars, config)
    TagBuiltIn  = "built-in"   // default policy, circuit-breaker
    TagAudit    = "audit"     // audit logging, metrics (advisory)
)

// Execution order: override -> built-in -> audit.
var DefaultTagOrder = []string{TagOverride, TagBuiltIn, TagAudit}
```

## 4. Proposed API

```go
// Register adds to the default priority tag (TagOverride for forwards compat).
// Backward compatible: existing calls work unchanged.
func (r *Registry) Register(hookType HookType, handler Handler) {
    r.RegisterTagged(hookType, TagOverride, handler)
}

// RegisterTagged registers a handler under a specific tag.
// Tags are ordered per Registry.TagOrder (defaults to DefaultTagOrder).
func (r *Registry) RegisterTagged(hookType HookType, tag string, handler Handler) {
    r.mu.Lock()
    defer r.mu.Unlock()
    r.handlers[hookType] = append(r.handlers[hookType], taggedHandler{
        Handler: handler,
        Tag:     tag,
    })
}

// SetTagOrder overrides the tag execution order (rarely needed).
func (r *Registry) SetTagOrder(order []string) {
    r.mu.Lock()
    defer r.mu.Unlock()
    r.TagOrder = order
}
```

### Internal representation

```go
type taggedHandler struct {
    Handler
    Tag string
}

type Registry struct {
    handlers map[HookType][]taggedHandler  // replaces []Handler
    TagOrder []string                      // default: [override, built-in, audit]

    // ... existing fields ...
}
```

### Fire execution with tag ordering

```go
func (r *Registry) Fire(ctx context.Context, input HookInput) (bool, string, error) {
    r.mu.RLock()
    handlers := r.handlers[input.HookType]
    tagOrder := r.TagOrder
    r.mu.RUnlock()

    // Group handlers by tag, preserving order.
    grouped := groupByTag(handlers, tagOrder)

    // Execute in tag order.
    for _, tag := range tagOrder {
        for _, th := range grouped[tag] {
            output, err := r.invokeHandler(ctx, input, th)
            // ... existing logic ...
        }
    }
}
```

Helper:
```go
func groupByTag(handlers []taggedHandler, order []string) map[string][]taggedHandler {
    grouped := make(map[string][]taggedHandler)
    // Init all known tags in declaration order.
    for _, tag := range order {
        grouped[tag] = nil
    }
    for _, h := range handlers {
        grouped[h.Tag] = append(grouped[h.Tag], h)
    }
    return grouped
}
```

## 5. Wire-up at Agent Construction

```go
func NewAgent(...) *Agent {
    hooks.RegisterDefaultPolicy(ag.hooks, "TINY_AGENT_TOOLS_UNBLOCK")
    // RegisterDefaultPolicy now calls RegisterTagged( TagBuiltIn, ... )

    // A user's config hook calls Register( TagOverride, ... )
}
```

Result: operator can put `TINY_AGENT_TOOLS_UNBLOCK` exceptions ahead of
the default block by registering their whitelist handler at TagOverride.

## 6. Backward Compatibility

Existing code:
```go
r.Register(PreToolUse, myHandler)
```

This now registers with `TagOverride`. If the existing handler was an
auditor that should run last, this changes behavior. Mitigation:

- **Migration annotation**: Add a doc comment: "Register() = TagOverride.
  Auditors should use RegisterTagged(TagAudit)."
- **No break in practice**: If only one handler is registered, tag order
  doesn't matter.
- **Gradual migration**: Existing internal handlers can switch from
  `Register` to `RegisterTagged(TagBuiltIn, ...)` one at a time.

## 7. Future Extensions (Out of Scope)

- **Intrapriority ordering**: Allow "after: specific-handler-id" to splice
  between two handlers at the same tag. Needs handler IDs (replace function
  pointer with a struct with name + fn).
- **Dynamic reordering**: A hook itself modifies TagOrder. Powerful but
  introduces recursion hazards. Defer.
- **Priority inheritance with namespaces**: When DESIGN-013 lands, each namespace
  can have its own TagOrder.

## 8. Test Plan

1. **TestTagOrderOverrideBeforeBuiltIn**: Block-list at TagBuiltIn blocks;
   whitelist at TagOverride unblocks. Final result = allowed.
2. **TestAuditAdvisoryLast**: Audit handler (TagAudit) registers advisory
   Allow=false; a functional Allow=true from an earlier tag overrides.
3. **TestUnknownTagAppended**: Handlers with a tag not in TagOrder should
   run last (warning logged).
4. **TestBackwardCompatSingle**: Register + Fire with one handler produces
   identical result before/after.
5. **TestTagOrderConcurrent**: One goroutine reorders tags while another
   fires — no race, no panic.

## 9. Decision

- Use **tagged splicing** over int priorities or enum levels.
- Three default tags cover 95% of use cases; custom tags can be appended.
- `Register()` defaults to TagOverride (forward-looking; saves
  "Register" from being tied to middle position).
