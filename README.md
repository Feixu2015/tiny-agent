# tiny-agent

一个极简的本地编程 Agent CLI，使用 Go 编写。支持 OpenAI、OpenAI 兼容 API 和 Ollama，提供文件与 Shell 工具、MCP 扩展、会话持久化、AI/Shell 双模式、AI-DLC 工作流和自动上下文压缩。

## 特性

- **多 Provider 支持**：OpenAI、OpenAI 兼容 API、Ollama 本地模型
- **内置工具调用**：文件读写与编辑、目录遍历、内容搜索、Shell 命令执行
- **MCP 工具扩展**：通过 MCP 配置文件接入外部工具服务器
- **AI/Shell 双模式**：在 AI 对话与直接执行 Shell 命令之间快速切换
- **会话持久化**：自动保存交互式会话，支持列表、恢复和历史查看
- **AI-DLC 工作流**：通过 `/aidlc` 管理 AI 驱动的软件开发生命周期
- **自动上下文压缩**：上下文接近上限时自动总结历史，并保留已记录的决策
- **实时状态栏**：显示运行状态、耗时、API 与工具调用次数、模型和 token 用量
- **自定义提示词与 Agent**：通过 JSON 和 Markdown 文件扩展行为

## 构建

需要 Go 1.25 或更高版本。

```bash
go build -o tiny-agent ./cmd
```

或使用 Makefile：

```bash
make build
```

运行测试：

```bash
go test ./...
```

## 快速开始

### OpenAI

```bash
export OPENAI_API_KEY="sk-..."
./tiny-agent
```

默认模型为 `gpt-4o`，默认 API 地址为 `https://api.openai.com/v1`。

### OpenAI 兼容 API

```bash
export OPENAI_API_KEY="your-api-key"
./tiny-agent \
  -provider openai-compatible \
  -base-url "https://api.deepseek.com/v1" \
  -model "deepseek-chat" \
  -max-tokens 32768
```

也可以使用 `API_KEY` 环境变量提供密钥。远程兼容端点必须提供密钥；只有 `localhost`、`127.0.0.1` 或 `::1` 等本机回环地址允许无密钥访问。

### Ollama 本地模型

```bash
./tiny-agent -provider ollama -model qwen2.5-coder:14b
```

Ollama 默认地址为 `http://localhost:11434`。

### 非交互式单次提示词

通过 `-prompt` 执行一次任务，输出结果后退出：

```bash
./tiny-agent -prompt "请解释这段代码"
```

### 指定工作目录

```bash
./tiny-agent -work-dir /path/to/project -prompt "请列出当前目录的文件"
```

内置工具、命令执行和 MCP 子进程都会在该目录下运行。使用 `-work-dir` 时，`-prompt-file`、`-mcp-file` 和 `-agents-dir` 的相对路径均以切换后的工作目录为基准。

## 命令行参数

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `-provider` | `openai` | Provider：`openai`、`openai-compatible` 或 `ollama` |
| `-model` | `gpt-4o` | 模型名称 |
| `-max-tokens` | `128000` | 最大上下文 token 数 |
| `-base-url` | 按 Provider | API 基础地址；`openai-compatible` 必填 |
| `-prompt` | 空 | 执行单次提示词后退出 |
| `-work-dir` | 当前目录 | Agent 工作目录 |
| `-prompt-file` | 空 | JSON 提示词配置文件 |
| `-mcp-file` | 空 | JSON MCP 配置文件 |
| `-agents-dir` | 空 | Markdown Agent 定义目录 |
| `-extended-tools` | `true` | 启用扩展工具集；设为 `false` 时仅使用 5 个基础工具 |
| `-no-tools` | `false` | 禁用所有内置工具和 MCP 工具 |
| `-resume` | 空 | 按会话 ID 恢复已保存的会话 |
| `-list-sessions` | `false` | 列出已保存的会话后退出 |

布尔参数可使用 `-extended-tools=false`、`-no-tools=true` 等形式设置。

## 交互模式

直接运行 `./tiny-agent` 进入交互模式。输入 `!` 后回车，可在 AI 模式和 Shell 模式之间切换。

在 Shell 模式中，输入内容会直接作为 Shell 命令执行。**Shell 模式没有沙箱，命令以当前用户权限运行。** 再输入一次 `!` 即可返回 AI 模式。

支持多行粘贴，粘贴内容会作为一条消息发送。按 `Ctrl+C` 或 `Ctrl+D` 退出。

### 内置命令

| 命令 | 说明 |
|------|------|
| `/help` | 显示帮助 |
| `/exit` | 保存当前会话并退出 |
| `/clear` | 清空当前对话历史，保留系统提示 |
| `/save` | 手动保存当前会话 |
| `/history` | 选择并恢复当前目录或其子目录的已保存会话 |
| `/history view [N]` | 查看当前会话最近 N 条消息，默认 20 条 |
| `/aidlc <描述>` | 启动或继续 AI-DLC 工作流 |

## 会话保存与恢复

交互式会话会在每轮 AI 回复后以及退出时自动保存；没有用户输入的空会话不会保存。默认存储位置：

```text
~/.tiny-agent/sessions/<session-id>.json
```

可通过 `TINY_AGENT_SESSIONS_DIR` 环境变量修改存储目录。

```bash
# 列出所有已保存会话
./tiny-agent -list-sessions

# 恢复指定会话
./tiny-agent -resume 20261119-153000
```

也可以在交互模式中使用 `/history` 选择会话，使用 `/history view` 查看当前上下文。

## 工具

### 内置工具

扩展工具集默认启用：

| 工具 | 说明 |
|------|------|
| `read_file` | 读取文件内容 |
| `write_file` | 写入文件，必要时创建父目录 |
| `edit_file` | 通过精确文本替换编辑文件 |
| `execute_command` | 执行 Shell 命令并返回输出 |
| `list_directory` | 列出文件和目录 |
| `search_files` | 搜索包含指定文本的文件 |
| `glob_files` | 按 glob 模式查找文件，支持 `**` 递归匹配 |
| `grep` | 使用正则表达式搜索文件内容 |

使用 `-extended-tools=false` 可关闭 `edit_file`、`glob_files` 和 `grep`，仅保留基础工具。使用 `-no-tools` 可禁用全部内置工具与 MCP 工具。

### 工具访问控制

Agent 可以自动调用工具并修改文件或执行命令，建议在不受信任的项目中限制工具权限。启动前可通过逗号分隔的阻止列表禁用指定工具：

```bash
export TINY_AGENT_TOOLS_BLOCK="execute_command,filesystem__delete_file"
```

`TINY_AGENT_TOOLS_UNBLOCK` 可从阻止列表中移除指定工具，且优先级更高。MCP 工具既可使用完整名称匹配，也可使用 `__` 后的工具名匹配。

### MCP 外部工具

通过 `-mcp-file` 指定 MCP 配置文件，启动时会自动连接服务器并注册工具。MCP 工具使用 `{server}__{tool_name}` 命名格式，例如 `filesystem__read_file`。

```bash
./tiny-agent -mcp-file mcp.json
```

示例 `mcp.json`：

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

模板见 `mcp.json.example`。真实配置文件 `mcp.json` 已加入 `.gitignore`，因为其 `env` 字段可能包含密钥；请从模板复制创建，不要提交凭证。

## AI-DLC 与自定义 Agent

AI-DLC（AI-Driven Development Life Cycle）提供带审批节点的软件开发工作流：

```text
/aidlc 描述要开发的功能
/aidlc --status
/aidlc --doctor
/aidlc --help
```

使用 `-agents-dir` 可以加载自定义 Agent 定义。目录中的每个 `.md` 文件会注册为同名斜杠命令，文件内容作为该 Agent 的系统提示：

```bash
./tiny-agent -agents-dir ./agents
```

例如，`agents/reviewer.md` 对应 `/reviewer`。

## 上下文压缩

当估计的 token 使用量达到 `-max-tokens` 的 80% 时，Agent 会：

1. 保留系统提示和最近 8 条消息
2. 将较早的消息发送给模型生成摘要
3. 用摘要替换旧消息
4. 单独保留已提取的关键决策，避免压缩后丢失

压缩请求的超时时间为 60 秒。

## 自定义提示词

通过 `-prompt-file` 指定 JSON 文件，自定义系统提示与压缩提示：

```bash
./tiny-agent -prompt-file prompts.json
```

示例：

```json
{
  "system_prompt": "You are a helpful coding assistant...",
  "compression_prompt": "Summarize the following conversation concisely..."
}
```

## 状态栏与日志

终端底部状态栏每秒更新，显示：

- 空闲、模型思考或工具运行状态及耗时
- API 对话轮次与工具调用次数
- 当前模型、工具支持状态和估计 token 用量

当 stderr 被重定向、终端不支持或终端行数不足时，状态栏自动禁用。运行日志写入启动目录下的 `tiny-agent.log`。

## 许可证

本项目采用私有许可证，保留所有权利。未经版权所有者事先书面许可，不得使用、复制、修改或分发本软件。详见 [LICENSE](LICENSE)。
