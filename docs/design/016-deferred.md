# DEFERRED-016 — OnActivate/OnDeactivate / Hook Persistence / Rate-Limit

> Status: **DEFERRED** · Review date: v5 planning · Owner: TBD

三项在 v4.5 的严苛审视中评定为"STILL OPEN"。本轮迭代决定 **暂不实现**。
本文件记录决定依据 + 未来触发重审的条件，以便追溯。

---

## 1. Skill 模型: 没有 formal onActivate/onDeactivate hook (4.4)

**现状**：Agent 提供 `PushNamespace/PopNamespace` 栈操作，但 skill 作者必须自行
在正确时机手动调用；registry 没有 per-handler owner tag，无法批量 un-register。

**不做决定依据**：
- 当前 skill 生态仅 0–3 个活跃 skill，策略泄漏风险尚未实际出现
- handler 闭包无法序列化、owner-tag cleanup 需要侵入 registry，ROI 不够
- 引入 OnActivate 后 skill 初始化代价升高，可能影响 REPL 冷启动时延

**未来触发重审条件** (任何一条满足即重新评估)：
1. 同时活跃 skill ≥ 5（手动 push/pop 不再可靠）
2. 出现至少一次"skill 激活后 hook 泄漏到下一个 skill"的生产事故
3. 有第三方独立发布 skill（owner tag 成为必需安全边界）

**未来实现基线**（评估通过后以此为准）:
- `Skill` 接口增加 `OnActivate(ctx, registry) error` / `OnDeactivate(registry)` 回调
- registry handler 挂 `owner string` 字段，deactivate 时按 owner 批量 unregister
- OnActivate 必须幂等：同一 skill 连续 activate 两次不产生重复 handler

---

## 2. Hook 链无外部持久化 (4.5)

**现状**：所有 `Register*` 写入 runtime map，进程退出即丢失；无审计 trail；
无法通过 JSON/YAML 配置复现当前 hook 链。

**不做决定依据**：
- handler 不可序列化（闭包），JSON payload 只能是名字 + 参数，需要维护 name→factory 注册表
- 当前用户都为本地 single-process，SIGHUP reload 需求不迫切
- 合规/审计要求尚未对本产品生效（截至 v4.5）

**未来触发重审条件**：
1. 用户需求明确要求 `--hooks-config <file>` 或热加载
2. 部署环境需要 SOX / ISO27001 级别审计
3. 用户反馈"重启后 policy 看不见" ≥ 3 次

**未来实现基线**：
- `Registry.Save(w)` 输出 JSON：`[{ns, tag, hookType, name, args...}]`
- `Registry.Load(r)` 路由到 `namedHookFactory[name]` 实例化再注册
- 启动参数 `--hooks-config /path.yaml`，可选 `--watch` 热更新
- 升级时注意 copy-on-write 一致性

---

## 3. 没有 rate-limit / cost 控制 (4.6)

**现状**：PreToolUse 仅有 allow/deny 二元决策；无滑动窗口 / token budget /
per-NS 配额；付费 API 场景下 cost 不可控。

**不做决定依据**：
- 当前用户群为本地 Ollama + 免费 tier 为主，cost 尚未构成实际损失
- provider `Usage` 字段在部分后端不可靠（fallback 估算误差大），限制准确性有限
- v4.5 需要交付节奏优先修复明确故障类问题（goroutine leak / Compress 盲区 / nil logger）

**未来触发重审条件**：
1. 用户使用付费 API（OpenAI/Anthropic）占比 > 30%
2. 出现一次"失控循环烧掉 >\$5"的用户反馈
3. 产品进入多用户 / CI-as-a-Service 场景

**未来实现基线**：
- `HookOutput.QuotaConsumed` 字段（本次 hook 调用等价 token 数）
- registry 内置 `atomic.Int64` 全期 cost 累计 + per-NS 软限
- 超过软限时 deny 优先；硬限（绝对上限）触发 session 自动终止
- provider 真实 `Usage` 返回后校准本地估算（PostToolUse hook 修正）

---

## 追溯 URI

可在未来讨论中引用:

```
docs/design/016-deferred.md#1-skill-模型-没有-formal-onactivatedeactivate-hook-44
docs/design/016-deferred.md#2-hook-链无外部持久化-45
docs/design/016-deferred.md#3-没有-rate-limit-cost-控制-46
```

与 v4.5 HTML 导览的对应章节:

- `docs/tiny-agent-tour.html#open-4-4`
- `docs/tiny-agent-tour.html#open-4-5`
- `docs/tiny-agent-tour.html#open-4-6`
