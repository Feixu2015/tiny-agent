package provider

import (
	"context"

	"tiny-agent/pkg/api"
)

// Provider is the interface for AI model backends.
type Provider interface {
	CreateChatCompletion(ctx context.Context, req api.ChatCompletionRequest) (*api.ChatCompletionResponse, error)
}
