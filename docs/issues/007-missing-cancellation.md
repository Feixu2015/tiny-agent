# ISSUE-007: Missing Cancellation / Timeout

**Severity**: High (agent can hang indefinitely)

## Description

Two sources of unbounded blocking had no timeout:

1. `internal/agent/compress.go`: The compress summary request could hang forever if the model endpoint was slow or the connection stalled.
2. `internal/mcp/client.go`: The readLoop had no done channel — once started, its goroutine lived for the entire session even if the client was closed, leaking goroutines. Close() could block waiting for subprocess cleanup that never completed.

## Three-Level-Up Fix

### L1 — Minimal: done channel on MCP readLoop
- `done chan struct{}` created in NewClient().
- readLoop closes `done` on exit.
- Start() derives a cancellable sub-context; readLoop respects ctx.Done().

### L2 — Proper: compress timeout via context
- `maybeCompress` wraps the call with `context.WithTimeout(ctx, 60s)`.
- If summary request exceeds 60s, the context fires and the call fails (surgical skip).

### L3 — Systemic: graceful close with timeout + pending clean-up
- Close() signals cancel(), kills subprocess, then waits on `done` with a 2s bound.
- If readLoop is blocked on a hung subprocess pipe, Close proceeds anyway.
- All pending request channels are closed so request() returns promptly instead of leaking callers.

## Files Changed

- `internal/agent/compress.go`: added compressTimeout const, wrapped maybeCompress in WithTimeout
- `internal/mcp/client.go`: added cancel/done fields, updated Start/Close/readLoop

## Verification

```bash
go build ./...   # success — no compile-time flaws
go test ./internal/agent/... ./internal/mcp/... -count=1
```
