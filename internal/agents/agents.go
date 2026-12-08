// Package agents implements a multi-agent system inspired by Claude Code agents.
// Each agent is defined by a Markdown definition file with YAML frontmatter
// specifying name, description, model, tools, and disallowed tools.
package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Definition represents an agent definition loaded from a .md file.
type Definition struct {
	Name            string   `json:"name"`
	DisplayName     string   `json:"display_name"`
	Description     string   `json:"description"`
	Model           string   `json:"model"`
	Tools           []string `json:"tools"`
	DisallowedTools []string `json:"disallowed_tools"`
	SystemPrompt    string   `json:"-"` // Markdown body content
	FilePath        string   `json:"-"`
	rawFrontmatter  map[string]string
}

// Registry holds all loaded agent definitions.
type Registry struct {
	mu       sync.RWMutex
	agents   map[string]*Definition
	filePath string // directory loaded from
}

// NewRegistry creates a new agent registry.
func NewRegistry() *Registry {
	return &Registry{
		agents: make(map[string]*Definition),
	}
}

// LoadFromDir loads all agent definitions from a directory.
// Each .md file in the directory is parsed as an agent definition.
func (r *Registry) LoadFromDir(dir string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("cannot read agents dir: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		agent, err := loadAgentFromFile(path)
		if err != nil {
			// Log but continue loading other agents
			fmt.Fprintf(os.Stderr, "[agents] failed to load %s: %v\n", entry.Name(), err)
			continue
		}
		r.agents[agent.Name] = agent
	}

	r.filePath = dir
	return nil
}

// Get retrieves an agent by name.
func (r *Registry) Get(name string) (*Definition, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	agent, ok := r.agents[name]
	return agent, ok
}

// List returns all agent names.
func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.agents))
	for name := range r.agents {
		names = append(names, name)
	}
	return names
}

// All returns a copy of all definitions.
func (r *Registry) All() map[string]*Definition {
	r.mu.RLock()
	defer r.mu.RUnlock()
	result := make(map[string]*Definition, len(r.agents))
	for k, v := range r.agents {
		result[k] = v
	}
	return result
}

// SystemPromptFor composes the full system prompt for an agent invocation,
// including delegation knowledge preflight if present.
func (a *Definition) SystemPromptFor() string {
	return a.SystemPrompt
}

// extractFrontmatter parses YAML-like frontmatter from markdown content.
func extractFrontmatter(content string) (map[string]string, string) {
	fm := make(map[string]string)
	if !strings.HasPrefix(content, "---") {
		return fm, content
	}
	parts := strings.SplitN(content[3:], "---", 2)
	if len(parts) < 2 {
		return fm, content
	}

	fmText := parts[0]
	body := parts[1]

	// Simple key: value parser
	lines := strings.Split(fmText, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if idx := strings.Index(line, ":"); idx > 0 {
			key := strings.TrimSpace(line[:idx])
			val := strings.Trim(strings.TrimSpace(line[idx+1:]), "\"'")
			fm[key] = val
		}
	}
	return fm, body
}

// extractList extracts a YAML list value like: [item1, item2, "item 3"]
func extractList(s string) []string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "[")
	s = strings.TrimSuffix(s, "]")
	if s == "" {
		return nil
	}
	items := strings.Split(s, ",")
	result := make([]string, 0, len(items))
	for _, item := range items {
		item = strings.Trim(strings.TrimSpace(item), "\"'")
		if item != "" {
			result = append(result, item)
		}
	}
	return result
}

// loadAgentFromFile loads a single agent definition from a markdown file.
func loadAgentFromFile(path string) (*Definition, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	content := string(data)
	fm, body := extractFrontmatter(content)

	agent := &Definition{
		SystemPrompt:   body,
		FilePath:       path,
		rawFrontmatter: fm,
	}

	// Parse known frontmatter fields
	if name, ok := fm["name"]; ok {
		agent.Name = name
	} else {
		// Derive from filename: aidlc-developer-agent.md -> aidlc-developer-agent
		base := filepath.Base(path)
		agent.Name = strings.TrimSuffix(base, ".md")
	}

	if dn, ok := fm["display_name"]; ok {
		agent.DisplayName = dn
	}

	if desc, ok := fm["description"]; ok {
		// Handle YAML block scalar (> or |)
		desc = strings.TrimPrefix(desc, ">")
		desc = strings.TrimPrefix(desc, "|")
		agent.Description = strings.TrimSpace(desc)
	}

	if model, ok := fm["model"]; ok {
		agent.Model = model
	}

	if tools, ok := fm["tools"]; ok {
		agent.Tools = extractList(tools)
	}

	if dis, ok := fm["disallowed_tools"]; ok {
		agent.DisallowedTools = extractList(dis)
	}

	return agent, nil
}

// ToJSON serializes an agent definition.
func (a *Definition) ToJSON() string {
	data, _ := json.MarshalIndent(a, "", "  ")
	return string(data)
}

// agentNamePattern matches agent definition filenames.
var agentNamePattern = regexp.MustCompile(`^.*-(agent|skill)\.md$`)

// IsAgentFile returns true if the filename matches the agent naming convention.
func IsAgentFile(filename string) bool {
	return agentNamePattern.MatchString(filename)
}
