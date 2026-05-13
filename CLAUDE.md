# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Build

```bash
go build -o tiny-agent ./cmd
```

Run tests:
```bash
go test ./...
```

There are no tests, no lint configs, and no CI.

## Architecture

```
cmd/          CLI entry point (flag parsing, REPL loop)
pkg/api/      Shared types (Message, ToolCall, ChatCompletionRequest, etc.)
internal/
  agent/      Core orchestration (ReAct loop, context compression)
  config/     Configuration loaders (prompts, MCP servers)
  mcp/        MCP (Model Context Protocol) client (stdio transport, JSON-RPC 2.0)
  provider/   AI provider interface + OpenAI / Ollama implementations
  tool/       Built-in tool definitions + handlers
```

- **cmd/main.go**: Parses flags (`-provider`, `-model`, `-max-tokens`, `-base-url`, `-prompt-file`, `-mcp-file`), reads `OPENAI_API_KEY` (OpenAI only), instantiates `Provider` and `Agent`, runs a REPL loop via `github.com/chzyer/readline`. Handles local commands `exit`, `quit`, and `clear`.
- **pkg/api/types.go**: Shared request/response structs (`Message`, `ToolCall`, `ChatCompletionRequest`, `ChatCompletionResponse`, etc.). Used by `provider`, `agent`, and `tool`.
- **internal/provider/provider.go**: `Provider` interface (`CreateChatCompletion`).
- **internal/provider/openai.go**: OpenAI-compatible HTTP client. POSTs JSON to `{baseURL}/chat/completions`.
- **internal/provider/ollama.go**: Ollama native client. POSTs to `{baseURL}/api/chat`, converts response to `ChatCompletionResponse`, patches missing `tool_call.id`/`type`.
- **internal/tool/registry.go**: Defines the 5 built-in tools as `Tool` structs pairing a JSON schema `ToolDefinition` with a Go `Handler`.
- **internal/tool/builtin.go**: Tool handlers (`read_file`, `write_file`, `execute_command`, `list_directory`, `search_files`). `execute_command` runs via `sh -c`.
- **internal/mcp/client.go**: MCP client managing a single server subprocess over stdio. `Start` sends `initialize`, `ListTools` calls `tools/list`, `CallTool` calls `tools/call`.
- **internal/config/config.go**: `MCPConfig` / `MCPServerConfig` loaders.
- **internal/config/prompt.go**: `PromptConfig` (system + compression prompts) loaders.
- **internal/agent/agent.go**: Core orchestration.
  - `Agent.Run` implements the ReAct loop: append user message → call API → if the model returns `tool_calls`, execute them and append results → repeat until the model returns a plain assistant message.
  - `Agent.maybeCompress` checks whether `estimatedTokens` exceeds 80% of `maxContextTokens`. If so, it calls `compress`.
  - `Agent.compress` keeps the system message and the most recent 8 messages, then sends everything older to the model with a summarization prompt. The summary replaces the old messages in the conversation history. This is an extra API call.
  - Token estimation is a rough heuristic (`len(content)/4` + per-message overhead), updated from the API's `usage.total_tokens` when available.
  - MCP tools are registered with a `{server}__{tool_name}` prefix (e.g. `filesystem__read_file`). `executeToolCall` routes prefixed names to the corresponding `mcp.Client`, otherwise falls through to local `toolMap`.

## Adding a New Tool

### Built-in Tool
1. In `internal/tool/registry.go`, add a new entry to `GetTools()` with both a `ToolDefinition` (JSON schema) and a `Handler` function.
2. In `internal/tool/builtin.go`, implement the handler.
3. No changes to `pkg/api`, `internal/provider`, or `cmd` are required.

### MCP Tool (External Server)
1. Add the server definition to `mcp.json` (or another config file passed via `-mcp-file`).
2. On startup, `agent.NewAgent` automatically connects to the server, lists tools, and registers them with the `{server}__{tool}` prefix.
3. No source code changes are required.

### New Provider
1. In `internal/provider/`, create a new file implementing the `Provider` interface.
2. In `cmd/main.go`, add a new case to the `switch *providerFlag` block.
3. Reuse `pkg/api` types for request/response conversion.

## Work Rules

1. **Do not read `.env` files directly.**
2. **Docs-driven everything.** All design plans, task summaries, and documentation belong under `docs/`.
3. **Summarize completed work.** After finishing a task, write a summary to `docs/summary/*.md`.
