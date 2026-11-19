# Release Note — 会话持久化、流式稳定性与多行粘贴

- **日期**：2026-11-19
- **分支**：`feat/aidlc-workflows-adapter`
- **提交**：`4708069` feat: 会话持久化、流式重试与多行粘贴支持
- **范围**：11 个文件，+1328 / −33

## 用户可见变更

### 1. 会话持久化与恢复

- 每轮对话结束后自动保存会话到 `~/.tiny-agent/sessions/<id>.json`（可用 `TINY_AGENT_SESSIONS_DIR` 覆盖）。
- 新增 CLI 参数：
  - `-resume <id>`：启动时恢复指定会话（含消息历史、decisions、API/工具调用计数）。
  - `-list-sessions`：列出已保存会话后退出。
- 新增交互命令：
  - `/save`：手动保存当前会话。
  - `/history`：交互式选择会话并恢复，恢复时自动切换到该会话记录的工作目录；列表仅展示当前目录及其子目录的会话。
  - `/history view [N]`：查看当前会话最近 N 条消息（默认 20）。
- 会话 ID 做路径穿越校验（仅允许字母、数字、`-`、`_`、`.`，拒绝 `.`/`..`）。

### 2. OpenAI 兼容 Provider 流式化

- 请求改为 `stream=true` + SSE 聚合，避免网关侧长连接空闲超时。
- 断流自动重试（最多 3 次，指数退避）；全部失败时返回最大部分内容并标记 `Truncated`，调用方会记录告警而非静默当作完整回答。
- 429/5xx 归入可重试错误；去掉固定 120s 超时，改由调用方 context 控制取消。
- 支持流式 tool_calls 分片按 index 合并。

### 3. 终端多行粘贴

- 启用终端括号粘贴（bracketed paste），多行粘贴被替换为单行占位符 `␤` 后还原为原始换行，作为一条消息提交，不再逐行触发。

### 4. 稳定性

- 模型返回空最终回复时自动重试一次，仍为空则显式报错，避免长工具历史下的静默失败。
- `CLAUDE.md` 重命名为 `AGENTS.md`（内容不变）。

## 验收结果

| 项目 | 命令 | 结果 |
|------|------|------|
| 格式化 | `gofmt -l`（变更文件） | 无输出 |
| 构建 | `go build -o /tmp/tiny-agent-test ./cmd` | 通过 |
| 静态检查 | `go vet ./...` | 通过 |
| 单元测试 | `go test ./...` | 通过（`internal/mcp` 需 `/tmp/my-files` 夹具，补齐后单独复跑通过） |
| 冒烟 | `TINY_AGENT_SESSIONS_DIR=/tmp/ta-e2e tiny-agent -list-sessions` | 输出 `No saved sessions.`，exit 0 |

## 已知问题与遗留

- `internal/mcp` 的 `TestClient_ListDirectory` 依赖 `/tmp/my-files` 预置夹具，仓库内无自动创建逻辑；CI 环境需显式准备。
- 会话文件包含完整对话内容（含工具结果），目前仅以文件系统权限保护，未加密。
- `-resume` 会恢复消息历史与计数，但不恢复 MCP 工具注册表之外的运行时状态（如当前 skill 覆盖），属于预期行为。
