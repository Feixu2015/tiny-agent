package agent

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"tiny-agent/pkg/api"
)

// sessionFileVersion 是持久化会话文件的格式版本，用于将来迁移。
const sessionFileVersion = 1

// SessionSnapshot 是一个可持久化的 Agent 会话快照。
// 消息列表包含 system 提示，恢复时整体替换当前内存中的历史。
type SessionSnapshot struct {
	Version       int           `json:"version"`
	ID            string        `json:"id"`
	CreatedAt     time.Time     `json:"created_at"`
	Model         string        `json:"model"`
	WorkDir       string        `json:"work_dir,omitempty"`
	Messages      []api.Message `json:"messages"`
	Decisions     []string      `json:"decisions,omitempty"`
	APICallCount  int           `json:"api_call_count"`
	ToolCallCount int           `json:"tool_call_count"`
}

// SessionsDir 返回会话存储目录：$TINY_AGENT_SESSIONS_DIR 优先，
// 否则 ~/.tiny-agent/sessions。
func SessionsDir() string {
	if dir := os.Getenv("TINY_AGENT_SESSIONS_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".tiny-agent", "sessions")
}

// SanitizeSessionID 校验并清洗用户传入的会话 ID，防止路径穿越。
// 只允许字母、数字、下划线、连字符和点。
func SanitizeSessionID(id string) (string, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return "", fmt.Errorf("empty session id")
	}
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.':
		default:
			return "", fmt.Errorf("invalid session id %q: only letters, digits, '-', '_' and '.' are allowed", id)
		}
	}
	if id == "." || id == ".." {
		return "", fmt.Errorf("invalid session id %q", id)
	}
	return id, nil
}

// Serialize 把当前会话状态编码为 JSON 快照。
func (a *Agent) Serialize(id string) ([]byte, error) {
	snap := SessionSnapshot{
		Version:       sessionFileVersion,
		ID:            id,
		CreatedAt:     time.Now(),
		Model:         a.model,
		Messages:      a.messages,
		Decisions:     a.Decisions(),
		APICallCount:  a.apiCallCount,
		ToolCallCount: a.toolCallCount,
	}
	if wd, err := os.Getwd(); err == nil {
		snap.WorkDir = wd
	}
	return json.MarshalIndent(snap, "", "  ")
}

// SaveSession 把当前会话写入 SessionsDir/<id>.json（原子写：先写临时文件再 rename）。
func (a *Agent) SaveSession(id string) (string, error) {
	id, err := SanitizeSessionID(id)
	if err != nil {
		return "", err
	}
	dir := SessionsDir()
	if dir == "" {
		return "", fmt.Errorf("cannot determine sessions directory")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("cannot create sessions dir: %w", err)
	}
	data, err := a.Serialize(id)
	if err != nil {
		return "", fmt.Errorf("serialize session: %w", err)
	}
	path := filepath.Join(dir, id+".json")
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return "", fmt.Errorf("write session file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return "", fmt.Errorf("commit session file: %w", err)
	}
	return path, nil
}

// LoadSession 从 SessionsDir/<id>.json 恢复会话：整体替换消息历史，
// 并恢复 decisions 与计数器。estimatedTokens 重新计算。
func (a *Agent) LoadSession(id string) (int, error) {
	id, err := SanitizeSessionID(id)
	if err != nil {
		return 0, err
	}
	path := filepath.Join(SessionsDir(), id+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("read session %q: %w", id, err)
	}
	var snap SessionSnapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return 0, fmt.Errorf("parse session %q: %w", id, err)
	}
	if snap.Version > sessionFileVersion {
		return 0, fmt.Errorf("session %q uses unsupported version %d (this build supports up to %d)", id, snap.Version, sessionFileVersion)
	}
	if len(snap.Messages) == 0 {
		return 0, fmt.Errorf("session %q contains no messages", id)
	}

	a.messages = snap.Messages
	a.estimatedTokens = estimateTokens(a.messages)
	a.apiCallCount = snap.APICallCount
	a.toolCallCount = snap.ToolCallCount

	a.decisionsMu.Lock()
	a.decisions = append([]string(nil), snap.Decisions...)
	a.decisionsMu.Unlock()

	return len(snap.Messages), nil
}

// ListSessions 返回所有已保存的会话文件名（不含 .json 后缀），按修改时间倒序。
func ListSessions() ([]string, error) {
	dir := SessionsDir()
	if dir == "" {
		return nil, fmt.Errorf("cannot determine sessions directory")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	type item struct {
		id  string
		mod time.Time
	}
	items := make([]item, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		items = append(items, item{id: strings.TrimSuffix(e.Name(), ".json"), mod: info.ModTime()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.id
	}
	return ids, nil
}

// SessionSummary 是用于列表展示的会话摘要。
type SessionSummary struct {
	ID           string    `json:"id"`
	ModifiedAt   time.Time `json:"modified_at"`
	MessageCount int       `json:"message_count"`
	WorkDir      string    `json:"work_dir,omitempty"`
	FirstUser    string    `json:"first_user,omitempty"` // 首条用户消息（单行截断前）
}

// DescribeSessions 列出所有已保存会话及其消息数，按修改时间倒序。
func DescribeSessions() ([]SessionSummary, error) {
	ids, err := ListSessions()
	if err != nil {
		return nil, err
	}
	out := make([]SessionSummary, 0, len(ids))
	for _, id := range ids {
		path := filepath.Join(SessionsDir(), id+".json")
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var snap SessionSnapshot
		if err := json.Unmarshal(data, &snap); err != nil {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		sum := SessionSummary{
			ID:           id,
			ModifiedAt:   info.ModTime(),
			MessageCount: len(snap.Messages),
			WorkDir:      snap.WorkDir,
		}
		for _, m := range snap.Messages {
			if m.Role == "user" {
				sum.FirstUser = m.Content
				break
			}
		}
		out = append(out, sum)
	}
	return out, nil
}
