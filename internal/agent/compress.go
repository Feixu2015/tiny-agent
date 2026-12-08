package agent

import (
	"context"
	"fmt"
	"strings"
	"time"

	"tiny-agent/pkg/api"
)

const compressTimeout = 60 * time.Second

func (a *Agent) maybeCompress(ctx context.Context) error {
	threshold := int(float64(a.maxContextTokens) * 0.8)
	if a.estimatedTokens < threshold {
		return nil
	}

	// L2: prevent summary request from hanging the agent indefinitely.
	compressCtx, cancel := context.WithTimeout(ctx, compressTimeout)
	defer cancel()
	return a.compress(compressCtx)
}

func (a *Agent) compress(ctx context.Context) error {
	const keepRecent = 8

	if len(a.messages) <= 1+keepRecent {
		return nil
	}

	systemMsg := a.messages[0]
	recentMsgs := make([]api.Message, keepRecent)
	copy(recentMsgs, a.messages[len(a.messages)-keepRecent:])

	// Copy toSummarize to release the old backing array.
	// Without this, the sub-slice keeps the entire old a.messages array alive
	// even after reassignment below, preventing GC of large message histories.
	toSummarize := make([]api.Message, len(a.messages)-1-keepRecent)
	copy(toSummarize, a.messages[1:len(a.messages)-keepRecent])

	summaryContent := formatMessagesForSummary(toSummarize)

	// ISSUE-011 L2: inject decisions list into summary so they survive compaction.
	a.decisionsMu.RLock()
	decisions := make([]string, len(a.decisions))
	copy(decisions, a.decisions)
	a.decisionsMu.RUnlock()
	if len(decisions) > 0 {
		var b strings.Builder
		summaryContent += "\n\nDECISIONS MADE SO FAR — MUST ALL BE RETAINED IN SUMMARY:\n"
		for i, d := range decisions {
			b.Reset()
			b.WriteString(fmt.Sprintf("%d. %s\n", i+1, d))
			summaryContent += b.String()
		}
	}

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

	newMessages := make([]api.Message, 0, 3+len(recentMsgs))
	newMessages = append(newMessages, systemMsg)
	newMessages = append(newMessages, api.Message{
		Role:    "assistant",
		Content: "[Earlier context summary]: " + summary,
	})

	// ISSUE-011 L3: after compression, re-inject decisions as a dedicated
	// system-visible message so they survive even if the summary truncates.
	a.decisionsMu.RLock()
	decisions = make([]string, len(a.decisions))
	copy(decisions, a.decisions)
	a.decisionsMu.RUnlock()
	if len(decisions) > 0 {
		var dB strings.Builder
		dB.WriteString("[Working memory — decisions so far]:\n")
		for i, d := range decisions {
			dB.WriteString(fmt.Sprintf("%d. %s\n", i+1, d))
		}
		newMessages = append(newMessages, api.Message{Role: "user", Content: dB.String()})
	}

	newMessages = append(newMessages, recentMsgs...)
	a.messages = newMessages
	a.estimatedTokens = estimateTokens(a.messages)

	a.logger.Println("[context compressed]")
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
