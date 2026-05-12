# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Build

```bash
go build -o tiny-agent .
```

There are no tests, no lint configs, and no CI. The project uses only the Go standard library.

## Architecture

All source files live in `package main`. There is no internal package split.

- **main.go**: CLI entry point. Parses flags (`-model`, `-max-tokens`, `-base-url`), reads `OPENAI_API_KEY`, instantiates `OpenAIClient` and `Agent`, and runs a simple REPL loop. Handles local commands `exit`, `quit`, and `clear`.
- **openai.go**: Hand-rolled HTTP client for OpenAI-compatible chat completions. Defines request/response structs (`Message`, `ToolCall`, `ChatCompletionRequest`, `ChatCompletionResponse`, etc.). `OpenAIClient.CreateChatCompletion` POSTs JSON to `{baseURL}/chat/completions`.
- **tools.go**: Defines the 5 available tools as a `Tool` struct pairing a JSON schema `ToolDefinition` (exposed to the model) with a Go `Handler` (executed locally). Tools: `read_file`, `write_file`, `execute_command`, `list_directory`, `search_files`. `execute_command` runs via `sh -c`.
- **agent.go**: Core orchestration.
  - `Agent.Run` implements the ReAct loop: append user message → call API → if the model returns `tool_calls`, execute them and append results → repeat until the model returns a plain assistant message.
  - `Agent.maybeCompress` checks whether `estimatedTokens` exceeds 80% of `maxContextTokens`. If so, it calls `compress`.
  - `Agent.compress` keeps the system message and the most recent 8 messages, then sends everything older to the model with a summarization prompt. The summary replaces the old messages in the conversation history. This is an extra API call.
  - Token estimation is a rough heuristic (`len(content)/4` + per-message overhead), updated from the API's `usage.total_tokens` when available.

## Adding a New Tool

1. In `tools.go`, add a new entry to `GetTools()` with both a `ToolDefinition` (JSON schema) and a `Handler` function.
2. In `agent.go`, the tool is automatically registered by name in `NewAgent` via the loop over `GetTools()`.
3. No changes to `openai.go` or `main.go` are required.
