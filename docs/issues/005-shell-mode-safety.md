# ISSUE-005: Shell Mode Safety Perception Issue

**Severity**: High (user safety)

## Description

The original Shell mode used a yellow prompt (`\033[33m💻`) which gave a "safe" visual cue, identical to warnings. Users could execute destructive shell commands (rm -rf, chmod 000, dd if=/dev/zero) without understanding that Shell mode runs commands as the user's own privilege with NO sandbox.

## Three-Level-Up Fix

### L1 — Minimal: Red prompt + first-enter warning
- Prompt color changed from yellow (`\033[33m`) to bright red (`\033[31m`).
- First shell entry shows bold "⚠ SHELL MODE — NO SANDBOX. Commands run as your user."
- Subsequent entries just show "→ Shell mode".

### L2 — Proper: Warning-once flag
- `firstShellEnter` flag on Manager ensures the warning is not forgotten but not annoying.

### L3 — Systemic: Visual distinction in switch messages
- AI mode: cyan confirmation "→ AI mode"
- Shell mode: red "→ Shell mode"
- Immediate visual cue at every transition, not just first entry.

## Files Changed

- `internal/shellmode/raw_input.go`: red prompt color
- `internal/shellmode/manager.go`: firstShellEnter flag
- `cmd/main.go`: warning messages with NO SANDBOX callout

## Verification

```
cd ~/Downloads/tiny-agent
go build ./...   # builds clean
./tiny-agent -provider ollama -model granite4:3b
# Type ! to verify shell mode shows red prompt and NO SANDBOX warning
```
