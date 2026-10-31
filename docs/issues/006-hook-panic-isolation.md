# ISSUE-006: Hook System Isolation Defect

**Severity**: Critical (agent crash on hook panic)

## Description

A panic in any user-provided hook handler would crash the entire tiny-agent process. Since hooks are meant for policy enforcement and auditing, a bug in an audit logger should not bring down the agent.

Additionally, a slow hook (e.g. calling an external approval service) would block the entire agent indefinitely.

## Three-Level-Up Fix

### L1 — Minimal: recover() skips panicking handler
- Each handler invocation wrapped in `func() { defer recover() ... }()`.
- If a handler panics, the error is logged and the next handler runs.

### L2 — Proper: per-handler timeout via goroutine + select
- Handlers run in a goroutine; the main loop selects between handler completion and a timeout.
- This handles non-context-aware handlers (e.g. `time.Sleep`) that ignore ctx.Done().
- Default timeout: 30s, configurable via `Registry.Timeout`.

### L3 — Systemic: circuit-breaker + detailed time-out vs error logging
- After `maxConsecutivePanics` (3) consecutive panics, a handler is disabled for 5 minutes.
- If handlers recover after the cooldown, they are silently re-enabled.
- Context.DeadlineExceeded is logged distinctly from handler errors.

## Files Changed

- `internal/hooks/hooks.go`: added Timeout field, circuit-breaker fields + helpers, goroutine+select timeout in Fire()
- `internal/hooks/hooks_test.go`: added TestHookHandlerTimeout, TestCircuitBreakerDisablesHandler

## Verification

```bash
go test ./internal/hooks/... -count=1 -run "TestHookHandlerPanic|TestHookHandlerTimeout|TestCircuitBreakerDisablesHandler" -v
```
