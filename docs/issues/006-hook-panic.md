# ISSUE-006: Hook handler panic 导致 agent 崩溃

## 状态
- [x] 已诊断
- [x] 已修复 L1 (recover in Fire)
- [ ] 已修复 L2 (PANIC audit log)
- [ ] 已修复 L3 (per-hook goroutine sandbox)

## 严重度: HIGH

## 问题描述

`hooks.Registry.Fire()` 顺序调用 handlers。一个 handler panic 会直接 propagate 到 agent.Run() 并崩溃整个进程。而 Claude Code 的 hooks 是独立进程，隔离了 panic。

## Level Up 修复方案

### L1 — recover() in Fire loop (本次)
- [x] 在 handler 调用外包裹 defer recover()
- [x] panic 被 log 为 "[hooks] PANIC in handler: ..." 然后跳过该 handler

### L2 — 审计日志 (下一轮)
- [ ] 记录 panic handler 的 registry index + 累计次数
- [ ] 超过 N 次后自动 deregister 该 handler (circuit breaker)

### 3 — goroutine sandbox (远期)
- [ ] 每个 handler 在独立 goroutine 中运行，主循环 select timeout
- [ ] 超时 handler 被标记为 slow 并自动降级为 advisory
