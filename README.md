# tiny-agent

A minimal local coding agent CLI written in Go. It supports OpenAI-compatible APIs, function calling for common coding tasks, and automatic context compression when usage reaches 80%.

## Features

- **OpenAI-compatible API**: Works with OpenAI, Azure, local LLMs (vLLM, Ollama, etc.)
- **Tool Calling**: 5 built-in tools for file and shell operations
- **Auto Context Compression**: Automatically summarizes older conversation history when context approaches the limit
- **Status Bar**: Real-time display of current tool name, arguments, and elapsed time during execution
- **Zero Dependencies**: Uses only Go standard library

## Build

```bash
go build -o tiny-agent .
```

## Usage

### Basic

```bash
export OPENAI_API_KEY="sk-..."
./tiny-agent
```

### Custom Endpoint / Model

```bash
./tiny-agent \
  -base-url "https://api.deepseek.com" \
  -model "deepseek-v4-flash" \
  -max-tokens 32768
```

### CLI Commands

| Command | Description |
|---------|-------------|
| `exit` or `quit` | Exit the CLI |
| `clear` | Clear conversation history (keeps system prompt) |

## Tools

The agent can invoke the following tools automatically:

| Tool | Description |
|------|-------------|
| `read_file` | Read file contents |
| `write_file` | Write content to a file (creates parent dirs if needed) |
| `execute_command` | Run a shell command and return stdout/stderr |
| `list_directory` | List files and directories |
| `search_files` | Search for files containing a text pattern |

## Context Compression

When the estimated token usage reaches 80% of `-max-tokens`, the agent:

1. Keeps the system prompt
2. Keeps the most recent 8 messages
3. Sends the older messages to the model with a summarization prompt
4. Replaces the old block with the generated summary

This allows long coding sessions without manually clearing history.

## Status Bar

During execution, the agent displays a real-time status bar on stderr showing the current tool and elapsed time:

```
▶ execute_command(command=go test ./...)  ⏱ 3.2s
```

- Updates every second while a tool is running
- Disappears automatically when execution completes
- Only active in a terminal (no-op when stderr is redirected or piped)
