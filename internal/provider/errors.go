package provider

import "errors"

// ErrUnsupportedTools is returned by a Provider when the underlying model
// rejected the request because it does not support function calling / tools.
// Agents can use errors.Is to probe-tool support without string matching.
var ErrUnsupportedTools = errors.New("model does not support tool/function calling")

// ErrContextLengthExceeded indicates the request exceeded model context limits.
var ErrContextLengthExceeded = errors.New("context length exceeded")
