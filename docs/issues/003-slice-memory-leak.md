# ISSUE-003: compress.go 中 slice 引用导致内存泄漏

## 状态
- [x] 已诊断
- [x] 已修复 L1 (copy before release)
- [ ] 已验证 L2 (benchmark 证明)
- [ ] 已修复 L3 (更高效的压缩策略)

## 严重度: HIGH

## 问题描述

Go 的 slice 是底层数组的视图。`compress.go` 中:

```go
toSummarize := a.messages[1:len-8]  // 共享底层数组!
```

即使后续 `a.messages` 被替换为更短的 slice，`toSummarize` 仍引用原数组的较大片段，阻止 GC 回收。在长对话频繁压缩场景下是 OOM 慢炸弹。

## Level Up 修复方案

### L1 — copy 后释放 (本次)
- [x] `append([]api.Message{}, a.messages[1:len-8]...)` 显式拷贝
- [x] 添加压缩测试验证 system message 保留

### L2 — 证明 + 溢出保护 (下一轮)
- [ ] BenchmarkTest 测 10000 次压缩后的 heap 增长
- [ ] 对 toSummarize 加 max cap (超 N 条时只取最近的)

### L3 — ring buffer / off-heap (远期)
- [ ] 用环形缓冲区替代线性 append+截取
- [ ] 大消息 (单条 > 100KB) 自动 offload 到 tempfile
