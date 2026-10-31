# ISSUE-004: toolsSupported *bool 三重态反模式

## 状态
- [x] 已诊断
- [x] 已修复 L1 (error classification via typed sentinel)
- [ ] 已修复 L2 (provider capability())
- [ ] 已修复 L3 (OpenAPI-style capabilities negotiation)

## 严重度: MEDIUM

## 问题描述

`Agent.toolsSupported` 是 `*bool` (nil/true/false)。三重态 bool 是 Go 反模式——它存在的唯一原因是 provider 接口不声明 capabilities，迫使 agent 运行时去"试"和"猜"。

`isToolsUnsupportedError()` 靠字符串匹配 `"unexpected EOF"` 和 `"error 400/422"` 来判断"不支持 tools"——脆弱且无法穷举。

## Level Up 修复方案

### L1 — 错误分类 sentinel (本次执行)
- [x] 引入 `ErrUnsupportedTools` 错误类型
- [x] provider 遇到缺乏 tools 时返回此 sentinel 而非依赖字符串匹配
- [x] `toolsSupported` 保持 bool (去掉 nil 态，NewAgent 初始化为 probing)
- [x] Agent.Run 不再靠猜，而是检查 error.Is

### L2 — provider capability() 方法 (下一轮)
- [ ] 在 `Provider` 接口加 `SupportsTools() bool` 方法
- [ ] OpenAI impl 返回 true, Ollama impl 根据 model 形为判断
- [ ] Agent 直接用 capability，无需 probe

### L3 — 能力协商 (远期)
- [ ] 实现 RFC-style `GET /capabilities` endpoint 检查
- [ ] 对未知 provider，cache probe 结果到 `~/.tiny-agent/cache/` 以加速下次启动
