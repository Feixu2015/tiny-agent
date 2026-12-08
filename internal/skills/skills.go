// Package skills implements a slash-command system inspired by Claude Code skills.
// Each skill is a named handler that provides specialized behavior when invoked
// with a "/" prefix (e.g. "/aidlc", "/aidlc --status", "/aidlc --doctor").
package skills

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Input represents a parsed slash-command invocation.
type Input struct {
	Command string   // e.g. "aidlc"
	Args    []string // e.g. ["--status"]
	Raw     string   // e.g. "/aidlc --status"
	CWD     string
}

// Output is what a skill returns.
type Output struct {
	// SystemPromptOverride replaces the agent's system prompt for this and
	// subsequent turns (until cleared).
	SystemPromptOverride string
	// InjectContext is additional context appended at session start / compaction.
	InjectContext string
	// RunOnce means the skill handles everything in one shot (no ReAct loop).
	RunOnce bool
	// Result is the direct result when RunOnce is true.
	Result string
	// Handled marks whether the skill consumed the command.
	Handled bool
}

// Handler is a skill's execution function.
type Handler func(ctx context.Context, input Input, agentContext AgentContext) (Output, error)

// AgentContext provides skill handlers access to agent internals.
type AgentContext struct {
	ProviderName  string
	Model         string
	Messages      []MessageSummary
	TurnCount     int
	ToolCallCount int
}

// MessageSummary is a lightweight view of a conversation message.
type MessageSummary struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Registry holds all registered skills.
type Registry struct {
	mu      sync.RWMutex
	skills  map[string]Handler
	aliases map[string]string // alias -> canonical name
}

// NewRegistry creates a new skill registry.
func NewRegistry() *Registry {
	return &Registry{
		skills:  make(map[string]Handler),
		aliases: make(map[string]string),
	}
}

// Register adds a skill handler.
func (r *Registry) Register(name string, handler Handler) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.skills[name] = handler
}

// RegisterAlias registers an alias for a skill.
func (r *Registry) RegisterAlias(alias, target string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.aliases[alias] = target
}

// Parse parses a raw input string into a skill Input.
// Returns nil if the input doesn't start with "/".
func Parse(raw string) *Input {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "/") {
		return nil
	}
	parts := strings.Fields(raw[1:])
	if len(parts) == 0 {
		return nil
	}
	cwd, _ := os.Getwd()
	return &Input{
		Command: parts[0],
		Args:    parts[1:],
		Raw:     raw,
		CWD:     cwd,
	}
}

// Execute runs the handler for a parsed input.
func (r *Registry) Execute(ctx context.Context, input Input, agentCtx AgentContext) (Output, error) {
	r.mu.RLock()
	handler, ok := r.skills[input.Command]
	if !ok {
		if canonical, found := r.aliases[input.Command]; found {
			handler = r.skills[canonical]
			ok = found
		}
	}
	r.mu.RUnlock()

	if !ok {
		return Output{Handled: false}, fmt.Errorf("unknown skill: /%s", input.Command)
	}

	return handler(ctx, input, agentCtx)
}

// List returns all registered skill names.
func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.skills))
	for name := range r.skills {
		names = append(names, name)
	}
	return names
}

// LoadSKILLMD reads a SKILL.md file from a skills directory.
// SKILL.md format: JSON frontmatter (optional) followed by markdown body.
func LoadSKILLMD(skillDir string) (map[string]string, string, error) {
	data, err := os.ReadFile(filepath.Join(skillDir, "SKILL.md"))
	if err != nil {
		return nil, "", err
	}

	content := string(data)
	frontmatter := make(map[string]string)

	// Parse YAML-like frontmatter between --- markers
	if strings.HasPrefix(content, "---") {
		parts := strings.SplitN(content[3:], "---", 2)
		if len(parts) == 2 {
			fmLines := strings.Split(strings.TrimSpace(parts[0]), "\n")
			for _, line := range fmLines {
				line = strings.TrimSpace(line)
				if idx := strings.Index(line, ":"); idx > 0 {
					key := strings.TrimSpace(line[:idx])
					val := strings.Trim(strings.TrimSpace(line[idx+1:]), "\"'")
					frontmatter[key] = val
				}
			}
			content = parts[1]
		}
	}

	return frontmatter, content, nil
}

// ArgsToMap converts skill args like ["--status", "--foo", "bar"] to a map.
func ArgsToMap(args []string) map[string]string {
	result := make(map[string]string)
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "--") {
			key := strings.TrimLeft(args[i], "-")
			if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				result[key] = args[i+1]
				i++
			} else {
				result[key] = "true"
			}
		}
	}
	return result
}

// JSON args serialization
func ArgsToJSON(args []string) string {
	m := ArgsToMap(args)
	data, _ := json.Marshal(m)
	return string(data)
}
