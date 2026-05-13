# Go CLI 最小化设计

## 单包架构

所有源码放在 `package main`，无内部包拆分。对于 500 行左右的 CLI 工具，这是可读性和维护成本的最佳平衡点。

## 工具系统

`Tool` 结构体将 JSON Schema（给模型看）与 Go Handler（本地执行）绑定：

```go
type Tool struct {
    Definition ToolDefinition
    Handler    func(args map[string]interface{}) (string, error)
}
```

- 新增工具只需在 `GetTools()` 中追加条目
- `NewAgent` 自动遍历注册，无需改动 `agent.go` 的注册逻辑

## ReAct 循环

`Agent.Run` 的核心循环：
1. 追加 user message
2. 检查上下文压缩
3. 调用 API（携带 tools）
4. 若返回 `tool_calls`，逐个执行并回填 `tool` 结果消息
5. 重复 3-4 直到模型返回纯文本 assistant message

## 上下文压缩

- **触发阈值**：`estimatedTokens >= 0.8 * maxContextTokens`
- **保留策略**：system message + 最近 8 条消息
- **压缩方式**：将更早的消息发送给模型做摘要，替换为单条 summary message
- **Token 估算**：`len(content)/4` + per-message overhead，API 返回 `usage.total_tokens` 时优先使用真实值

## 关键教训

- 上下文压缩是额外 API 调用，需计入 token 消耗
- 摘要 prompt 需要明确保留文件路径、代码变更等关键信息
