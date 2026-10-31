# ISSUE-005: Shell Mode 无安全沙箱

## 状态
- [x] 已诊断
- [x] 已修复 L1 (视觉警告)
- [ ] 已修复 L2 (confirm 提示)
- [ ] 已修复 L3 (allowlist + jail)

## 严重度: HIGH

## 问题描述

`internal/shellmode/raw_input.go` 中的 `ExecuteShell()` 直接 `sh -c` 执行用户输入，无任何限制。黄色 `?` prompt 暗示"安全"但实际是裸 shell。

## Level Up 修复方案

### L1 — Shell prompt 改为警告色 (本次)
- [x] Shell Mode prompt 改为红色 `\033[31m` + `⚠` 符号
- [x] 首次进入 Shell Mode 时打印"NO SANDBOX"警告

### L2 — 确认提示 (下一轮)
- [ ] 执行含 `rm`/`curl`/`sudo` 的命令前要求确认
- [ ] 超时命令自动 kill

### L3 — jail (远期)
- [ ] macOS seatbox / Linux bubblewrap 隔离
- [ ] 用户配置文件定义 allowed commands
