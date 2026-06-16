# 启动参数：非交互式提示词与工作目录

## 改动概述

在 `cmd/main.go` 中新增并完善了两个启动参数：

- `-prompt`：传入一条用户提示词，让 Agent 以非交互方式运行一次，输出 AI 响应后退出。
- `-work-dir`：指定 Agent 的工作目录；内置工具、Shell 命令以及 MCP 子进程都会在该目录下解析相对路径。

## 实现细节

### `-prompt` 非交互式执行

在 Agent、状态栏和 ticker 初始化完成后，检查 `-prompt` 是否有值：

- 若有值，跳过 `readline` 初始化，直接调用 `ag.Run(context.Background(), *userPrompt)`。
- 启动和停止状态栏计时器，与 REPL 模式保持一致。
- 出错时向 stderr 输出错误并以非 0 状态退出；成功时打印 assistant 响应并正常退出。

这样即使在没有 TTY 的环境下也可以直接运行 tiny-agent。

### `-work-dir` 工作目录

采用 `os.Chdir` 方案，在打开日志文件之后、创建 Agent 之前切换进程工作目录。选择该方案的原因：

- 内置工具（`read_file`、`write_file`、`list_directory`、`search_files`）直接依赖进程 CWD 解析相对路径。
- `execute_command` 通过 `exec.Command("sh", "-c", command)` 继承父进程 CWD。
- MCP 子进程在 `internal/mcp/client.go` 中未设置 `cmd.Dir`，同样继承父进程 CWD。

相比把 `workDir` 逐层传入每个工具和 MCP 客户端，`os.Chdir` 更符合当前极简架构。

### 副作用与注意事项

- 日志文件 `tiny-agent.log` 在切换目录前打开，因此仍保留在启动目录。
- `-prompt-file` 与 `-mcp-file` 在 flag 解析阶段即确定路径；若与 `-work-dir` 同时使用，建议为配置文件提供绝对路径。
- readline 历史文件位于 `os.TempDir()`，不受 CWD 影响。

## 文件变更

- `cmd/main.go`：新增 `-prompt`、`-work-dir` flag，并实现非交互式执行路径。
- `README.md`：补充 `-prompt` 与 `-work-dir` 的使用示例。
- `docs/summary/prompt-workdir-startup.md`：本文件。

## 使用示例

```bash
# 非交互式单次提示词
./tiny-agent -prompt "你好"

# 指定项目目录后执行提示词
./tiny-agent -work-dir /path/to/project -prompt "请列出当前目录的文件"
```

## 验证方式

构建：

```bash
go build -o tiny-agent ./cmd
```

测试非交互模式：

```bash
./tiny-agent -prompt "hello"
```

应看到模型响应，进程随后退出，不进入 REPL。

测试工作目录：

```bash
mkdir -p /tmp/tiny-agent-test
echo "hi" > /tmp/tiny-agent-test/note.txt
./tiny-agent -work-dir /tmp/tiny-agent-test -prompt "请用 read_file 读取 note.txt"
```

应成功读取 `/tmp/tiny-agent-test/note.txt` 的内容。

回归 REPL 模式：

```bash
./tiny-agent
```

不指定 `-prompt` 时仍进入交互式 REPL。
