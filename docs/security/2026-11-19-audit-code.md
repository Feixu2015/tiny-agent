# tiny-agent 代码敏感信息审计报告（只读）

- 审计日期：2026-11-19
- 审计对象：`/Volumes/Lexar1T/tiny-agent`
- 审计范围：`cmd/`、`internal/`、`pkg/` 全部 Go 源码；`mcp.json`、`mcp.json.example`、`prompts.json`、`Makefile`、`go.mod`、`test/mock_mcp_server.py`、`.env.example`、`.gitignore`、`README.md`、`readme-en.md`、`AGENTS.md`；并附带全仓库敏感模式扫描。
- 约束遵守：未读取 `.env` 或任何实际环境变量文件；未修改工程内任何文件（本报告为唯一新增文件）；报告中凭证一律掩码。

---

## 结论先行

1. **未发现任何真实凭证/密钥**。全仓库（含 git 历史）扫描 `sk-*`、`ghp_*`、`AKIA*`、`-----BEGIN...PRIVATE KEY-----` 等模式，仅命中 3 处占位符（`.env.example`、`README.md`、`readme-en.md`），无任何真实 API Key、Token、密码、私钥。
2. **凭证读取路径本身是正确的**：`cmd/main.go` 从环境变量读取 `OPENAI_API_KEY`，不硬编码；`internal/provider/openai.go` 仅在内存中拼接 `Authorization: Bearer` 请求头，不打印 key。
3. **`.env` 已被正确忽略**（`.gitignore:21`），且当前工作区不存在 `.env` 文件（`ls -la` 确认），无已提交密钥风险。
4. **需要处理的是「配置面」而非「凭证面」**：默认端点（`api.openai.com`、`localhost:11434`）、模型名、max tokens、超时/重试次数等均以硬编码常量/默认值存在；`mcp.json` 被 git 跟踪且其 `env` 字段可承载密钥，存在未来误提交风险。
5. **文档中存在真实本机路径泄露**：`docs/plan/mcp-support.md` 含 `/Users/feixu/...`（用户名 + 绝对路径），虽在文档中，仍建议清理。
6. **本地落盘面**：`tiny-agent.log`（权限 `0666`）与 `~/.tiny-agent/sessions/*.json`（权限 `0644`）会记录完整对话内容，属敏感数据落盘，建议收紧权限。

---

## 1. 必须入 .env（凭证/密钥/真实端点/真实环境信息）

| # | 文件:行号 | 当前形态（掩码） | 判定理由 | 建议 |
|---|-----------|------------------|----------|------|
| 1 | `cmd/main.go:81` | `os.Getenv("OPENAI_API_KEY")` | OpenAI provider 的唯一凭证来源，属真实凭证，必须由环境注入 | 变量名 `OPENAI_API_KEY`，**入 .env**（`.env.example:1` 已列，占位符 `sk-****`） |
| 2 | `cmd/main.go:94` | `os.Getenv("API_KEY")` | openai-compatible provider 的第二凭证来源（第三方网关常用），同属真实凭证 | 变量名 `API_KEY`，**入 .env**（与 `OPENAI_API_KEY` 二选一或并存） |
| 3 | `cmd/main.go:97` | `apiKey = "dummy"` | 硬编码明文兜底凭证值。虽非真实密钥，但属「代码内凭证字面量」，且会静默掩盖未配置行为 | **不入 .env**；建议移除该兜底，改为缺失即报错（与 `cmd/main.go:82-86` 一致） |
| 4 | `internal/config/config.go:15` + `internal/mcp/client.go:69-71` | `MCPServerConfig.Env map[string]string` 原样追加到子进程环境 | 该字段设计用于向 MCP server 传凭证；而 `mcp.json`（`mcp.json:1`）被 git 跟踪，一旦写入真实 key 会随提交泄露 | 密钥**入 .env**，由 shell 导出后再启动；或仅在本地 `mcp.json` 填写并将 `mcp.json` 加入 `.gitignore`（当前 `mcp.json.example` 已是模板）。**注意**：代码不支持 `${VAR}` 展开，无法在 json 内引用 .env（待确认是否需要支持） |
| 5 | `docs/plan/mcp-support.md:67` | `"args": [..., "/Users/feixu/Desktop"]` | 文档中硬编码真实本机绝对路径，含用户名 `feixu` | **不入 .env**；改为占位符（如 `/path/to/dir`） |
| 6 | `docs/plan/mcp-support.md:74-77` | `/Users/feixu/Downloads/tiny-agent/mcp.go` 等 4 处 | 同上，真实开发机绝对路径 + 用户名 | **不入 .env**；改为相对路径/占位符 |

> 说明：第 5、6 条严格属于「真实环境信息」而非凭证，但同属「必须清理的硬编码真实信息」，故归入本类。若仅按凭证口径，可移至第 3 类。

---

## 2. 建议入 .env 或 flag（可配置连接参数）

### 2.1 端点 / 模型 / 上下文（已有 flag，建议补 .env 默认值）

| # | 文件:行号 | 当前形态 | 判定理由 | 建议 |
|---|-----------|----------|----------|------|
| 1 | `cmd/main.go:47` | `-provider` 默认 `"openai"` | 连接参数 | 变量 `TINY_AGENT_PROVIDER` → .env（或保留 flag） |
| 2 | `cmd/main.go:48` | `-model` 默认 `"gpt-4o"` | 模型名硬编码默认值 | 变量 `TINY_AGENT_MODEL` → .env（或保留 flag） |
| 3 | `cmd/main.go:49` | `-max-tokens` 默认 `128000` | 上下文上限硬编码 | 变量 `TINY_AGENT_MAX_TOKENS` → .env（或保留 flag） |
| 4 | `cmd/main.go:88` | `*baseURL = "https://api.openai.com/v1"` | 真实公网 API 端点默认值 | 变量 `OPENAI_BASE_URL` / `TINY_AGENT_BASE_URL` → .env（已支持 `-base-url`） |
| 5 | `internal/provider/openai.go:32` | `baseURL = "https://api.openai.com/v1"` | 同上，client 层兜底 | 同上 |
| 6 | `cmd/main.go:107` | `*baseURL = "http://localhost:11434"` | Ollama 本地端点默认值 | 变量 `OLLAMA_BASE_URL` → .env（已支持 `-base-url`） |
| 7 | `internal/provider/ollama.go:23` | `baseURL = "http://localhost:11434"` | 同上，client 层兜底 | 同上 |
| 8 | `README.md:64` / `readme-en.md:46` | `-base-url "https://api.deepseek.com"` | 文档示例端点（第三方真实域名） | 无需改；提示用户此类端点属个人配置，应放 .env/flag |
| 9 | `docs/knowledge/provider-plugin.md:24` | 两个默认 Base URL 对照表 | 设计文档记录默认值 | 无需改 |

### 2.2 超时 / 重试 / 压缩窗口（当前为硬编码常量，无 flag/env）

| # | 文件:行号 | 当前形态 | 判定理由 | 建议 |
|---|-----------|----------|----------|------|
| 10 | `internal/provider/openai.go:21` | `maxAttempts = 3` | 重试次数硬编码，影响失败行为与费用 | 变量 `TINY_AGENT_MAX_ATTEMPTS` → .env（或 flag） |
| 11 | `internal/provider/openai.go:67` | `time.Duration(attempt) * time.Second`（线性退避） | 退避策略硬编码 | 可配置 `TINY_AGENT_RETRY_BACKOFF` → .env（低优先级） |
| 12 | `internal/provider/ollama.go:27` | `http.Client{Timeout: 120 * time.Second}` | 连接超时硬编码 | 变量 `TINY_AGENT_HTTP_TIMEOUT` → .env（或 flag） |
| 13 | `internal/agent/compress.go:12` | `compressTimeout = 60 * time.Second` | 压缩请求超时硬编码 | 变量 `TINY_AGENT_COMPRESS_TIMEOUT` → .env |
| 14 | `internal/agent/compress.go:27` | `keepRecent = 8` | 压缩保留消息数硬编码 | 变量 `TINY_AGENT_KEEP_RECENT` → .env（低优先级） |
| 15 | `internal/mcp/client.go:93` | `context.WithTimeout(mcpCtx, 30*time.Second)` | MCP 初始化超时硬编码 | 变量 `TINY_AGENT_MCP_INIT_TIMEOUT` → .env |
| 16 | `internal/mcp/client.go:245` | `time.After(2 * time.Second)` | MCP readLoop 退出等待硬编码 | 变量 `TINY_AGENT_MCP_CLOSE_TIMEOUT` → .env（低优先级） |
| 17 | `internal/hooks/hooks.go:153` + `hooks.go:347` | `Timeout` 字段，默认 `30 * time.Second` | Hook 执行超时可通过结构体设置但无外部入口 | 变量 `TINY_AGENT_HOOK_TIMEOUT` → .env（低优先级） |
| 18 | `internal/hooks/hooks.go:173` | `MaxConcurrentHandlers = 32` | 并发上限硬编码 | 低优先级，可配置化 |
| 19 | `internal/hooks/hooks.go:220` / `hooks.go:223` | `maxConsecutivePanics = 3` / `disableDuration = 5 * time.Minute` | 熔断参数硬编码 | 低优先级 |
| 20 | `internal/agent/agent.go:430` | `emptyReplyRetries < 1` | 空回复重试次数硬编码 | 低优先级 |
| 21 | `cmd/main.go:208` | `time.NewTicker(1 * time.Second)` | 状态栏刷新频率硬编码 | 无需处理（UI 参数，非敏感） |

### 2.3 MCP server 命令与参数（配置文件承载，非 .env）

| # | 文件:行号 | 当前形态 | 判定理由 | 建议 |
|---|-----------|----------|----------|------|
| 22 | `mcp.json:4-5` / `mcp.json.example:4-5` | `"command": "npx"`，`"args": ["-y", "@modelcontextprotocol/server-filesystem", "/tmp/my-files"]` | MCP server 启动命令与参数为可配置项，写在 git 跟踪的 json 中 | 保留为配置文件；若参数含敏感路径/凭证，改入 .env 或本地未跟踪配置 |
| 23 | `internal/config/config.go:13-15` | `Command` / `Args` / `Env` 字段 | 配置结构定义 | 结构本身无需改；建议在文档说明 `Env` 的密钥应来自 .env |
| 24 | `internal/mcp/client_test.go:38` | `"path": "/tmp/my-files"` | 测试固定路径夹具 | 无需改（测试用），但属环境依赖，见风险提示 |

### 2.4 已通过环境变量暴露的开关（保持现状即可）

| # | 文件:行号 | 当前形态 | 判定理由 | 建议 |
|---|-----------|----------|----------|------|
| 25 | `internal/agent/session.go:35` | `os.Getenv("TINY_AGENT_SESSIONS_DIR")` | 会话目录已通过 env 配置 | 保持；可在 `.env.example` 补充示例（非敏感） |
| 26 | `internal/hooks/policy.go:42` / `policy.go:52` | `TINY_AGENT_TOOLS_BLOCK` / `TINY_AGENT_TOOLS_UNBLOCK` | 工具黑名单已通过 env 配置 | 保持；建议在 `.env.example` 补占位示例（非敏感） |

---

## 3. 无需处理（非敏感 / 占位符）

| # | 文件:行号 | 当前形态（掩码） | 判定理由 |
|---|-----------||------------------|----------|
| 1 | `.env.example:1` | `OPENAI_API_KEY=sk-****` | 占位符，非真实值；模板文件本就用于复制 |
| 2 | `README.md:31` / `readme-en.md:31` | `export OPENAI_API_KEY="sk-****"` | 文档占位符，非真实值 |
| 3 | `internal/provider/openai_test.go:39,70,102,137,161` | `NewOpenAIClient(srv.URL, "k")` | 测试用假 key `"k"`，仅发往 `httptest` 本地 |
| 4 | `internal/agent/agent_test.go:19,42,51,66,89,103,133,158,178`；`session_test.go:15`；`text_toolcall_test.go:105` | `NewOllamaClient("http://localhost:11434")` | 测试代码中的本地端点，且未真正发起调用 |
| 5 | `test/mock_mcp_server.py`（全文） | stdio JSON-RPC，无网络/凭证 | 无凭证、无固定外网端点；仅本地文件列表 mock |
| 6 | `internal/hooks/policy_test.go:18,38,48,63,81,129` | `os.Setenv("TINY_AGENT_TOOLS_BLOCK", ...)` | 测试自设 env，值为虚构工具名 |
| 7 | `prompts.json:2-3` | 系统/压缩提示词文本 | 无敏感信息 |
| 8 | `Makefile:1-24` | 构建/发布目标 | 无敏感信息 |
| 9 | `go.mod:1-7` | module 名与依赖版本 | 无敏感信息 |
| 10 | `AGENTS.md`（全文） | 架构与工作规则说明 | 无配置示例、无凭证 |
| 11 | `internal/shellmode/paste.go:9` | 注释中的维基百科 URL | 公共文档链接，非敏感 |
| 12 | `internal/mcp/client.go:99-101` | `clientInfo{"name":"tiny-agent","version":"0.0.1"}` | 客户端标识，非敏感 |
| 13 | `internal/agent/session.go:42` / `cmd/main.go:282` | `~/.tiny-agent/sessions`、`~/.tiny-agent-history` | 由 `os.UserHomeDir()` 动态推导，非硬编码路径 |
| 14 | `.gitignore:21,24` | 忽略 `.env`、`tiny-agent.log` | 正面结论：敏感文件已被正确忽略 |

---

## 风险提示

1. **硬编码默认端点会静默连公网**：未传 `-base-url` 时，OpenAI provider 默认 `https://api.openai.com/v1`（`cmd/main.go:88`、`internal/provider/openai.go:32`）。用户若只设了第三方网关的 `API_KEY` 却忘记改 provider/base-url，密钥会被发往 OpenAI。建议在文档/启动日志中更显式提示。
2. **明文兜底凭证 `dummy`**：`cmd/main.go:97` 在 openai-compatible 无 key 时静默使用 `"dummy"`，可能掩盖配置错误并产生预期外请求。建议改为缺失即失败。
3. **日志落盘敏感内容**：
   - `cmd/main.go:28` 以 `0666` 权限创建 `tiny-agent.log`，权限过宽（同机其他用户可读）。
   - `cmd/main.go:115` 打印 `baseURL`（若 URL 携带密钥查询参数会泄露）；`cmd/main.go:221/231` 与 `cmd/main.go:415/425` 记录完整用户输入与模型回复，对话内容明文落盘。
   - 建议：日志文件权限改 `0600`，并对 `baseURL` 做脱敏；评估是否默认记录对话正文。
4. **会话文件权限与内容**：`internal/agent/session.go:103` 以 `0644` 写入完整消息历史（含工具结果、可能的代码/凭证片段）至 `~/.tiny-agent/sessions/`。建议改 `0600`。
5. **`mcp.json` 被 git 跟踪**：`MCPServerConfig.Env`（`internal/config/config.go:15`）可承载密钥，而 `mcp.json` 在版本库中。当前内容为空模板（无风险），但后续若填入真实密钥会随提交泄露。建议：将真实 `mcp.json` 加入 `.gitignore`，仅保留 `mcp.json.example`；或在文档明确「密钥只从 .env 注入」。
6. **MCP 子进程继承全部父环境**：`internal/mcp/client.go:68` 使用 `os.Environ()` 后追加 `cfg.Env`，父进程 `.env` 中的所有变量都会传给 MCP server。若 MCP server 不可信，存在环境泄露面，建议按需白名单传递。
7. **凭证未进日志（正面）**：`internal/provider/openai.go:111` 仅在请求头使用 key，代码中无 `apiKey` 打印；`cmd/main.go:115` 只打印 baseURL。除第 3 条的 baseURL 边界情形外，未发现 key 落盘路径。
8. **git 历史干净**：`git log --all -S 'sk-'` / `-S 'API_KEY='` 仅命中 3 处占位符新增（`README.md`、`readme-en.md`、`.env.example`），无历史泄露。
9. **测试环境依赖**：`internal/mcp/client_test.go:38` 依赖预置的 `/tmp/my-files` 夹具，仓库内无自动创建逻辑，CI 需显式准备（见 `docs/release-notes/2026-11-19-session-persistence-streaming-paste.md:50`）。
10. **待确认**：`mcp.json` 的 `env` 是否需要支持 `${VAR}` 从 .env 展开；`docs/plan/mcp-support.md` 的历史路径是否属于需归档保留的设计文档（若保留，建议在文首标注「历史路径，非当前配置」）。

---

## 附：建议的 `.env.example` 增补（仅供参考，不在本次改动范围）

```bash
# 已有
OPENAI_API_KEY=sk-****          # 占位符

# 建议新增（均可选，非敏感默认值）
# TINY_AGENT_PROVIDER=openai
# TINY_AGENT_MODEL=gpt-4o
# TINY_AGENT_MAX_TOKENS=128000
# OPENAI_BASE_URL=https://api.openai.com/v1
# OLLAMA_BASE_URL=http://localhost:11434
# API_KEY=                       # openai-compatible 网关凭证
# TINY_AGENT_SESSIONS_DIR=
# TINY_AGENT_TOOLS_BLOCK=
# TINY_AGENT_TOOLS_UNBLOCK=
```

> 注：本报告为只读审计产物，未对工程做任何修改；上文建议需在人工确认后另行实施。
