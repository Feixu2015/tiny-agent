package main

import (
	"context"
)

// Provider is the interface for AI model backends.
type Provider interface {
	CreateChatCompletion(ctx context.Context, req ChatCompletionRequest) (*ChatCompletionResponse, error)
}
