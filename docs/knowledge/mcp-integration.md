# MCP (Model Context Protocol) 集成

## 协议基础

- JSON-RPC 2.0 over stdio
- 生命周期：`initialize` → `tools/list` → `tools/call`
- 每个 MCP server 是一个独立子进程

## 实现要点

### 子进程管理

```go
cmd := exec.CommandContext(ctx, cfg.Command, cfg.Args...)
stdin, _ := cmd.StdinPipe()
stdout, _ := cmd.StdoutPipe()
go readLoop(stdout) // 后台 goroutine 持续读取 JSON-RPC 响应
```

### 请求-响应关联

使用自增 `id` + `map[int]chan json.RawMessage`：
- `request()` 发送请求后等待对应 channel
- `readLoop()` 解析响应中的 `id`，将结果写入对应 channel
- 通知（无 `id`）直接忽略

### 工具命名

为避免与本地工具冲突，MCP 工具注册时加前缀：

```
{server_name}__{tool_name}
```

例如：`filesystem__read_file`

### 超时设计

`initialize` 请求必须加超时（默认 30s）。

**教训**：`npx` 首次运行需下载 npm 包，`context.Background()` 无超时会导致程序永久卡住。

### 配置加载策略

- **必须 opt-in**：`-mcp-file` 默认空字符串，不自动加载
- 示例配置放在 `mcp.json.example`，避免默认启动时意外加载
