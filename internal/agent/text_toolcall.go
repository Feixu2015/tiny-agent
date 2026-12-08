package agent

// Fallback parser for models that emit tool calls as plain text instead of
// using the native tool_calls API. Handles the Spark-style format observed
// from small local models:
//
//	<tool_call>execute_command<arg_key>command</arg_key><arg_value>ls</arg_value></tool_call>
//
// and the attribute variant:
//
//	<tool_call name="execute_command"><arg_key>command</arg_key><arg_value>ls</arg_value></tool_call>

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"tiny-agent/pkg/api"
)

var (
	textToolCallBlockRe = regexp.MustCompile(`(?s)<tool_call[^>]*>.*?</tool_call>`)
	textToolCallNameRe  = regexp.MustCompile(`<tool_call[^>]*\bname\s*=\s*"([^"]+)"`)
	textArgPairRe       = regexp.MustCompile(`(?s)<arg_key>\s*(.*?)\s*</arg_key>\s*<arg_value>(.*?)</arg_value>`)
)

// parseTextToolCalls extracts tool calls from model content text.
// Returns the parsed calls and the content with the <tool_call> blocks
// removed. found is false when the content contains no usable tool call.
func parseTextToolCalls(content string) (calls []api.ToolCall, rest string, found bool) {
	blocks := textToolCallBlockRe.FindAllString(content, -1)
	if len(blocks) == 0 {
		return nil, content, false
	}

	for i, block := range blocks {
		tc, ok := parseTextToolCallBlock(block, i)
		if !ok {
			continue
		}
		calls = append(calls, tc)
	}
	if len(calls) == 0 {
		return nil, content, false
	}

	rest = textToolCallBlockRe.ReplaceAllString(content, "")
	rest = strings.TrimLeft(rest, " \t\r\n")
	return calls, rest, true
}

// parseTextToolCallBlock parses a single <tool_call>...</tool_call> block.
func parseTextToolCallBlock(block string, idx int) (api.ToolCall, bool) {
	inner := block
	if j := strings.Index(inner, ">"); j >= 0 {
		inner = inner[j+1:]
	}
	inner = strings.TrimSuffix(inner, "</tool_call>")
	inner = strings.TrimSpace(inner)

	// Tool name: name="..." attribute, or leading text before the first tag
	// or JSON body.
	name := ""
	pairSrc := inner
	if m := textToolCallNameRe.FindStringSubmatch(block); m != nil {
		name = strings.TrimSpace(m[1])
	} else {
		cut := len(inner)
		if j := strings.Index(inner, "<"); j >= 0 && j < cut {
			cut = j
		}
		if j := strings.Index(inner, "{"); j >= 0 && j < cut {
			cut = j
		}
		name = strings.TrimSpace(inner[:cut])
		pairSrc = inner[cut:]
	}
	if name == "" {
		return api.ToolCall{}, false
	}

	var arguments json.RawMessage
	pairs := textArgPairRe.FindAllStringSubmatch(pairSrc, -1)
	if len(pairs) > 0 {
		args := make(map[string]any, len(pairs))
		for _, p := range pairs {
			args[p[1]] = parseArgValue(p[2])
		}
		raw, err := json.Marshal(args)
		if err != nil {
			return api.ToolCall{}, false
		}
		arguments = raw
	} else {
		// No arg_key/arg_value pairs — maybe a raw JSON argument body.
		body := strings.TrimSpace(pairSrc)
		if !strings.HasPrefix(body, "{") {
			body = "{}"
		}
		arguments = json.RawMessage(body)
	}

	return api.ToolCall{
		ID:   fmt.Sprintf("textcall_%d", idx),
		Type: "function",
		Function: api.ToolCallFunction{
			Name:      name,
			Arguments: arguments,
		},
	}, true
}

// parseArgValue converts a raw <arg_value> string to a JSON value when it
// looks like one; otherwise keeps it as a plain string.
func parseArgValue(raw string) any {
	v := strings.TrimSpace(raw)
	if v == "" {
		return ""
	}
	var decoded any
	if err := json.Unmarshal([]byte(v), &decoded); err == nil {
		return decoded
	}
	return v
}

// resolveToolName maps a model-supplied tool name to a registered tool.
// Falls back to a unique prefix match so "execute" resolves to
// "execute_command"; otherwise returns the name unchanged so the normal
// "Unknown tool" feedback path applies.
func (a *Agent) resolveToolName(name string) string {
	for _, t := range a.tools {
		if t.Function.Name == name {
			return name
		}
	}
	prefix := ""
	for _, t := range a.tools {
		if strings.HasPrefix(t.Function.Name, name) {
			if prefix != "" {
				return name // ambiguous prefix — keep original
			}
			prefix = t.Function.Name
		}
	}
	if prefix != "" {
		return prefix
	}
	return name
}

// normalizeTextCallArgs best-effort maps fallback-parsed arguments onto the
// tool's declared parameters. Small models often nest the real payload under
// a generic "args" key as a single-element array, e.g.
// <arg_key>args</arg_key><arg_value>["date"]</arg_value> for a tool whose
// only parameter is "command". If nothing maps, the original arguments are
// kept so the model receives honest error feedback.
func normalizeTextCallArgs(tc *api.ToolCall, toolDef api.ToolDefinition) {
	var args map[string]any
	if err := json.Unmarshal(tc.Function.Arguments, &args); err != nil {
		return
	}
	props := toolDef.Function.Parameters.Properties
	filtered := make(map[string]any, len(args))
	for k, v := range args {
		if _, ok := props[k]; ok {
			filtered[k] = v
		}
	}
	for _, req := range toolDef.Function.Parameters.Required {
		if _, ok := filtered[req]; ok {
			continue
		}
		for _, nestKey := range []string{"args", "arguments", "arg"} {
			if v, ok := args[nestKey]; ok {
				if s := singleString(v); s != "" {
					filtered[req] = s
					break
				}
			}
		}
	}
	if len(filtered) == 0 {
		return
	}
	raw, err := json.Marshal(filtered)
	if err != nil {
		return
	}
	tc.Function.Arguments = raw
}

// singleString unwraps a plain string or a single-element string array.
func singleString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case []any:
		if len(t) == 1 {
			if s, ok := t[0].(string); ok {
				return s
			}
		}
	}
	return ""
}
