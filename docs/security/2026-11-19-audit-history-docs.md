# tiny-agent 文档与 git 历史敏感信息泄露审计报告（文档面 + 历史面）

- **审计日期**：2026-11-19
- **审计对象**：`/Volumes/Lexar1T/tiny-agent`（只读）
- **负责范围**：`docs/` 全部文档、`README.md`、`readme-en.md`、`AGENTS.md`、`.git/config`、git 全量历史（`git log --all -p` / `-S` / 逐提交 `git grep`）
- **并行分工**：代码/配置面由另一位同伴负责，本报告不覆盖
- **约束遵守**：未读取 `.env` 或任何环境变量文件；未修改工程内任何文件（本报告为唯一写入）；报告中所有敏感值一律掩码

---

## 0. 结论先行（TL;DR）

1. **未发现任何真实密钥泄露**。全量历史（26 个提交）逐提交扫描 `sk-*` / `AKIA*` / `ghp_*` / `xox*` / `Bearer <长串>` / `password=` / `secret=` / `api_key=<长串>` 等模式，**命中 0 条真实值**。文档与历史中出现的 `sk-***`（字面占位符）均为**占位符**。
2. **`.env` 从未被提交**。历史上仅存在 `.env.example`，内容为占位符 `OPENAI_API_KEY=sk-***`；`.gitignore` 已忽略 `.env`、日志与二进制。
3. **remote URL 不带认证信息**：`https://github.com/Feixu2015/tiny-agent.git`，无 `user:token@` 形式；`.git/config` 无 `credential.helper` / `insteadOf` 等内嵌凭据。
4. **既成问题集中在「隐私面」而非「密钥面」**：
   - 当前 HEAD 的 `docs/plan/mcp-support.md` 仍含真实用户名绝对路径（6 处）。
   - git 提交元数据中含**真实姓名 + 公司邮箱**（24 个提交）与**个人邮箱**（3 个提交）。
5. **「必须入 .env」的既成密钥问题：无**。代码已从 `OPENAI_API_KEY` / `API_KEY` 环境变量读取（`cmd/main.go:81,92-94`），`.env.example` 已是占位符，密钥管理现状正确。需要处理的是隐私脱敏，而非密钥迁移。
6. **待确认**：仓库可见性（public/private）未核实；`idcos.com` 是否为内部/公司域名未核实。

---

## 1. 文档泄露清单（当前工作树）

> 说明：以下「形态」列已掩码；风险等级：高 / 中 / 低 / 无。

| # | 文件:行号 | 形态（掩码） | 类型 | 风险 | 说明 |
|---|-----------|--------------|------|------|------|
| D1 | `docs/plan/mcp-support.md:67` | `"/Users/***/Desktop"` | 个人用户名 + 目录结构 | 中 | 当前 HEAD 仍存在；暴露本机用户名 `feixu` 与桌面路径 |
| D2 | `docs/plan/mcp-support.md:74` | `"/Users/***/Downloads/tiny-agent/mcp.go"` | 个人用户名 + 项目历史路径 | 中 | 同上，且暴露「项目曾位于 Downloads」 |
| D3 | `docs/plan/mcp-support.md:75` | `"/Users/***/Downloads/tiny-agent/config.go"` | 同上 | 中 | 同上 |
| D4 | `docs/plan/mcp-support.md:76` | `"/Users/***/Downloads/tiny-agent/agent.go"` | 同上 | 中 | 同上 |
| D5 | `docs/plan/mcp-support.md:77` | `"/Users/***/Downloads/tiny-agent/main.go"` | 同上 | 中 | 同上 |
| D6 | `docs/plan/mcp-support.md:78` | `"/Users/***/Downloads/tiny-agent/mcp.json"` | 同上 | 中 | 同上 |
| D7 | `README.md:31` | `export OPENAI_API_KEY="sk-***"` | 占位符 | 无 | 字面占位符，非真实值 |
| D8 | `readme-en.md:31` | `export OPENAI_API_KEY="sk-***"` | 占位符 | 无 | 同上 |
| D9 | `.env.example:1` | `OPENAI_API_KEY=sk-***` | 占位符 | 无 | 字面占位符（非真实值） |
| D10 | `docs/knowledge/provider-plugin.md:34` | `// 检查 OPENAI_API_KEY` | 变量名（无值） | 无 | 仅引用环境变量名 |
| D11 | `AGENTS.md:31` | `reads OPENAI_API_KEY` | 变量名（无值） | 无 | 仅引用环境变量名 |
| D12 | `docs/tiny-agent-tour.html`（全文） | — | 未跟踪文件 | 无 | 被 `.gitignore:3` 的 `tiny-agent-*` 规则忽略，**未进入 git 历史**；扫描无密钥/隐私命中 |

**文档面补充结论**
- 未发现邮箱、手机号、身份证、银行卡、家庭住址、内部系统地址/域名。
- 未发现任何内部域名（`*.meituan` / `*.sankuai` 等）或内网 IP；历史与文档中的 URL 仅 `api.openai.com`、`api.deepseek.com`、`localhost`、`en.wikipedia.org`。
- 文档中的 key 全部为占位符，无真实值。

---

## 2. git 历史泄露清单

> 方法：`git log --all -p`、`git log --all -S<pattern>`，并对 `git rev-list --all` 的每个提交树执行 `git grep -nEI '<密钥模式>'`。
> 下表「形态」列已掩码；处置建议：轮换 / 清理历史 / 无需处理。

### 2.1 密钥类

| # | commit | 文件 / 位置 | 形态（掩码） | 判定 | 处置建议 |
|---|--------|-------------|--------------|------|----------|
| H1 | 全历史（26 提交） | 全部文件 | — | **未发现真实密钥** | 无需处理 |
| H2 | `5573acc` | `.env.example:1` | `OPENAI_API_KEY=sk-***` | 占位符 | 无需处理 |
| H3 | `00ad5b2`、`2dc1166` | `README.md:31` / `readme-en.md:31` | `sk-***` | 占位符 | 无需处理 |
| H4 | `ae233a8` | `cmd/main.go`（历史行） | `apiKey = "dummy"` | 占位符（本地 Ollama 免认证） | 无需处理（非密钥；代码面由同伴复核） |
| H5 | 全历史 | — | 无 `.env` / `*.pem` / `*.key` / `id_rsa` / `*secret*` / `*credential*` 路径 | 未提交过环境变量文件 | 无需处理 |

### 2.2 隐私类（既成问题）

| # | commit | 文件 / 位置 | 形态（掩码） | 风险 | 处置建议 |
|---|--------|-------------|--------------|------|----------|
| H6 | `ad80445` | `mcp.json`（引入时内容） | `"/Users/***/Desktop"` | 中 | **清理历史**（当前 HEAD 已改为 `/tmp/my-files`，仅历史残留） |
| H7 | `3627106` | `docs/plan/mcp-support.md`（引入时内容） | `"/Users/***/Desktop"`、`"/Users/***/Downloads/tiny-agent/*.go"` 等 6 处 | 中 | **先改当前文档**；是否清历史取决于仓库可见性（见 §4） |
| H8 | `5573acc` | `mcp.json`（删除行） | `- "/Users/***/Desktop"` | 中 | 清理历史（同上，纯历史残留） |
| H9 | 24 个提交（`00ad5b2`…`dfabc92`，作者/提交者一致） | **git 提交元数据**（非文件内容） | `毕** <b*****@idcos.com>` | 中 | 若仓库公开：**重写历史**脱敏或联系当事人；至少知悉该姓名+邮箱已公开 |
| H10 | 3 个提交（`ae233a8`、`4708069`、`5b4f05a`） | **git 提交元数据** | `f**** <m********@126.com>` | 中 | 若仓库公开：改用 GitHub `noreply` 邮箱并重写历史 |

**历史面补充结论**
- 全历史**无任何** `AKIA*` / `ghp_*` / `xox*` / JWT / 私钥 BEGIN 块 / 硬编码 `api_key=<真实值>` 命中。
- 全历史 URL 统计：`localhost:11434`(68)、`api.openai.com`(68)、`api.deepseek.com`(21)、`localhost:8000`(14)、`wikipedia.org`(2)，**无内网地址**。
- 全历史 IPv4 统计：**0 条**（仅 localhost 与域名）。
- 未跟踪/被忽略文件：`docs/tiny-agent-tour.html`、`tiny-agent.log`、`tiny-agent` 二进制均未入库。

---

## 3. remote / 配置风险

| 项 | 值 | 风险 | 说明 |
|----|----|------|------|
| `remote.origin.url` | `https://github.com/Feixu2015/tiny-agent.git` | 无 | 无 `user:token@host` 形式，无内嵌认证信息；`Feixu2015` 为 GitHub 账号名，属公开标识而非凭证 |
| `.git/config` | 见下 | 无 | 无 `[credential]`、无 `insteadOf`、无 `user.name/user.email`、无 `http.proxy` 凭据 |
| `.gitignore` | 含 `.env`、`tiny-agent.log`、`tiny-agent*` | 低 | 忽略规则有效；但 `tiny-agent-*` 过宽，误伤 `docs/tiny-agent-tour.html`（非泄露，仅提示） |
| 仓库可见性 | **待确认** | 待定 | 若为 public，则 §2.2 的姓名/邮箱/路径均对外可见，风险升级；若为 private，风险显著降低 |
| `idcos.com` 域名属性 | **待确认** | 待定 | 疑为公司/内部域名（结合工程背景），未在文档或历史正文中出现，仅出现在提交元数据邮箱 |

`.git/config` 关键片段（无凭据字段）：

```
[remote "origin"]
    url = https://github.com/Feixu2015/tiny-agent.git
    fetch = +refs/heads/*:refs/remotes/origin/*
```

---

## 4. 结论：哪些属于「必须入 .env」的既成问题

**结论：无。** 本次文档面 + 历史面审计**没有发现任何真实凭证**，因此不存在「必须迁入 `.env`」的密钥类既成问题。密钥管理现状已符合最佳实践：

- 代码从环境变量读取：`cmd/main.go:81` `os.Getenv("OPENAI_API_KEY")`；`cmd/main.go:92-94` 回退 `os.Getenv("API_KEY")`。
- `.env` 已被 `.gitignore:21` 忽略，且从未进入历史。
- `.env.example` 仅含占位符 `OPENAI_API_KEY=sk-***`，可安全公开。

**真正需要处置的是隐私脱敏（与 `.env` 无关）：**

1. **当前文档（高优先，改动最小）**：将 `docs/plan/mcp-support.md:67,74-78` 的 `/Users/***/...` 改为相对路径或 `<your-home>` 占位符。
2. **git 历史（视可见性决定）**：
   - 若仓库为 public：H9/H10 的姓名与邮箱已公开，建议用 `git filter-repo` 重写相关提交的 author/committer（**属破坏性操作，须先与仓库所有者确认并备份**）。
   - 若仓库为 private：可仅修正当前文档，历史清理列为可选项。
3. **提交邮箱规范**：后续提交改用 GitHub `noreply` 地址，避免个人邮箱再次进入元数据。

**待确认事项（建议人工核验）**
- 仓库 public / private 可见性；
- `idcos.com` 是否为内部/公司域名；
- H9 中 `毕**` 是否为同事本人知情同意公开其姓名与邮箱。

---

## 附录：审计命令（只读，可复现）

```bash
# 文档/根 markdown 关键词与隐私模式
grep -rniE 'api[_-]?key|secret|token|password|bearer|sk-[A-Za-z0-9]|AKIA|webhook|credential|/Users/|@[a-z0-9.-]+\.[a-z]{2,}|1[3-9][0-9]{9}' docs README.md readme-en.md AGENTS.md
grep -rnoE '([0-9]{1,3}\.){3}[0-9]{1,3}(:[0-9]+)?|https?://[^ )"`]+' docs README.md readme-en.md AGENTS.md

# 历史敏感文件名
git rev-list --all | while read c; do git ls-tree -r --name-only "$c"; done | sort -u | grep -iE '(^|/)\.env|secret|credential|token|apikey|private|\.pem$|\.key$|id_rsa|password'

# pickaxe 关键模式
git log --all --oneline -S'sk-' -- .
git log --all --oneline -S'OPENAI_API_KEY' -- .
git log --all --oneline -S'/Users/***' -- .

# 逐提交树扫描真实密钥值（结果 0 命中）
for c in $(git rev-list --all); do git grep -nEI 'sk-[A-Za-z0-9]{16,}|AKIA[0-9A-Z]{16}|ghp_[A-Za-z0-9]{30,}|xox[baprs]-|Bearer [A-Za-z0-9._-]{20,}|(password|secret)[[:space:]]*[:=]' "$c" --; done
```
