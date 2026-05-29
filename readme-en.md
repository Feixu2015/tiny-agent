# tiny-agent

A minimal local coding agent CLI written in Go. Supports OpenAI and Ollama APIs, built-in file and shell tools, MCP external tool extensions, and automatic context compression when usage reaches 80%.

## Features

- **Multi-Provider Support**: OpenAI-compatible API and Ollama local models
- **Built-in Tool Calling**: 5 file and shell operation tools
- **MCP Tool Extensions**: Connect external tool servers via MCP config (e.g., filesystem, fetch)
- **Auto Context Compression**: Automatically summarizes older conversation history when context approaches the limit
- **Status Bar**: Real-time terminal status bar showing current state, tool, elapsed time, model, and token usage
- **Custom Prompts**: Load custom system and compression prompts via JSON file

## Build

```bash
go build -o tiny-agent ./cmd
```

Or use the Makefile:

```bash
make build
```

## Usage

### Basic (OpenAI)

```bash
export OPENAI_API_KEY="sk-..."
./tiny-agent
```

### Ollama Local Model

```bash
./tiny-agent -provider ollama -model qwen2.5-coder:14b
```

### Custom Endpoint / Model

```bash
./tiny-agent \
  -provider openai \
  -base-url "https://api.deepseek.com" \
  -model "deepseek-chat" \
  -max-tokens 32768
```

### Load MCP Tools

```bash
./tiny-agent -mcp-file mcp.json
```

### CLI Commands

| Command | Description |
|---------|-------------|
| `exit` or `quit` | Exit the CLI |
| `clear` | Clear conversation history (keeps system prompt) |

Multiline input: type `\` at the end of a line and press Enter to continue on the next line.

## Tools

### Built-in Tools

The agent can invoke the following built-in tools automatically:

| Tool | Description |
|------|-------------|
| `read_file` | Read file contents |
| `write_file` | Write content to a file (creates parent dirs if needed) |
| `execute_command` | Run a shell command and return stdout/stderr |
| `list_directory` | List files and directories |
| `search_files` | Search for files containing a text pattern |

### MCP External Tools

Specify an MCP config file via `-mcp-file` to automatically connect to external MCP servers on startup. MCP tools are registered with a `{server}__{tool_name}` namespace prefix, e.g., `filesystem__read_file`.

Example `mcp.json`:

```json
{
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp/my-files"]
    }
  }
}
```

## Context Compression

When the estimated token usage reaches 80% of `-max-tokens`, the agent:

1. Keeps the system prompt
2. Keeps the most recent 8 messages
3. Sends the older messages to the model with a summarization prompt
4. Replaces the old block with the generated summary

This allows long coding sessions without manually clearing history.

## Status Bar

During execution, the agent displays a real-time status bar at the bottom of the terminal:

```
▶ execute_command(command=go test ./...)  ⏱ 3.2s          gpt-4o  12.3k/128k
```

The left side shows the current state:
- Tool running: `▶ tool_name(args)  ⏱ 3.2s`
- Model thinking: `◌ thinking  ⏱ 3.2s`
- Idle: `⏎ idle`

The right side shows the current model and estimated token usage (e.g., `gpt-4o  12.3k/128k`).

- Updates every second
- Only active in a terminal (auto-disabled when stderr is redirected or piped)

## Custom Prompts

You can customize the system prompt and compression prompt via `-prompt-file`:

```bash
./tiny-agent -prompt-file prompts.json
```

Example `prompts.json`:

```json
{
  "system_prompt": "You are a helpful coding assistant...",
  "compression_prompt": "Summarize the following conversation concisely..."
}
```
