# ISSUE-001: 零测试覆盖

## 状态
- [x] 已诊断
- [ ] 已修复
- [ ] 已验证

## 严重度: CRITICAL

## 问题描述

整个项目 3212 行 Go 代码中，`*_test.go` 文件只有 `internal/mcp/client_test.go` 且为空文件。这意味着：
- 任何重构都可能引入无感知的回归
- 上下文压缩、hook 分发、模式切换等核心确定性路径完全没有验证
- `go test ./...` 返回 0 个测试

## 影响范围
- `internal/agent/agent.go` — toolsSupported 探测、压缩触发
- `internal/agent/compress.go` — 消息列表折叠
- `internal/hooks/hooks.go` — hook 分发、阻断语义
- `internal/tool/extended.go` — grep/glob/edit
- `internal/shellmode/raw_input.go` — 模式切换

## Level Up 修复方案

### L1 — 核心路径最小测试覆盖 (本次执行)
- [ ] `hooks/registry_test.go`: 验证 Register / Fire / PreToolUse 阻断语义
- [ ] `agent/compress_test.go`: 验证压缩窗口计算 + 消息折叠
- [ ] `tool/extended_test.go`: 验证 edit_file / glob_files / grep 正确实现

### L2 — 接口契约测试 + Table-driven (下一轮)
- [ ] `provider/provider_mock_test.go`: Mock Provider 测试 toolsSupported 探测
- [ ] `skills/registry_test.go`: 验证 slash-command 分发
- [ ] 全 table-driven 覆盖边界: 空 messages、nil registry、并发 fire

### L3 — 集成测试 + CI 集成 + 覆盖率门禁 (远期)
- [ ] `cmd/integration_test.go`: 用 mock LLM + temp dir 跑完整 Run() 循环
- [ ] GitHub Actions CI: `go test ./... -cover` + 50% 覆盖率门禁
- [ ] `make bench`: benchmark 大消息列表的压缩性能
