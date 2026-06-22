package ui

import (
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

// StatusBar 是终端底部状态栏渲染器。
// 通过 ANSI scroll region 将最后一行保留给状态栏，其余行正常滚动。
type StatusBar struct {
	mu        sync.Mutex
	w         io.Writer
	enabled   bool
	rows      int
	cols      int
	toolName  string
	toolArgs  string
	active    bool
	startAt   time.Time
	model     string
	maxTok    int
	curTok    int
	apiCount  int // 累计对话轮次
	toolCount int // 累计工具调用次数

	toolsSupported *bool
	lastLine       string // 上次渲染的内容，未变化时跳过 ANSI 写入避免闪烁
}

// NewStatusBar 创建状态栏，检测终端并获取尺寸。
// rows ≤ 2 时自动禁用。
func NewStatusBar(w io.Writer) *StatusBar {
	s := &StatusBar{w: w}
	f, ok := w.(*os.File)
	if !ok {
		return s
	}
	fi, err := f.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return s
	}
	rows, cols, ok := getWinsize(int(f.Fd()))
	if ok && rows > 2 {
		s.enabled = true
		s.rows = rows
		s.cols = cols
	}
	return s
}

// Setup 设置 scroll region [1; rows-1]，光标移到 region 末行。
func (s *StatusBar) Setup() {
	if !s.enabled {
		return
	}
	fmt.Fprintf(s.w, "\033[1;%dr", s.rows-1)
	fmt.Fprintf(s.w, "\033[%d;1H", s.rows-1)
}

// Teardown 清除状态行，重置 scroll region。
func (s *StatusBar) Teardown() {
	if !s.enabled {
		return
	}
	fmt.Fprintf(s.w, "\033[%d;1H\033[K", s.rows)
	fmt.Fprint(s.w, "\033[r")
}

// SetTool 设置当前执行的工具信息。name="" 表示无工具运行。
func (s *StatusBar) SetTool(name string, args map[string]any) {
	s.toolName = name
	if name == "" {
		s.toolArgs = ""
	} else {
		s.toolArgs = summarizeArgs(args)
	}
}

// StartTimer 标记 agent 开始运行，记录起始时间。
func (s *StatusBar) StartTimer() {
	s.active = true
	s.startAt = time.Now()
}

// StopTimer 标记 agent 停止运行，重置状态并渲染空闲行。
func (s *StatusBar) StopTimer() {
	s.active = false
	s.toolName = ""
	s.toolArgs = ""
	s.lastLine = ""
	s.Render()
}

// SetModel 设置模型名和最大 token 数（右侧显示用）。
func (s *StatusBar) SetModel(model string, maxTokens int) {
	s.model = model
	s.maxTok = maxTokens
}

// SetTokens 更新当前 token 用量（每秒由 ticker 轮询）。
func (s *StatusBar) SetTokens(cur int) {
	s.curTok = cur
}

// SetCounts 更新累计对话轮次与工具调用次数（状态栏左侧实时显示）。
func (s *StatusBar) SetCounts(apiCount, toolCount int) {
	s.apiCount = apiCount
	s.toolCount = toolCount
}

// SetToolsSupported 更新工具支持状态，nil 表示未知。
func (s *StatusBar) SetToolsSupported(supported *bool) {
	s.toolsSupported = supported
}

// Render 在终端末行渲染状态栏。
// 布局：左侧任务状态 + 耗时，右侧模型 + token 用量。
// 一行放不下时仅显示左侧。
// 内容未变化时跳过 ANSI 写入，避免 idle 期间 ticker 每秒触发终端重绘导致闪烁。
func (s *StatusBar) Render() {
	if !s.enabled {
		return
	}

	left := s.buildLeft()
	right := s.buildRight()
	line := s.layout(left, right)

	s.mu.Lock()
	defer s.mu.Unlock()

	if line == s.lastLine {
		return
	}
	s.lastLine = line

	fmt.Fprint(s.w, "\033[s")
	fmt.Fprintf(s.w, "\033[%d;1H%s\033[K", s.rows, line)
	fmt.Fprint(s.w, "\033[u")
}

func (s *StatusBar) buildLeft() string {
	counts := fmt.Sprintf("💬%d 🔨%d", s.apiCount, s.toolCount)
	elapsed := time.Since(s.startAt)
	if s.toolName != "" {
		return fmt.Sprintf("▶ %s %s  ⏱ %.1fs  %s", s.toolName, s.toolArgs, elapsed.Seconds(), counts)
	}
	if s.active {
		return fmt.Sprintf("◌ thinking  ⏱ %.1fs  %s", elapsed.Seconds(), counts)
	}
	return fmt.Sprintf("⏎ idle  %s", counts)
}

func (s *StatusBar) buildRight() string {
	if s.model == "" {
		return ""
	}
	cur := formatTok(s.curTok)
	max := formatMaxTok(s.maxTok)
	toolStatus := "?"
	if s.toolsSupported != nil {
		if *s.toolsSupported {
			toolStatus = "🔧"
		} else {
			toolStatus = "🚫"
		}
	}
	return fmt.Sprintf("%s %s  %s/%s", toolStatus, s.model, cur, max)
}

func (s *StatusBar) layout(left, right string) string {
	if right == "" {
		if len(left) > s.cols {
			return truncateBytes(left, s.cols)
		}
		return left
	}
	if len(left)+2+len(right) > s.cols {
		if len(left) > s.cols {
			return truncateBytes(left, s.cols)
		}
		return left
	}
	pad := s.cols - len(left) - len(right)
	return left + strings.Repeat(" ", pad) + right
}

// truncateBytes 返回 s 的最长前缀，使其字节长度不超过 limit，且不会从多字节字符中间截断。
// 由于 UTF-8 字符的字节数始终 ≥ 其终端列宽，按字节预算截断可保证显示宽度不超过 limit 列。
func truncateBytes(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(s) <= limit {
		return s
	}
	end := 0
	for i := range s {
		if i > limit {
			break
		}
		end = i
	}
	return s[:end]
}

func formatTok(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	return fmt.Sprintf("%.1fk", float64(n)/1000)
}

func formatMaxTok(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%dk", n/1000)
	}
	return fmt.Sprintf("%dk", n/1000)
}

func summarizeArgs(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('(')
	first := true
	for k, v := range args {
		if !first {
			b.WriteString(", ")
		}
		first = false
		fmt.Fprintf(&b, "%s=", k)
		s := fmt.Sprintf("%v", v)
		if len(s) > 30 {
			s = s[:30] + "..."
		}
		b.WriteString(s)
	}
	b.WriteByte(')')
	return b.String()
}
