package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"

	"tiny-agent/internal/config"
	"tiny-agent/internal/mcp"
	"tiny-agent/internal/provider"
	"tiny-agent/internal/tool"
	"tiny-agent/pkg/api"
)

// StatusHooks 是 Agent 执行过程中暴露给外部的生命周期回调。
// 各字段均为可选，nil 表示跳过对应事件。
type StatusHooks struct {
	// OnToolStart 在每个 tool_call 开始执行时触发，args 为已解析的参数。
	OnToolStart func(toolName string, args map[string]any)
	// OnToolEnd 在每个 tool_call 执行完毕后触发，无论成功或失败。
	OnToolEnd func(toolName string)
}

type Agent struct {
	provider         provider.Provider
	model            string
	maxContextTokens int
	messages         []api.Message
	tools            []api.ToolDefinition
	toolMap          map[string]func(map[string]interface{}) (string, error)
	estimatedTokens  int
	prompts          config.PromptConfig
	mcpClients       map[string]*mcp.Client
	mcpToolMap       map[string]*mcp.Client
	hooks            *StatusHooks
	toolsSupported   *bool // nil=unknown, true=supported, false=unsupported
	logger           *log.Logger
	apiCallCount     int // 累计 LLM 对话轮次（每次模型应答 +1，clear 时归零）
	toolCallCount    int // 累计工具调用次数（每次执行工具 +1，clear 时归零）
}

func NewAgent(p provider.Provider, model string, maxTokens int, prompts config.PromptConfig, mcpConfig config.MCPConfig, disableTools bool, logger *log.Logger) *Agent {
	a := &Agent{
		provider:         p,
		model:            model,
		maxContextTokens: maxTokens,
		messages:         make([]api.Message, 0),
		toolMap:          make(map[string]func(map[string]interface{}) (string, error)),
		prompts:          prompts,
		mcpClients:       make(map[string]*mcp.Client),
		mcpToolMap:       make(map[string]*mcp.Client),
		logger:           logger,
	}

	if !disableTools {
		allTools := tool.GetTools()
		for _, t := range allTools {
			a.tools = append(a.tools, t.Definition)
			a.toolMap[t.Definition.Function.Name] = t.Handler
		}

		ctx := context.Background()
		for name, cfg := range mcpConfig.MCPServers {
			mcpClient := mcp.NewClient(name, cfg)
			if err := mcpClient.Start(ctx); err != nil {
				a.logger.Printf("[mcp] failed to start server %s: %v", name, err)
				continue
			}
			a.mcpClients[name] = mcpClient
			tools, err := mcpClient.ListTools(ctx)
			if err != nil {
				a.logger.Printf("[mcp] failed to list tools from %s: %v", name, err)
				continue
			}
			for _, t := range tools {
				a.tools = append(a.tools, mcp.ConvertMCPTool(name, t))
				a.mcpToolMap[name+"__"+t.Name] = mcpClient
				a.logger.Printf("[mcp] registered tool %s__%s from server %s", name, t.Name, name)
			}
		}
	} else {
		f := false
		a.toolsSupported = &f
	}

	a.messages = append(a.messages, api.Message{
		Role:    "system",
		Content: a.prompts.SystemPrompt,
	})
	a.estimatedTokens = estimateTokens(a.messages)
	return a
}

func (a *Agent) SetStatusHooks(h *StatusHooks) {
	a.hooks = h
}

func (a *Agent) ClearHistory() {
	if len(a.messages) > 0 {
		a.messages = []api.Message{a.messages[0]}
	}
	a.estimatedTokens = estimateTokens(a.messages)
	a.apiCallCount = 0
	a.toolCallCount = 0
}

func (a *Agent) EstimatedTokens() int {
	return a.estimatedTokens
}

// APICallCount 返回累计的 LLM 对话轮次。
func (a *Agent) APICallCount() int {
	return a.apiCallCount
}

// ToolCallCount 返回累计的工具调用次数。
func (a *Agent) ToolCallCount() int {
	return a.toolCallCount
}

func (a *Agent) ToolsSupported() *bool {
	return a.toolsSupported
}

func (a *Agent) Run(ctx context.Context, userInput string) (string, error) {
	a.messages = append(a.messages, api.Message{Role: "user", Content: userInput})
	a.estimatedTokens = estimateTokens(a.messages)

	for {
		if err := a.maybeCompress(ctx); err != nil {
			return "", fmt.Errorf("context compression failed: %w", err)
		}

		req := api.ChatCompletionRequest{
			Model:    a.model,
			Messages: a.messages,
			Tools:    a.tools,
		}

		resp, err := a.provider.CreateChatCompletion(ctx, req)
		if err != nil && a.toolsSupported == nil && len(a.tools) > 0 && isToolsUnsupportedError(err) {
			a.logger.Printf("[tools probe failed: %v, retrying without tools]", err)
			// 模型不支持 tools，自动降级为不带 tools 重试
			req.Tools = nil
			resp, err = a.provider.CreateChatCompletion(ctx, req)
			if err == nil {
				f := false
				a.toolsSupported = &f
				a.tools = nil
				a.logger.Println("[tools auto-disabled: model does not support function calling]")
			}
		}
		if err != nil {
			return "", err
		}
		if a.toolsSupported == nil && len(a.tools) > 0 {
			t := true
			a.toolsSupported = &t
			a.logger.Println("[tools supported]")
		}
		if len(resp.Choices) == 0 {
			return "", errors.New("no choices in API response")
		}
		a.apiCallCount++

		if resp.Usage.TotalTokens > 0 {
			a.estimatedTokens = resp.Usage.TotalTokens
		} else {
			a.estimatedTokens = estimateTokens(a.messages)
		}

		choice := resp.Choices[0]
		a.messages = append(a.messages, choice.Message)

		if len(choice.Message.ToolCalls) == 0 {
			return choice.Message.Content, nil
		}

		for _, tc := range choice.Message.ToolCalls {
			result := a.executeToolCall(tc)
			a.messages = append(a.messages, api.Message{
				Role:       "tool",
				Content:    result,
				ToolCallID: tc.ID,
			})
		}
		a.estimatedTokens = estimateTokens(a.messages)
	}
}

func parseToolArguments(raw json.RawMessage) (map[string]interface{}, error) {
	var args map[string]interface{}
	if err := json.Unmarshal(raw, &args); err == nil {
		return args, nil
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		if err := json.Unmarshal([]byte(str), &args); err == nil {
			return args, nil
		}
	}
	return nil, fmt.Errorf("cannot parse arguments: %s", string(raw))
}

func (a *Agent) executeToolCall(tc api.ToolCall) string {
	a.toolCallCount++
	args, err := parseToolArguments(tc.Function.Arguments)
	if err != nil {
		return fmt.Sprintf("Error parsing arguments: %v", err)
	}

	a.fireToolStart(tc.Function.Name, args)
	defer a.fireToolEnd(tc.Function.Name)

	if mcpClient, ok := a.mcpToolMap[tc.Function.Name]; ok {
		parts := strings.SplitN(tc.Function.Name, "__", 2)
		originalName := tc.Function.Name
		if len(parts) == 2 {
			originalName = parts[1]
		}
		result, err := mcpClient.CallTool(context.Background(), originalName, args)
		if err != nil {
			return fmt.Sprintf("Error: %v", err)
		}
		return result
	}

	handler, ok := a.toolMap[tc.Function.Name]
	if !ok {
		return fmt.Sprintf("Unknown tool: %s", tc.Function.Name)
	}
	result, err := handler(args)
	if err != nil {
		return fmt.Sprintf("Error: %v", err)
	}
	return result
}

func (a *Agent) fireToolStart(name string, args map[string]any) {
	if a.hooks != nil && a.hooks.OnToolStart != nil {
		a.hooks.OnToolStart(name, args)
	}
}

func (a *Agent) fireToolEnd(name string) {
	if a.hooks != nil && a.hooks.OnToolEnd != nil {
		a.hooks.OnToolEnd(name)
	}
}

// isToolsUnsupportedError 判断错误是否由模型/网关不支持 tools 导致。
func isToolsUnsupportedError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	// 第三方兼容网关最常见的表现：直接断开连接
	if strings.Contains(s, "unexpected EOF") {
		return true
	}
	// 部分网关返回 400/422
	if strings.Contains(s, "API error 400") || strings.Contains(s, "API error 422") {
		return true
	}
	return false
}
