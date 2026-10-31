# ISSUE-002: grep 虚假实现 (strings.Contains 伪装正则)

## 状态
- [x] 已诊断
- [x] 已修复 L1 regex
- [ ] 已修复 L2 反向引用/替换输出
- [ ] 已修复 L3 ripgrep 集成

## 严重度: HIGH

## 问题描述

`internal/tool/extended.go` 中 `regexWrapper.MatchString` 实际调用 `strings.Contains(s, pattern)`，但 JSON schema description 写的是 "Regex pattern to search for"。用户传入 `error \d+` 只会做字面搜索。

## Level Up 修复方案

### L1 — 真实 regex 支持 (本次执行)
- [x] `regexWrapper` 改用 `regexp.MustCompile` 编译 pattern
- [x] 编译失败时 fallback 到 `strings.Contains`（仍然可用）
- [x] 更新 schema description 明确 "Regex (fallback to literal on invalid pattern)"

### L2 — 反向引用 + 跨行匹配 + 替换输出 (下一轮)
- [ ] 支持 `(?s)` 多行模式 flag
- [ ] `--replace <template>` 输出替换后内容（group 引用 `$1 $2`）
- [ ] 上下文行输出：`-A 2 -B 1 -C 3`

### L3 — ripgrep 集成 + 大文件流式 (远期)
- [ ] 检测 `rg` 在 PATH 上有则 fork 到 ripgrep（10GB+ 文件秒级）
- [ ] 输出与当前 `output_mode` 兼容
- [ ] 无 rg 时 fallback 到 Go 实现


## 修复结果

```go
// Before:
type regexWrapper struct { pattern string }
func (r *regexWrapper) MatchString(s string) bool {
    return strings.Contains(s, pattern)  // BUG
}

// After:
type regexWrapper struct {
    pattern string
    re      *regexp.Regexp  // compiled if valid regex
}
func (r *regexWrapper) MatchString(s string) bool {
    if r.re != nil { return r.re.MatchString(s) }
    return strings.Contains(s, r.pattern)  // fallback
}
```
