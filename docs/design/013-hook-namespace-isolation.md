# DESIGN-013: Hook Namespace Isolation

**Created**: 2026-09-04
**Status**: Draft — awaiting review
**Author**: tiny-agent maintainer
**Related**: ISSUE-013 (open critique), hooks.go, skills registry

## 1. Problem Statement

The current `hooks.Registry` is a single flat namespace. When multiple skills
(e.g. `/aidlc`, `/review`, `/deploy`) register `PreToolUse` handlers, they
**all fire on every tool invocation** regardless of which skill is currently
active.

Consequences:

- `/aidlc` registers a "block dangerous shell commands" handler → it also
  fires while `/review` is active, blocking legitimate read operations.
- A skill cannot install a "log all tool calls" audit handler without
  also catching tool calls from the base agent or other skills.
- The `Agent.skillRegistry` switches system prompts but has no matching
  mechanism to scope hook visibility.

The result is an **implicit coupling** between all skills via the global
hook space — unexpected, untestable, and a severe foot-gun.

## 2. Non-Goals

- Per-**session** scoping (different users sharing one Agent). That's L3
  and requires Agent multi-tenancy which isn't on the roadmap.
- Per-**MCP-server** scoping (block tool X only from server Y but not Z).
  Too narrow; can be added as a field on HookInput later.
- **Authorized overrides** within a skill. Out of scope for v1.

## 3. Requirements

| # | Requirement | Priority |
|---|-----------|---------|
| R1 | A hook registered by Skill A is invisible to Skill B | MUST |
| R2 | Global (no-skill) hooks always fire (base safety net) | MUST |
| R3 | When no skill is active, only global hooks fire | MUST |
| R4 | When Skill A is active, global + Skill A's hooks fire (in order: global first) | MUST |
| R5 | Skills can chain (one skill activates another); hooks from the full chain fire | SHOULD |
| R6 | Existing code that calls `hookRegistry.Register(...)` keeps working unchanged | MUST |
| R7 | Zero behavioral change if no skill uses namespaced hooks | MUST |

## 4. Proposed Design

### 4.1 Data Model Change

```go
type Registry struct {
    mu       sync.RWMutex
    handlers map[HookType][]Handler  // GLOBAL hooks — backward compat

    // NEW: per-namespace handlers keyed by namespace string.
    // namespace "" is an alias for global (stored in handlers above).
    scoped   map[string]map[HookType][]Handler

    // ... existing fields (timeout, sem, atomic counters, cb, ctx/cancel) ...
}
```

**Invariant**: If a hook is in `handlers`, it is NOT also in `scoped[""]`.
The two maps are distinct storage to keep migration simple.

### 4.2 API — Namespace-Aware Registration

```go
// Register puts a hook in the GLOBAL namespace (public API — unchanged).
func (r *Registry) Register(hookType HookType, handler Handler) {
    r.register("", hookType, handler)
}

// RegisterScoped puts a hook in a namespace. Only fires when that namespace
// is "active" (see 4.3). The namespace string is typically the skill name.
func (r *Registry) RegisterScoped(namespace string, hookType HookType, handler Handler) {
    r.register(namespace, hookType, handler)
}
```

Internal helper:
```go
func (r *Registry) register(namespace string, hookType HookType, handler Handler) {
    r.mu.Lock()
    defer r.mu.Unlock()

    if namespace == "" {
        r.handlers[hookType] = append(r.handlers[hookType], handler)
        return
    }

    if r.scoped == nil {
        r.scoped = make(map[string]map[HookType][]Handler)
    }
    if r.scoped[namespace] == nil {
        r.scoped[namespace] = make(map[HookType][]Handler)
    }
    r.scoped[namespace][hookType] = append(r.scoped[namespace][hookType], handler)
}
```

### 4.3 Active Namespace Stack

The Agent manages a stack of active namespaces. The top of the stack is
the currently-active skill. All namespaces on the stack contribute hooks.

```go
type Agent struct {
    // ... existing fields ...

    // activeNamespaces is a stack. [0] = base agent, rest = skill overrides.
    activeNS   []string
    activeNSMu sync.RWMutex
}

// PushNamespace adds a namespace to the top of the stack.
func (a *Agent) PushNamespace(ns string) {
    a.activeNSMu.Lock()
    defer a.activeNSMu.Unlock()
    a.activeNS = append(a.activeNS, ns)
}

// PopNamespace removes the top namespace.
func (a *Agent) PopNamespace() {
    a.activeNSMu.Lock()
    defer a.activeNSMu.Unlock()
    if len(a.activeNS) > 0 {
        a.activeNS = a.activeNS[:len(a.activeNS)-1]
    }
}

// activeNamespaces returns the full stack (base first).
func (a *Agent) activeNamespaces() []string {
    a.activeNSMu.RLock()
    defer a.activeNSMu.RUnlock()
    result := make([]string, len(a.activeNS)+1)
    copy(result, a.activeNS)
    result[len(result)-1] = "" // always include global at the end
    return result
}
```

> The base agent has namespace `""`. Skills are `"/aidlc"`, `"/review"`.
> Stack semantics: `["/aidlc"]` means "base + aidlc". When `/aidlc` itself
> activates a sub-skill, stack becomes `["/aidlc", "/review"]`.

### 4.4 Fire with Namespace Resolution

```go
func (r *Registry) Fire(ctx context.Context, input HookInput) (bool, string, error) {
    r.mu.RLock()

    // Collect global handlers (always fire).
    var combined []Handler
    combined = append(combined, r.handlers[input.HookType]...)

    // Collect scoped handlers from active namespaces (set by Agent).
    activeNS := r.activeNamespacesProvidedByAgent()
    for _, ns := range activeNS {
        if ns == "" { continue } // already added via r.handlers
        if scoped, ok := r.scoped[ns]; ok {
            combined = append(combined, scoped[input.HookType]...)
        }
    }
    r.mu.RUnlock()

    // ... rest of Fire: semaphore, clone, circuit-breaker, run combined ...
}
```

> **Implementation choice**: To avoid embedding Agent into Registry
> (which creates a cyclic dependency), we use a callback field:
>
> ```go
> type Registry struct {
>     // ...
>     activeNSFunc func() []string  // set by Agent after construction
> }
> ```
>
> Agent does `r.activeNSFunc = a.activeNamespaces` in `NewAgent`.

### 4.5 Execution Order

Handlers fire in this order:

1. **Global** hooks (in registration order)
2. **Skill stack bottom-to-top** (base first, then deeper skills)

This means a base-level "audit logger" sees every call first, then skill-
specific policy runs. A skill can deny a call (Allow=false) before any
deeper skill's handler sees it.

## 5. Migration Path

| Step | Action | Breaking? |
|------|--------|-----------|
| 1 | Add `scoped` map + `RegisterScoped()` API | No |
| 2 | Add `activeNSFunc` callback to Registry | No |
| 3 | Wire Agent to set `activeNSFunc` when using skills | No |
| 4 | Add `PushNamespace()`/`PopNamespace()` calls in skill handlers | No |
| 5 | Future: deprecate direct `.Register()` from skills (warn on use) | Soft |

**Backward compatibility guarantee**: Calling `Register()` (the old API)
puts the hook in the global namespace. It fires for all skills — exactly
as today. Zero behavior change.

## 6. Alternatives Considered

| Alternative | Pros | Cons | Rejected? |
|-------------|------|------|-----------|
| A: Keep global Registry, add `namespace` field to HookInput and filter inside each skill's handler | Zero changes to Registry | Every skill must reimplement filtering. Error-prone. | ✅ Simplicity favored |
| B: Thread-local-like namespace (goroutine-local) | No API changes | Go has no goroutine-local. Using `context.WithValue` everywhere is noisy. | ✅ Too implicit |
| C: Per-skill Registry instance (replace global) | Clean isolation | Breaks global hooks (default policy, safety net). Requires copying global handlers into every skill's registry each fire. | ✅ Couples global + scoped |

## 7. Test Plan

1. **TestScopedIsolation**: Register a deny handler in namespace "A" and an
   allow handler in namespace "B". Fire with only "A" active → denied.
   Fire with only "B" active → allowed.
2. **TestGlobalAlwaysFires**: Global handler fires regardless of active NS.
3. **TestStackedNamespaces**: Both "A" and "B" stacked → both handlers see
   the call (in order global, A, B).
4. **TestBackwardCompat**: Code that uses only `Register()` works exactly
   as before (property test).
5. **TestConcurrentPushPop**: Goroutine pushes NS while another fires;
   no data race (go test -race).

## 8. Open Questions

1. Should activation be via explicit Push/Pop or implicit via skill name
   in the HookInput? Push/Pop is more flexible (supports sub-skills),
   implicit is simpler. **Leaning: explicit**.

2. Should unregistration be namespace-aware? If so, it needs to find the
   handler pointer in a specific namespace. **Deferred** — add when first
   needed.

3. Should we support "namespace wildcards" like `"/aidlc/*"`? Not for v1.
