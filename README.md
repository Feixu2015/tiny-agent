# tiny-agent

一个极简的本地编程 Agent CLI，使用 Go 编写。支持 OpenAI 兼容 API、常用编码任务的函数调用，以及当使用量达到 80% 时自动进行上下文压缩。

## 特性

- **OpenAI 兼容 API**：支持 OpenAI、Azure、本地 LLM（vLLM、Ollama 等）
- **工具调用**：5 个内置工具，用于文件和 shell 操作
- **自动上下文压缩**：当上下文接近上限时，自动总结较早的对话历史
- **状态栏**：执行期间实时显示当前工具名称、参数和已耗时间
- **零依赖**：仅使用 Go 标准库

## 构建

```bash
go build -o tiny-agent .
```

## 使用

### 基础用法

```bash
export OPENAI_API_KEY="sk-..."
./tiny-agent
```

### 自定义端点 / 模型

```bash
./tiny-agent \
  -base-url "https://api.deepseek.com" \
  -model "deepseek-v4-flash" \
  -max-tokens 32768
```

### CLI 命令

| 命令 | 说明 |
|---------|-------------|
| `exit` 或 `quit` | 退出 CLI |
| `clear` | 清空对话历史（保留系统提示） |

## 工具

Agent 可以自动调用以下工具：

| 工具 | 说明 |
|------|-------------|
| `read_file` | 读取文件内容 |
| `write_file` | 将内容写入文件（必要时创建父目录） |
| `execute_command` | 运行 shell 命令并返回 stdout/stderr |
| `list_directory` | 列出文件和目录 |
| `search_files` | 搜索包含文本模式的文件 |

## 上下文压缩

当估计的 token 使用量达到 `-max-tokens` 的 80% 时，Agent 会：

1. 保留系统提示
2. 保留最近的 8 条消息
3. 将较早的消息发送给模型，并附带总结提示
4. 用生成的总结替换旧的消息块

这样可以在不手动清空历史的情况下进行长时间的编码会话。

## 状态栏

执行期间，Agent 会在 stderr 上显示实时状态栏，展示当前工具和已耗时间：

```
▶ execute_command(command=go test ./...)  ⏱ 3.2s
```

- 工具运行期间每秒更新
- 执行完成后自动消失
- 仅在终端中激活（当 stderr 被重定向或管道时不生效）
