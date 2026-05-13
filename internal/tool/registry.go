package tool

import "tiny-agent/pkg/api"

type Tool struct {
	Definition api.ToolDefinition
	Handler    func(args map[string]interface{}) (string, error)
}

func GetTools() []Tool {
	return []Tool{
		{
			Definition: api.ToolDefinition{
				Type: "function",
				Function: api.Function{
					Name:        "read_file",
					Description: "Read the contents of a file at the given path.",
					Parameters: api.Parameters{
						Type: "object",
						Properties: map[string]api.Property{
							"path": {Type: "string", Description: "Absolute or relative path to the file."},
						},
						Required: []string{"path"},
					},
				},
			},
			Handler: toolReadFile,
		},
		{
			Definition: api.ToolDefinition{
				Type: "function",
				Function: api.Function{
					Name:        "write_file",
					Description: "Write content to a file. Creates parent directories if needed.",
					Parameters: api.Parameters{
						Type: "object",
						Properties: map[string]api.Property{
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
			Definition: api.ToolDefinition{
				Type: "function",
				Function: api.Function{
					Name:        "execute_command",
					Description: "Execute a shell command and return stdout and stderr.",
					Parameters: api.Parameters{
						Type: "object",
						Properties: map[string]api.Property{
							"command": {Type: "string", Description: "Shell command to execute."},
						},
						Required: []string{"command"},
					},
				},
			},
			Handler: toolExecuteCommand,
		},
		{
			Definition: api.ToolDefinition{
				Type: "function",
				Function: api.Function{
					Name:        "list_directory",
					Description: "List files and directories at the given path.",
					Parameters: api.Parameters{
						Type: "object",
						Properties: map[string]api.Property{
							"path": {Type: "string", Description: "Directory path. Defaults to current directory."},
						},
						Required: []string{},
					},
				},
			},
			Handler: toolListDirectory,
		},
		{
			Definition: api.ToolDefinition{
				Type: "function",
				Function: api.Function{
					Name:        "search_files",
					Description: "Search for files containing a text pattern under a directory.",
					Parameters: api.Parameters{
						Type: "object",
						Properties: map[string]api.Property{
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
