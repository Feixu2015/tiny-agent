package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"tiny-agent/pkg/api"
)

// GetExtendedTools returns the full set of tools needed for AI-DLC workflows,
// including the original 5 plus edit_file, glob_files, and grep.
func GetExtendedTools() []Tool {
	tools := GetTools()

	// Add edit_file tool
	tools = append(tools, Tool{
		Definition: api.ToolDefinition{
			Type: "function",
			Function: api.Function{
				Name: "edit_file",
				Description: "Edit a file by replacing exact text. The oldText must match exactly " +
					"(including whitespace). Use this for precise, surgical edits.",
				Parameters: api.Parameters{
					Type: "object",
					Properties: map[string]api.Property{
						"path":       {Type: "string", Description: "Absolute or relative path to the file."},
						"oldText":    {Type: "string", Description: "Exact text to find and replace (must match exactly)."},
						"newText":    {Type: "string", Description: "Replacement text."},
						"replaceAll": {Type: "boolean", Description: "Replace all occurrences. Default false."},
					},
					Required: []string{"path", "oldText", "newText"},
				},
			},
		},
		Handler: toolEditFile,
	})

	// Add glob_files tool
	tools = append(tools, Tool{
		Definition: api.ToolDefinition{
			Type: "function",
			Function: api.Function{
				Name:        "glob_files",
				Description: "Find files matching a glob pattern. Supports ** for recursive matching.",
				Parameters: api.Parameters{
					Type: "object",
					Properties: map[string]api.Property{
						"pattern": {Type: "string", Description: "Glob pattern (e.g. \"**/*.ts\", \"src/*.go\")."},
						"path":    {Type: "string", Description: "Directory to search in. Default current directory."},
					},
					Required: []string{"pattern"},
				},
			},
		},
		Handler: toolGlobFiles,
	})

	// Add grep tool
	tools = append(tools, Tool{
		Definition: api.ToolDefinition{
			Type: "function",
			Function: api.Function{
				Name:        "grep",
				Description: "Search for a regex pattern in files.",
				Parameters: api.Parameters{
					Type: "object",
					Properties: map[string]api.Property{
						"pattern": {Type: "string", Description: "Regex pattern to search for."},
						"path":    {Type: "string", Description: "Directory or file to search. Default current directory."},
						"type":    {Type: "string", Description: "File type filter (e.g. \"ts\", \"go\"). Optional."},
						"output_mode": {Type: "string", Description: "Output mode: \"content\", \"files\", or \"count\". Default \"content\"."},
					},
					Required: []string{"pattern"},
				},
			},
		},
		Handler: toolGrep,
	})

	return tools
}

// edit_file handler
func toolEditFile(args map[string]interface{}) (string, error) {
	path := getString(args, "path")
	oldText := getString(args, "oldText")
	newText := getString(args, "newText")
	replaceAll, _ := args["replaceAll"].(bool)

	if path == "" || oldText == "" {
		return "", fmt.Errorf("missing path or oldText")
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("cannot read file: %w", err)
	}

	content := string(data)
	var occurrences int
	if replaceAll {
		occurrences = strings.Count(content, oldText)
		content = strings.ReplaceAll(content, oldText, newText)
	} else {
		idx := strings.Index(content, oldText)
		if idx == -1 {
			return "", fmt.Errorf("oldText not found in file")
		}
		occurrences = 1
		content = content[:idx] + newText + content[idx+len(oldText):]
	}

	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return "", fmt.Errorf("cannot write file: %w", err)
	}

	return fmt.Sprintf("File edited successfully (%d replacement(s)): %s", occurrences, path), nil
}

// glob_files handler
func toolGlobFiles(args map[string]interface{}) (string, error) {
	pattern := getString(args, "pattern")
	basePath := getString(args, "path")

	if pattern == "" {
		return "", fmt.Errorf("missing pattern")
	}

	if basePath == "" {
		basePath = "."
	}

	var matches []string

	// Simple glob implementation: handle ** prefix for recursive
	isRecursive := strings.HasPrefix(pattern, "**/")
	if isRecursive {
		pattern = pattern[3:]
	}

	err := filepath.WalkDir(basePath, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if d.IsDir() {
			return nil
		}

		// Skip node_modules, .git, etc.
		if strings.Contains(p, "node_modules") || strings.Contains(p, "/.git/") {
			return nil
		}

		matched, err := filepath.Match(pattern, filepath.Base(p))
		if err != nil {
			return nil
		}
		if !matched && isRecursive {
			// Also try matching relative path
			rel, _ := filepath.Rel(basePath, p)
			matched, _ = filepath.Match(pattern, rel)
		}

		if matched {
			matches = append(matches, p)
		}
		return nil
	})

	if err != nil {
		return "", err
	}

	if len(matches) == 0 {
		return "No files found.", nil
	}

	return strings.Join(matches, "\n"), nil
}

// grep handler
func toolGrep(args map[string]interface{}) (string, error) {
	pattern := getString(args, "pattern")
	searchPath := getString(args, "path")
	fileType := getString(args, "type")
	outputMode := getString(args, "output_mode")

	if pattern == "" {
		return "", fmt.Errorf("missing pattern")
	}
	if searchPath == "" {
		searchPath = "."
	}
	if outputMode == "" {
		outputMode = "content"
	}

	rx, err := makeRegex(pattern)
	if err != nil {
		return "", fmt.Errorf("invalid regex: %w", err)
	}

	type match struct {
		file string
		line int
		text string
	}
	var matches []match

	info, err := os.Stat(searchPath)
	if err != nil {
		return "", err
	}

	files := []string{}
	if info.IsDir() {
		filepath.WalkDir(searchPath, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if strings.Contains(p, "node_modules") || strings.Contains(p, "/.git/") {
				return nil
			}
			if fileType != "" && !strings.HasSuffix(p, "."+fileType) {
				return nil
			}
			files = append(files, p)
			return nil
		})
	} else {
		files = append(files, searchPath)
	}

	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if rx.MatchString(line) {
			matches = append(matches, match{file: f, line: i + 1, text: line})
		}
	}
	}

	if len(matches) == 0 {
		return "No matches found.", nil
	}

	var sb strings.Builder
	switch outputMode {
	case "files":
		seen := make(map[string]bool)
		for _, m := range matches {
			if !seen[m.file] {
				seen[m.file] = true
				sb.WriteString(m.file + "\n")
			}
		}
	case "count":
		counts := make(map[string]int)
		for _, m := range matches {
			counts[m.file]++
		}
		for f, c := range counts {
			sb.WriteString(fmt.Sprintf("%s: %d matches\n", f, c))
		}
	default: // content
		for _, m := range matches {
			sb.WriteString(fmt.Sprintf("%s:%d: %s\n", m.file, m.line, m.text))
		}
	}

	return sb.String(), nil
}

type regexWrapper struct {
	pattern string
	re      *regexp.Regexp
}

// makeRegex compiles the pattern. If it's not valid regex, returns a wrapper
// that falls back to literal substring matching.
func makeRegex(pattern string) (*regexWrapper, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		// Fallback to literal: never errors, uses strings.Contains
		return &regexWrapper{pattern: pattern, re: nil}, nil
	}
	return &regexWrapper{pattern: pattern, re: re}, nil
}

func (r *regexWrapper) MatchString(s string) bool {
	if r.re != nil {
		return r.re.MatchString(s)
	}
	return strings.Contains(s, r.pattern)
}
