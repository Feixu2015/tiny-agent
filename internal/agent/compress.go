package agent

import (
	"context"
	"fmt"
	"os"
	"strings"

	"tiny-agent/pkg/api"
)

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
	recentMsgs := make([]api.Message, keepRecent)
	copy(recentMsgs, a.messages[len(a.messages)-keepRecent:])
	toSummarize := a.messages[1 : len(a.messages)-keepRecent]

	summaryContent := formatMessagesForSummary(toSummarize)

	summaryReq := api.ChatCompletionRequest{
		Model: a.model,
		Messages: []api.Message{
			{Role: "system", Content: a.prompts.CompressionPrompt},
			{Role: "user", Content: summaryContent},
		},
	}

	resp, err := a.provider.CreateChatCompletion(ctx, summaryReq)
	if err != nil {
		return err
	}
	if len(resp.Choices) == 0 {
		return fmt.Errorf("summary response contained no choices")
	}

	summary := resp.Choices[0].Message.Content

	newMessages := make([]api.Message, 0, 2+len(recentMsgs))
	newMessages = append(newMessages, systemMsg)
	newMessages = append(newMessages, api.Message{
		Role:    "assistant",
		Content: "[Earlier context summary]: " + summary,
	})
	newMessages = append(newMessages, recentMsgs...)
	a.messages = newMessages
	a.estimatedTokens = estimateTokens(a.messages)

	fmt.Fprintln(os.Stderr, "[context compressed]")
	return nil
}

func formatMessagesForSummary(msgs []api.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(fmt.Sprintf("%s: %s\n", m.Role, m.Content))
		for _, tc := range m.ToolCalls {
			b.WriteString(fmt.Sprintf("tool_call %s(%s)\n", tc.Function.Name, string(tc.Function.Arguments)))
		}
	}
	return b.String()
}
