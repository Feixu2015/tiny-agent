package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
)

type Agent struct {
	client           Provider
	model            string
	maxContextTokens int
	messages         []Message
	tools            []ToolDefinition
	toolMap          map[string]func(map[string]interface{}) (string, error)
	estimatedTokens  int
	prompts          PromptConfig
	mcpClients       map[string]*MCPClient
	mcpToolMap       map[string]*MCPClient
}

func NewAgent(client Provider, model string, maxTokens int, prompts PromptConfig, mcpConfig MCPConfig) *Agent {
	a := &Agent{
		client:           client,
		model:            model,
		maxContextTokens: maxTokens,
		messages:         make([]Message, 0),
		toolMap:          make(map[string]func(map[string]interface{}) (string, error)),
		prompts:          prompts,
		mcpClients:       make(map[string]*MCPClient),
		mcpToolMap:       make(map[string]*MCPClient),
	}

	allTools := GetTools()
	for _, t := range allTools {
		a.tools = append(a.tools, t.Definition)
		a.toolMap[t.Definition.Function.Name] = t.Handler
	}

	ctx := context.Background()
	for name, cfg := range mcpConfig.MCPServers {
		mcpClient := NewMCPClient(name, cfg)
		if err := mcpClient.Start(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "[mcp] failed to start server %s: %v\n", name, err)
			continue
		}
		a.mcpClients[name] = mcpClient
		tools, err := mcpClient.ListTools(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "[mcp] failed to list tools from %s: %v\n", name, err)
			continue
		}
		for _, t := range tools {
			prefixed := name + "__" + t.Name
			var params Parameters
			json.Unmarshal(t.InputSchema, &params)
			a.tools = append(a.tools, ToolDefinition{
				Type: "function",
				Function: Function{
					Name:        prefixed,
					Description: t.Description,
					Parameters:  params,
				},
			})
			a.mcpToolMap[prefixed] = mcpClient
			fmt.Fprintf(os.Stderr, "[mcp] registered tool %s from server %s\n", prefixed, name)
		}
	}

	a.messages = append(a.messages, Message{
		Role:    "system",
		Content: a.prompts.SystemPrompt,
	})
	a.estimatedTokens = a.estimateTokens()
	return a
}

func (a *Agent) ClearHistory() {
	if len(a.messages) > 0 {
		a.messages = []Message{a.messages[0]}
	}
	a.estimatedTokens = a.estimateTokens()
}

func (a *Agent) Run(ctx context.Context, userInput string) (string, error) {
	a.messages = append(a.messages, Message{Role: "user", Content: userInput})
	a.estimatedTokens = a.estimateTokens()

	for {
		if err := a.maybeCompress(ctx); err != nil {
			return "", fmt.Errorf("context compression failed: %w", err)
		}

		req := ChatCompletionRequest{
			Model:    a.model,
			Messages: a.messages,
			Tools:    a.tools,
		}

		resp, err := a.client.CreateChatCompletion(ctx, req)
		if err != nil {
			return "", err
		}
		if len(resp.Choices) == 0 {
			return "", errors.New("no choices in API response")
		}

		if resp.Usage.TotalTokens > 0 {
			a.estimatedTokens = resp.Usage.TotalTokens
		} else {
			a.estimatedTokens = a.estimateTokens()
		}

		choice := resp.Choices[0]
		a.messages = append(a.messages, choice.Message)

		if len(choice.Message.ToolCalls) == 0 {
			return choice.Message.Content, nil
		}

		for _, tc := range choice.Message.ToolCalls {
			result := a.executeToolCall(tc)
			a.messages = append(a.messages, Message{
				Role:       "tool",
				Content:    result,
				ToolCallID: tc.ID,
			})
		}
		a.estimatedTokens = a.estimateTokens()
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

func (a *Agent) executeToolCall(tc ToolCall) string {
	args, err := parseToolArguments(tc.Function.Arguments)
	if err != nil {
		return fmt.Sprintf("Error parsing arguments: %v", err)
	}

	// Check MCP tools first (prefixed with server__)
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

func (a *Agent) maybeCompress(ctx context.Context) error {
	threshold := int(float64(a.maxContextTokens) * 0.8)
	if a.estimatedTokens < threshold {
		return nil
	}
	return a.compress(ctx)
}

func (a *Agent) compress(ctx context.Context) error {
	const keepRecent = 8

	if len(a.messages) <= 1+keepRecent {
		return nil
	}

	systemMsg := a.messages[0]
	recentMsgs := make([]Message, keepRecent)
	copy(recentMsgs, a.messages[len(a.messages)-keepRecent:])
	toSummarize := a.messages[1 : len(a.messages)-keepRecent]

	summaryContent := formatMessagesForSummary(toSummarize)

	summaryReq := ChatCompletionRequest{
		Model: a.model,
		Messages: []Message{
			{Role: "system", Content: a.prompts.CompressionPrompt},
			{Role: "user", Content: summaryContent},
		},
	}

	resp, err := a.client.CreateChatCompletion(ctx, summaryReq)
	if err != nil {
		return err
	}
	if len(resp.Choices) == 0 {
		return errors.New("summary response contained no choices")
	}

	summary := resp.Choices[0].Message.Content

	newMessages := make([]Message, 0, 2+len(recentMsgs))
	newMessages = append(newMessages, systemMsg)
	newMessages = append(newMessages, Message{
		Role:    "assistant",
		Content: "[Earlier context summary]: " + summary,
	})
	newMessages = append(newMessages, recentMsgs...)
	a.messages = newMessages
	a.estimatedTokens = a.estimateTokens()

	fmt.Fprintln(os.Stderr, "[context compressed]")
	return nil
}

func (a *Agent) estimateTokens() int {
	total := 0
	for _, m := range a.messages {
		total += len(m.Content) / 4
		for _, tc := range m.ToolCalls {
			total += len(tc.Function.Arguments) / 4
			total += len(tc.Function.Name) / 4
		}
	}
	total += len(a.messages) * 4
	return total
}

func formatMessagesForSummary(msgs []Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(fmt.Sprintf("%s: %s\n", m.Role, m.Content))
		for _, tc := range m.ToolCalls {
			b.WriteString(fmt.Sprintf("tool_call %s(%s)\n", tc.Function.Name, tc.Function.Arguments))
		}
	}
	return b.String()
}
