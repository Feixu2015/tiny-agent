# 状态栏：对话次数与工具使用次数

## 改动概述

在终端底部状态栏新增两个实时计数器，每轮对话期间持续更新：

- **对话次数（💬）**：累计的 LLM 对话轮次。Agent 每收到一次模型应答即 +1，因此在 ReAct 循环的中间过程中会逐步增长。
- **工具使用次数（🔨）**：累计的工具调用次数。每执行一个 `tool_call` 即 +1。

两者均为会话级累计值，执行 `clear` 命令时与历史一并归零。

## 实现细节

### Agent 层计数（`internal/agent/agent.go`）

- `Agent` 结构体新增 `apiCallCount`、`toolCallCount` 两个字段，并提供 `APICallCount()`、`ToolCallCount()` 读取方法。
- `Run` 的 ReAct 循环中，在校验 `resp.Choices` 非空后执行 `a.apiCallCount++`，即每完成一次模型应答计一次对话轮次。
  - 上下文压缩（`maybeCompress` → `compress`）产生的额外 API 调用**不计入**对话次数，计数只反映真实推理轮次。
  - tools 探测失败后的「去掉 tools 重试」仍属同一逻辑轮次，因增量点在循环体内只命中一次，不会重复计数。
- `executeToolCall` 入口处执行 `a.toolCallCount++`，作为唯一的工具执行汇聚点（内置工具与 MCP 工具都经过它）。
- `ClearHistory` 中将两个计数器重置为 0。

### 状态栏渲染（`internal/ui/statusbar.go`）

- `StatusBar` 新增 `apiCount`、`toolCount` 字段及 `SetCounts(apiCount, toolCount int)` 方法。
- `buildLeft` 在左侧状态文本末尾追加 `💬{对话次数} 🔨{工具次数}`，三种状态（运行工具 / thinking / idle）均显示，满足「每轮对话显示」。
  - 工具次数图标选用 🔨（HAMMER, U+1F528），与右侧表示「tools 是否支持」的 🔧（扳手）区分开。

### 实时刷新（`cmd/main.go`）

为保证「中间过程要更新数值」，在三处推送最新计数：

- **工具钩子** `OnToolStart` / `OnToolEnd`：工具开始/结束时立即 `SetCounts` 并 `Render`，工具次数即时跳动。
- **每秒 ticker**：与 token、tools 支持状态一同轮询 `SetCounts`，覆盖 thinking 阶段对话轮次的增长。
- **每次 `ag.Run` 返回后**（交互与非交互两条路径）：在 `StopTimer` 前 `SetCounts`，使 idle 行立即反映本轮最终计数。

## 验证

- `go build -o tiny-agent ./cmd` 通过。
- `gofmt -w` 对齐了结构体字段。

## 附带修复一：工具计数 emoji 重叠

最初工具计数用 🛠（U+1F6E0 HAMMER AND WRENCH，裸字符）。该字符 `Emoji_Presentation=No`，终端的 `wcwidth()` 按文本符号测量为 **1 列**，但字体往往把它绘制成 **2 列**的 emoji 字形——光标只前进 1 列，紧跟的数字被画在字形右半边，造成 `🛠4` 重叠。

- 对照 💬（U+1F4AC）是 `Emoji_Presentation=Yes`，字体与 wcwidth 都按 2 列算，故 `💬3` 不重叠。
- 修复：换成 `Emoji_Presentation=Yes` 的 🔨（U+1F528 HAMMER），字体与 wcwidth 一致（均 2 列），重叠消失，且与右侧 🔧 字形上可区分。
- 同类字符 ⏱（U+23F1，`Emoji_Presentation=No`）目前在常见终端被画成 1 列、与 wcwidth 一致，暂不受影响。

## 附带修复二：状态栏按 rune 安全截断

新增计数器后左侧 emoji 增多，借此一并修复 `layout` 的既有缺陷：终端过窄时原先用 `left[:s.cols]` 按**字节**截断，可能从多字节字符（emoji / 中文）中间切断，产生非法 UTF-8 乱码。

- 新增 `truncateBytes(s, limit)`：返回字节长度不超过 `limit` 且不在字符中间截断的最长前缀。
- 原理：UTF-8 字符的字节数始终 ≥ 其终端列宽，因此「按字节预算 + 只在 rune 边界截断」既不产生乱码，也保证显示宽度不超过 `s.cols` 列。
- `layout` 中两处 `left[:s.cols]` 替换为 `truncateBytes(left, s.cols)`。
- 已用 `utf8.ValidString` 对 emoji / 中文 / ASCII 多种边界 limit 验证：输出始终合法且不超预算。

## 显示效果

```
◌ thinking  ⏱ 2.3s  💬2 🔨3        🔧 gpt-4o  1.2k/128k
▶ read_file (path=main.go)  ⏱ 0.4s  💬3 🔨4   🔧 gpt-4o  1.5k/128k
⏎ idle  💬3 🔨4
```
