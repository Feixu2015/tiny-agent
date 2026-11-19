# Release Note — .env 硬化与隐私脱敏

- **日期**：2026-11-19
- **分支**：`feat/aidlc-workflows-adapter`
- **提交**：`afdbe97` docs: 敏感信息审计；`5c9aba3` chore: .env 硬化与隐私脱敏
- **范围**：9 文件（+72/−22）+ 3 份审计文档（+314）

## 变更内容

### 凭证管理

- `.env.example` 补充 `API_KEY`（openai-compatible 备用凭证）说明，并注明 provider/model/base-url 等参数当前由 CLI flag 控制。
- `openai-compatible` provider 移除硬编码兜底凭证 `"dummy"`：
  - 回环地址（`localhost` / `127.0.0.1` / `::1`）允许无凭证访问，兼容本地 Ollama 免认证场景；
  - 远程端点必须提供 `OPENAI_API_KEY` 或 `API_KEY`，否则启动即失败；
  - 无凭证时不再发送 `Authorization` 头（`internal/provider/openai.go`）。
- `mcp.json` 取消 git 跟踪并加入 `.gitignore`：其 `mcpServers.*.env` 字段可承载密钥，真实配置不应入库；保留 `mcp.json.example` 作为模板，README 已同步说明。

### 落盘权限

- 日志 `tiny-agent.log`：`0666` → `0600`。
- 会话目录 `~/.tiny-agent/sessions/`：`0755` → `0700`；会话文件：`0644` → `0600`。

### 文档脱敏

- `docs/plan/mcp-support.md` 去除真实本机绝对路径（`/Users/...`），改为占位符/相对路径。

### 测试

- 新增 `cmd/main_test.go`，覆盖回环地址判定（localhost / 127.0.0.1 / ::1 / 远程域名 / 非法 URL）。

## 验收结果

| 项目 | 命令 | 结果 |
|------|------|------|
| 格式化 | `gofmt -l cmd internal pkg` | 变更文件无输出（其余为既有未格式化文件，未触碰） |
| 构建 | `go build -o /tmp/tiny-agent-test ./cmd` | 通过 |
| 静态检查 | `go vet ./...` | 通过 |
| 单元测试 | `go test ./...` | 全部 ok（含 `cmd`、`internal/mcp`） |
| 行为验证 | 远程无凭证启动 | 报错 `OPENAI_API_KEY or API_KEY not set` |
| 行为验证 | 回环无凭证启动 | 放行并进入连接阶段（connection refused 属预期） |
| 权限验证 | `ls -l tiny-agent.log` | `-rw-------` |

## 残留风险处置（2026-11-19 更新）

1. **git 提交元数据**：已重写完成。全部分支（`main` + `feat/aidlc-workflows-adapter`）共 29 个提交的作者/提交者统一替换为 `Feixu2015 <Feixu2015@users.noreply.github.com>`，已强制推送远端；本地旧对象经 `reflog expire` + `gc --prune=now` 剪除，重写前后逐分支树哈希一致（内容零改动）。
2. **仓库可见性**：经确认无需处理。
3. **日志中的 baseURL**：经确认暂不处理（默认端点不含密钥）。
4. **MCP 子进程环境**：经确认暂不处理。

> 注意：本机 `git config user.email` 仍为个人邮箱，后续新提交会再次带入。请自行执行
> `git config user.name Feixu2015 && git config user.email Feixu2015@users.noreply.github.com`
> （本次历史重写未改动该配置）。
