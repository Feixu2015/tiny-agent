package tool

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func getString(args map[string]interface{}, key string) string {
	if v, ok := args[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func toolReadFile(args map[string]interface{}) (string, error) {
	path := getString(args, "path")
	if path == "" {
		return "", fmt.Errorf("missing path")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func toolWriteFile(args map[string]interface{}) (string, error) {
	path := getString(args, "path")
	content := getString(args, "content")
	if path == "" {
		return "", fmt.Errorf("missing path")
	}
	dir := filepath.Dir(path)
	if dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", err
		}
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		return "", err
	}
	return fmt.Sprintf("File written successfully: %s", path), nil
}

func toolExecuteCommand(args map[string]interface{}) (string, error) {
	command := getString(args, "command")
	if command == "" {
		return "", fmt.Errorf("missing command")
	}
	cmd := exec.Command("sh", "-c", command)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Sprintf("%s\nError: %v", string(output), err), nil
	}
	return string(output), nil
}

func toolListDirectory(args map[string]interface{}) (string, error) {
	path := getString(args, "path")
	if path == "" {
		path = "."
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return "", err
	}
	var lines []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		lines = append(lines, name)
	}
	return strings.Join(lines, "\n"), nil
}

func toolSearchFiles(args map[string]interface{}) (string, error) {
	path := getString(args, "path")
	pattern := getString(args, "pattern")
	if path == "" || pattern == "" {
		return "", fmt.Errorf("missing path or pattern")
	}

	var matches []string
	err := filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if strings.Contains(string(data), pattern) {
			matches = append(matches, p)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if len(matches) == 0 {
		return "No matches found.", nil
	}
	return strings.Join(matches, "\n"), nil
}
