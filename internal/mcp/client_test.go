package mcp

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"tiny-agent/internal/config"
)

func TestClient_ListDirectory(t *testing.T) {
	ctx := context.Background()
	scriptPath, _ := filepath.Abs("../../test/mock_mcp_server.py")

	cfg := config.MCPServerConfig{
		Command: "python3",
		Args:    []string{scriptPath},
	}

	client := NewClient("mock-fs", cfg)
	if err := client.Start(ctx); err != nil {
		t.Fatalf("failed to start MCP client: %v", err)
	}
	defer client.Close()

	tools, err := client.ListTools(ctx)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(tools) != 1 {
		t.Fatalf("expected 1 tool, got %d", len(tools))
	}
	if tools[0].Name != "list_files" {
		t.Fatalf("expected tool name 'list_files', got %s", tools[0].Name)
	}

	result, err := client.CallTool(ctx, "list_files", map[string]interface{}{"path": "/tmp/my-files"})
	if err != nil {
		t.Fatalf("CallTool failed: %v", err)
	}

	expected := []string{"file1.txt", "file2.txt", "subdir"}
	for _, name := range expected {
		if !strings.Contains(result, name) {
			t.Errorf("expected result to contain %q, got:\n%s", name, result)
		}
	}
}
