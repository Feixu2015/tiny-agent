# tiny-agent

一个极简的本地编程 Agent CLI，使用 Go 编写。支持 OpenAI 与 Ollama API、内置文件与 Shell 工具、MCP 外部工具扩展，以及当使用量达到 80% 时自动进行上下文压缩。

## 特性

- **多 Provider 支持**：OpenAI 兼容 API、Ollama 本地模型
- **内置工具调用**：5 个文件与 Shell 操作工具
- **MCP 工具扩展**：通过 MCP 配置文件接入外部工具服务器（如 filesystem、fetch 等）
- **自动上下文压缩**：当上下文接近上限时，自动总结较早的对话历史
- **状态栏**：终端底部实时显示当前状态、工具、已耗时间、模型及 token 用量
- **自定义提示词**：支持通过 JSON 文件自定义系统提示与压缩提示

## 构建

```bash
go build -o tiny-agent ./cmd
```

或使用 Makefile：

```bash
make build
```

## 使用

### 基础用法（OpenAI）

```bash
export OPENAI_API_KEY="sk-..."
./tiny-agent
```

### Ollama 本地模型

```bash
./tiny-agent -provider ollama -model qwen2.5-coder:14b
```

### 非交互式单次提示词

通过 `-prompt` 指定用户提示词，Agent 会直接调用 AI 并输出结果后退出：

```bash
./tiny-agent -prompt "请解释这段代码"
```

### 指定工作目录

通过 `-work-dir` 指定 Agent 的工作目录，内置工具、命令执行和 MCP 子进程都会在该目录下运行：

```bash
./tiny-agent -work-dir /path/to/project -prompt "请列出当前目录的文件"
```

注意：`-prompt-file` 与 `-mcp-file` 的路径在程序切换工作目录前解析，建议在这些配置文件使用绝对路径。

### 自定义端点 / 模型

```bash
./tiny-agent \
  -provider openai \
  -base-url "https://api.deepseek.com" \
  -model "deepseek-chat" \
  -max-tokens 32768
```

### 加载 MCP 工具

```bash
./tiny-agent -mcp-file mcp.json
```

### CLI 命令

| 命令 | 说明 |
|---------|-------------|
| `exit` 或 `quit` | 退出 CLI |
| `clear` | 清空对话历史（保留系统提示） |

多行输入：在行尾输入 `\` 后回车可继续输入下一行。

## 工具

### 内置工具

Agent 可以自动调用以下内置工具：

| 工具 | 说明 |
|------|-------------|
| `read_file` | 读取文件内容 |
| `write_file` | 将内容写入文件（必要时创建父目录） |
| `execute_command` | 运行 shell 命令并返回 stdout/stderr |
| `list_directory` | 列出文件和目录 |
| `search_files` | 搜索包含文本模式的文件 |

### MCP 外部工具

通过 `-mcp-file` 指定 MCP 配置文件，可在启动时自动连接外部 MCP 服务器。MCP 工具将以 `{server}__{tool_name}` 的命名空间格式注册，例如 `filesystem__read_file`。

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

模板见 `mcp.json.example`。真实配置文件 `mcp.json` 已加入 `.gitignore`（其 `env` 字段可承载密钥），请自行从模板复制创建，不要把凭证提交进仓库。

## 上下文压缩

当估计的 token 使用量达到 `-max-tokens` 的 80% 时，Agent 会：

1. 保留系统提示
2. 保留最近的 8 条消息
3. 将较早的消息发送给模型，并附带总结提示
4. 用生成的总结替换旧的消息块

这样可以在不手动清空历史的情况下进行长时间的编码会话。

## 状态栏

执行期间，Agent 会在终端底部显示实时状态栏：

```
▶ execute_command(command=go test ./...)  ⏱ 3.2s          gpt-4o  12.3k/128k
```

左侧显示当前状态：
- 工具运行时：`▶ tool_name(args)  ⏱ 3.2s`
- 模型思考时：`◌ thinking  ⏱ 3.2s`
- 空闲时：`⏎ idle`

右侧显示当前模型与估计 token 用量（如 `gpt-4o  12.3k/128k`）。

- 每秒更新
- 仅在终端中激活（stderr 被重定向或管道时自动禁用）

## 自定义提示词

可通过 `-prompt-file` 指定 JSON 文件自定义系统提示与压缩提示：

```bash
./tiny-agent -prompt-file prompts.json
```

示例 `prompts.json`：

```json
{
  "system_prompt": "You are a helpful coding assistant...",
  "compression_prompt": "Summarize the following conversation concisely..."
}
```

## 许可证

本项目采用私有许可证，保留所有权利。未经版权所有者事先书面许可，不得使用、复制、修改或分发本软件。详见 [LICENSE](LICENSE)。
