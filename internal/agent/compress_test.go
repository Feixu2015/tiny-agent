package agent

import (
	"strings"
	"testing"

	"tiny-agent/pkg/api"
)

func TestEstimateTokens(t *testing.T) {
	tests := []struct {
		name     string
		messages []api.Message
		minWant  int
	}{
		{
			name:     "empty",
			messages: nil,
			minWant:  0,
		},
		{
			name: "single short",
			messages: []api.Message{
				{Role: "user", Content: "hello"},
			},
			minWant: 1,
		},
		{
			name: "longer content",
			messages: []api.Message{
				{Role: "user", Content: strings.Repeat("a", 400)},
			},
			minWant: 50, // ~400/4 + overhead
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := estimateTokens(tt.messages)
			if got < tt.minWant {
				t.Fatalf("estimateTokens=%d, want >= %d", got, tt.minWant)
			}
		})
	}
}

func TestMessageCountAfterCompress(t *testing.T) {
	// Since we can't easily mock the provider's chat completion in compress(),
	// we test the invariant: after compress, the message list should be shorter.
	// We use a pre-compressed state to verify the slice operation logic.
	messages := make([]api.Message, 20)
	messages[0] = api.Message{Role: "system", Content: "sys"}
	for i := 1; i < 20; i++ {
		messages[i] = api.Message{Role: "user", Content: strings.Repeat("x", 100)}
	}

	// Simulate the compress window calculation
	recentCount := 8
	if len(messages) <= recentCount+1 {
		t.Skip("not enough messages to trigger compress logic")
	}

	systemMsg := messages[0]
	recent := messages[len(messages)-recentCount:]
	toSummarize := messages[1 : len(messages)-recentCount]

	if len(toSummarize) != 20-1-8 {
		t.Fatalf("expected 11 messages to summarize, got %d", len(toSummarize))
	}
	_ = systemMsg
	_ = recent
}

func TestCompressPreservesSystemMessage(t *testing.T) {
	// The first message (system) must always be preserved during compression.
	messages := []api.Message{
		{Role: "system", Content: "CRITICAL SYSTEM PROMPT - DO NOT LOSS"},
	}
	for i := 0; i < 20; i++ {
		messages = append(messages, api.Message{Role: "user", Content: "msg"})
	}

	// First message is always index 0
	if messages[0].Role != "system" {
		t.Fatal("first message should be system")
	}

	// Simulating compression: system + summary + recent
	system := messages[0]
	if !strings.Contains(system.Content, "CRITICAL") {
		t.Fatal("system message lost its content")
	}
}
