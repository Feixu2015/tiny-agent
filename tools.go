package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type Tool struct {
	Definition ToolDefinition
	Handler    func(args map[string]interface{}) (string, error)
}

func GetTools() []Tool {
	return []Tool{
		{
			Definition: ToolDefinition{
				Type: "function",
				Function: Function{
					Name:        "read_file",
					Description: "Read the contents of a file at the given path.",
					Parameters: Parameters{
						Type: "object",
						Properties: map[string]Property{
							"path": {Type: "string", Description: "Absolute or relative path to the file."},
						},
						Required: []string{"path"},
					},
				},
			},
			Handler: toolReadFile,
		},
		{
			Definition: ToolDefinition{
				Type: "function",
				Function: Function{
					Name:        "write_file",
					Description: "Write content to a file. Creates parent directories if needed.",
					Parameters: Parameters{
						Type: "object",
						Properties: map[string]Property{
							"path":    {Type: "string", Description: "Absolute or relative path to the file."},
							"content": {Type: "string", Description: "Content to write."},
						},
						Required: []string{"path", "content"},
					},
				},
			},
			Handler: toolWriteFile,
		},
		{
			Definition: ToolDefinition{
				Type: "function",
				Function: Function{
					Name:        "execute_command",
					Description: "Execute a shell command and return stdout and stderr.",
					Parameters: Parameters{
						Type: "object",
						Properties: map[string]Property{
							"command": {Type: "string", Description: "Shell command to execute."},
						},
						Required: []string{"command"},
					},
				},
			},
			Handler: toolExecuteCommand,
		},
		{
			Definition: ToolDefinition{
				Type: "function",
				Function: Function{
					Name:        "list_directory",
					Description: "List files and directories at the given path.",
					Parameters: Parameters{
						Type: "object",
						Properties: map[string]Property{
							"path": {Type: "string", Description: "Directory path. Defaults to current directory."},
						},
						Required: []string{},
					},
				},
			},
			Handler: toolListDirectory,
		},
		{
			Definition: ToolDefinition{
				Type: "function",
				Function: Function{
					Name:        "search_files",
					Description: "Search for files containing a text pattern under a directory.",
					Parameters: Parameters{
						Type: "object",
						Properties: map[string]Property{
							"path":    {Type: "string", Description: "Directory to search in."},
							"pattern": {Type: "string", Description: "Text pattern to search for."},
						},
						Required: []string{"path", "pattern"},
					},
				},
			},
			Handler: toolSearchFiles,
		},
	}
}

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
