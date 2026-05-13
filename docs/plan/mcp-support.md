# Plan: Add MCP Support via mcp.json

## Context
为 tiny-agent 增加 Model Context Protocol (MCP) 支持，允许通过外部 MCP servers 扩展工具能力。配置通过 `mcp.json` 管理，兼容 Claude Desktop 的配置格式。

## Architecture

### 1. mcp.go — MCP Client (stdio transport)

`MCPClient` manages a single MCP server subprocess and speaks JSON-RPC 2.0 over its stdin/stdout.

- `NewMCPClient(name string, cfg MCPServerConfig) *MCPClient`
- `Start(ctx) error` — spawn subprocess, send `initialize`, wait for `initialized` notification.
- `ListTools(ctx) ([]MCPTool, error)` — call `tools/list`.
- `CallTool(ctx, name string, args map[string]interface{}) (string, error)` — call `tools/call`, return `content[0].text` or JSON-serialized result.
- Internal JSON-RPC helpers with auto-incrementing `id`, request/response correlation map protected by `sync.Mutex`, and a background goroutine reading stdout lines.

### 2. config.go — Parse mcp.json

Extend with:

```go
type MCPConfig struct {
    MCPServers map[string]MCPServerConfig `json:"mcpServers"`
}

type MCPServerConfig struct {
    Command string            `json:"command"`
    Args    []string          `json:"args"`
    Env     map[string]string `json:"env"`
}
```

`LoadMCPConfig(path string) (MCPConfig, error)`

### 3. agent.go — Integrate MCP tools into the agent loop

- `Agent` gains `mcpClients map[string]*MCPClient`.
- Modify `NewAgent` signature to accept `mcpConfig MCPConfig`.
  - For each server in config: start `MCPClient`, call `ListTools`, convert each `MCPTool` to `ToolDefinition`.
  - Register under prefixed name: `{server}__{tool_name}` (e.g. `filesystem__read_file`).
  - Store a reverse map `mcpToolMap map[string]*MCPClient` so `executeToolCall` knows which client to call.
- `executeToolCall` checks for `__` prefix; if found, split into server+tool, forward via `MCPClient.CallTool`. Otherwise fall through to existing local `toolMap`.
- `ClearHistory` already keeps the system message; no change needed.

### 4. main.go — Wire it up

- Add `-mcp-file` flag (default `"mcp.json"`).
- Load MCP config if file exists (fail silently/ignore if absent, or log and continue).
- Pass to `NewAgent`.

### 5. Tool Schema Conversion

MCP `inputSchema` is JSON Schema. Map to OpenAI `Parameters`:
- `type` → `type`
- `properties` → `properties`
- `required` → `required`
- For now, ignore nested objects / arrays beyond one level (sufficient for most MCP tools).

### 6. mcp.json Example

```json
{
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "/Users/feixu/Desktop"]
    }
  }
}
```

## Critical Files to Create/Modify
1. `/Users/feixu/Downloads/tiny-agent/mcp.go` — new
2. `/Users/feixu/Downloads/tiny-agent/config.go` — extend with MCP types and loader
3. `/Users/feixu/Downloads/tiny-agent/agent.go` — integrate MCP clients, prefixed tool names, dual dispatch
4. `/Users/feixu/Downloads/tiny-agent/main.go` — add `-mcp-file` flag, pass config to NewAgent
5. `/Users/feixu/Downloads/tiny-agent/mcp.json` — example config file

## Verification
1. Build: `go build ./...`
2. Create `mcp.json` pointing to a local MCP server (e.g. filesystem).
3. Run `./tiny-agent`, ask it to list available tools; verify MCP tools appear with `server__` prefix.
4. Ask the agent to use an MCP tool (e.g. read a file via MCP filesystem server) and confirm it works.
5. Verify local tools (`read_file`, `write_file`, etc.) still work normally.
