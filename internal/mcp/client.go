package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"tiny-agent/internal/config"
	"tiny-agent/pkg/api"
)

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type Client struct {
	name    string
	cfg     config.MCPServerConfig
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	scanner *bufio.Scanner
	nextID  int
	mu      sync.Mutex
	pending map[int]chan json.RawMessage

	// L1: cancel + done for readLoop lifecycle.
	cancel context.CancelFunc
	done   chan struct{}
}

type jsonRPCMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int            `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func NewClient(name string, cfg config.MCPServerConfig) *Client {
	return &Client{
		name:    name,
		cfg:     cfg,
		nextID:  1,
		pending: make(map[int]chan json.RawMessage),
		done:    make(chan struct{}),
	}
}

func (c *Client) Start(ctx context.Context) error {
	// L1: derive a cancellable sub-context so we can stop readLoop on Close().
	mcpCtx, cancel := context.WithCancel(ctx)
	c.cancel = cancel

	c.cmd = exec.CommandContext(mcpCtx, c.cfg.Command, c.cfg.Args...)
	c.cmd.Env = os.Environ()
	for k, v := range c.cfg.Env {
		c.cmd.Env = append(c.cmd.Env, fmt.Sprintf("%s=%s", k, v))
	}

	stdin, err := c.cmd.StdinPipe()
	if err != nil {
		cancel()
		return err
	}
	stdout, err := c.cmd.StdoutPipe()
	if err != nil {
		cancel()
		return err
	}
	c.stdin = stdin
	c.scanner = bufio.NewScanner(stdout)

	if err := c.cmd.Start(); err != nil {
		cancel()
		return err
	}

	go c.readLoop(mcpCtx)

	initCtx, cancelInit := context.WithTimeout(mcpCtx, 30*time.Second)
	defer cancelInit()
	_, err = c.request(initCtx, "initialize", map[string]interface{}{
		"protocolVersion": "2024-11-05",
		"capabilities":    map[string]interface{}{},
		"clientInfo": map[string]interface{}{
			"name":    "tiny-agent",
			"version": "0.0.1",
		},
	})
	if err != nil {
		c.Close()
		return fmt.Errorf("mcp initialize failed: %w", err)
	}

	return nil
}

func (c *Client) readLoop(ctx context.Context) {
	defer close(c.done)
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		if !c.scanner.Scan() {
			return
		}
		line := c.scanner.Bytes()
		var msg jsonRPCMessage
		if err := json.Unmarshal(line, &msg); err != nil {
			continue
		}
		if msg.ID != nil {
			c.mu.Lock()
			ch, ok := c.pending[*msg.ID]
			delete(c.pending, *msg.ID)
			c.mu.Unlock()
			if ok {
				if msg.Error != nil {
					ch <- json.RawMessage(fmt.Sprintf(`{"_mcp_error":"%s"}`, msg.Error.Message))
				} else {
					ch <- msg.Result
				}
				close(ch)
			}
		}
	}
}

func (c *Client) request(ctx context.Context, method string, params interface{}) (json.RawMessage, error) {
	c.mu.Lock()
	id := c.nextID
	c.nextID++
	ch := make(chan json.RawMessage, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	req := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	}
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	data = append(data, '\n')

	if _, err := c.stdin.Write(data); err != nil {
		return nil, err
	}

	select {
	case resp := <-ch:
		return resp, nil
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	resp, err := c.request(ctx, "tools/list", nil)
	if err != nil {
		return nil, err
	}
	var result struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, err
	}
	return result.Tools, nil
}

func (c *Client) CallTool(ctx context.Context, name string, args map[string]interface{}) (string, error) {
	resp, err := c.request(ctx, "tools/call", map[string]interface{}{
		"name":      name,
		"arguments": args,
	})
	if err != nil {
		return "", err
	}

	var checkErr struct {
		MCPErr string `json:"_mcp_error"`
	}
	json.Unmarshal(resp, &checkErr)
	if checkErr.MCPErr != "" {
		return "", fmt.Errorf("MCP error: %s", checkErr.MCPErr)
	}

	var result struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return "", err
	}
	if result.IsError {
		return "", fmt.Errorf("tool returned error: %s", string(resp))
	}
	if len(result.Content) > 0 && result.Content[0].Type == "text" {
		return result.Content[0].Text, nil
	}
	return string(resp), nil
}

func (c *Client) Close() error {
	// L1/L3: signal readLoop to stop, then wait for it to exit.
	if c.cancel != nil {
		c.cancel()
	}
	if c.stdin != nil {
		c.stdin.Close()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		c.cmd.Process.Kill()
	}

	// L3: wait for readLoop goroutine to exit (bounded by 2s).
	if c.done != nil {
		select {
		case <-c.done:
		case <-time.After(2 * time.Second):
		// readLoop didn't exit in time — scanner is likely blocked on
		// a read from a hung subprocess. The cmd.Process.Kill() above
		// will eventually unblock the pipe. Log and proceed.
		}
	}

	// Fail any pending requests so request() returns promptly.
	c.mu.Lock()
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()

	return nil
}

// ConvertMCPTool converts an MCP tool to an OpenAI-compatible ToolDefinition.
func ConvertMCPTool(server string, t Tool) api.ToolDefinition {
	var params api.Parameters
	json.Unmarshal(t.InputSchema, &params)
	return api.ToolDefinition{
		Type: "function",
		Function: api.Function{
			Name:        server + "__" + t.Name,
			Description: t.Description,
			Parameters:  params,
		},
	}
}
