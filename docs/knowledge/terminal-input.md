# 终端输入处理

## 阶段 1：bufio.Reader

初始使用 `bufio.Reader.ReadString('\n')`：
- 优点：简单、零依赖
- 缺点：无行编辑、无历史记录、中文删除时光标错位

## 阶段 2：多行输入支持

### 粘贴检测

利用 `bufio.Reader.Buffered()` 检测粘贴行为：

```go
for reader.Buffered() > 0 {
    next, _ := reader.ReadString('\n')
    input += next
}
```

- 手动输入时，两次按键之间有延迟，`Buffered()` 通常为 0
- 粘贴时，所有内容瞬间进入 buffer，`Buffered()` > 0，自动合并

### 续行符

行尾 `\` 表示续行，适合手动输入多行：

```
> write a script \
  that prints hello
```

## 阶段 3：引入 readline

`github.com/chzyer/readline`（+200KB 体积）解决：
- 中文宽字符删除/光标移动
- 行内编辑（左右箭头、Home/End）
- 历史记录（`~/.tiny-agent-history`）
- Ctrl+C / Ctrl+D 行为统一

### 取舍

引入 readline 后，**粘贴多行自动合并功能丢失**（readline 不暴露底层 reader）。目前保留 `\` 续行作为补偿。
