# ISSUE-008: SessionEnd Hook Not Fired on Agent Exit

**Severity**: High (hooks contract violation)

## Description

The Agent exits via multiple paths (EOF, Ctrl+C, Ctrl+D, /exit, SIGINT/SIGTERM), but `SessionEnd` is never fired. This means cleanup/audit handlers registered by AI-DLC workflows never run, causing data loss in state-tracking hooks.

## Root Cause

- `SessionEnd` HookType is defined but never invoked.
- `main.go` exit paths (`return` in for-loop) do not fire the hook.
- No signal handling means SIGINT bypasses the hook entirely.

## Three-Level-Up Fix

### L1 — Minimal: Add FireSessionEnd method + call at end of interactive loop
- Added `(*Agent).FireSessionEnd(ctx)` method that fires the hook.
- Called once at end of interactive loop in main.go.

### L2 — Proper: Ensure normal-exit paths fire the hook
- Non-interactive mode returns immediately; hook fires before returning at end of main().
- `os.Exit` paths in error handling don't fire hooks (acceptable — they are construction errors, not session-ends).

### L3 — Systemic: Signal handling so hooks *always* fire
- SIGINT/SIGTERM captured via `signal.Notify` goroutine.
- On signal, `cancel()` triggers context cancellation which propagates to in-flight operations and then the loop exits naturally.
- SessionEnd hook always runs because the goroutine ends cleanly through the normal return path.

## Files Changed

- `internal/agent/agent.go`: added `FireSessionEnd` method
- `cmd/main.go`: added signal handler goroutine, added `ag.FireSessionEnd()` call at end
- `internal/agent/agent_test.go`: added `TestFireSessionEnd`, `TestFireSessionEndNilRegistry`, `TestGenSessionID`

## Verification

```bash
go test ./internal/agent/... -count=1 -v -run TestFireSessionEnd
```
