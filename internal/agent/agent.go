package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"tiny-agent/internal/config"
	"tiny-agent/internal/hooks"
	"tiny-agent/internal/mcp"
	"tiny-agent/internal/provider"
	"tiny-agent/internal/skills"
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

// SessionHooks provides the AI-DLC hook system (PreToolUse, PostToolUse, etc.).
type SessionHooks struct {
	Registry *hooks.Registry
}

type Agent struct {
	provider          provider.Provider
	model             string
	maxContextTokens  int
	messages          []api.Message
	tools             []api.ToolDefinition
	toolMap           map[string]func(map[string]interface{}) (string, error)
	estimatedTokens   int
	prompts           config.PromptConfig
	mcpClients        map[string]*mcp.Client
	mcpToolMap        map[string]*mcp.Client
	statusHooks       *StatusHooks
	hookRegistry      *hooks.Registry
	skillRegistry     *skills.Registry
	currentSkill      string   // active skill override (e.g. "aidlc")
	systemPromptStack []string // stack of system prompt overrides
	toolsSupported    *bool    // nil=unknown, true=supported, false=unsupported (kept for backward compat; code path still references it)
	logger            *log.Logger
	apiCallCount      int
	toolCallCount     int

	// ISSUE-011: decisions persist across context compression so critical
	// architectural decisions made early in the session survive summarization.
	decisions   []string
	decisionsMu sync.RWMutex

	// DESIGN-013: active-namespace stack for hook isolation.
	// [0] = base skill scope, [1:] = deeper skill activations (bottom-to-top).
	activeNS   []string
	activeNSMu sync.RWMutex

	// DESIGN-015: static tool-support capability declared by provider.
	// "proactive" = use provider.Capabilities(); "reactive" = fall back to
	// old sentinel-error path if static declaration was wrong.
	usesTools bool
	// Set to true at runtime if the provider claimed CapTools but the LLM
	// call actually returned ErrUnsupportedTools. Next Run retries w/o tools.
	runtimeToolFail bool
}

func NewAgent(p provider.Provider, model string, maxTokens int, prompts config.PromptConfig, mcpConfig config.MCPConfig, disableTools bool, logger *log.Logger, useExtendedTools bool) *Agent {
	// DESIGN-015: probe static capability.
	caps := p.Capabilities()
	usesTools := !disableTools && (caps&provider.CapTools != 0)

	a := &Agent{
		provider:          p,
		model:             model,
		maxContextTokens:  maxTokens,
		messages:          make([]api.Message, 0),
		toolMap:           make(map[string]func(map[string]interface{}) (string, error)),
		prompts:           prompts,
		mcpClients:        make(map[string]*mcp.Client),
		mcpToolMap:        make(map[string]*mcp.Client),
		hookRegistry:      hooks.NewRegistry(),
		skillRegistry:     skills.NewRegistry(),
		systemPromptStack: make([]string, 0),
		logger:            logger,
		usesTools:         usesTools,
	}

	// ISSUE-010: register the default block-list policy handler.
	hooks.RegisterDefaultPolicy(a.hookRegistry, "TINY_AGENT_TOOLS_UNBLOCK")

	toolSet := tool.GetTools()
	if useExtendedTools {
		toolSet = tool.GetExtendedTools()
	}

	// Only attach local + MCP tools if provider declares tool support.
	// If it doesn't, a.tools stays empty — but we still add MCP servers
	// so the agent can /status query them.
	if usesTools {
		for _, t := range toolSet {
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
			for _, mt := range tools {
				a.tools = append(a.tools, mcp.ConvertMCPTool(name, mt))
				a.mcpToolMap[name+"__"+mt.Name] = mcpClient
				a.logger.Printf("[mcp] registered tool %s__%s from server %s", name, mt.Name, name)
			}
		}
	} else {
		f := false
		a.toolsSupported = &f
		a.logger.Printf("[tools] not attached (provider %s capabilities: %s)", p.Name(), caps)
	}

	a.messages = append(a.messages, api.Message{
		Role:    "system",
		Content: a.prompts.SystemPrompt,
	})
	a.estimatedTokens = estimateTokens(a.messages)

	// DESIGN-013: wire the hook registry to our namespace stack so that scoped
	// hooks (registered via RegisterScoped) fire only when their namespace is
	// on the active stack (Push/Pop).
	a.hookRegistry.SetActiveNSFunc(a.activeNamespaces)

	// 4.6: print startup policy summary so operators know what's blocked.
	if blocked := hooks.BlockedToolCount(); blocked > 0 {
		a.logger.Printf("[policy] startup: %d tools blocked — %v", blocked, hooks.BlockedToolList())
	} else {
		a.logger.Printf("[policy] startup: 0 tools blocked (default is permissive). Use TINY_AGENT_TOOLS_BLOCK=... to enable.")
	}

	// 4.4: register decision auto-extraction hook — parses LLM final
	// content after each Stop event and adds detected decisions.
	a.hookRegistry.RegisterTagged(hooks.Stop, hooks.TagAudit, a.decisionExtractHook)

	return a
}

func (a *Agent) SetStatusHooks(h *StatusHooks) {
	a.statusHooks = h
}

// History returns a copy of the current conversation messages.
func (a *Agent) History() []api.Message {
	out := make([]api.Message, len(a.messages))
	copy(out, a.messages)
	return out
}

func (a *Agent) ClearHistory() {
	if len(a.messages) > 0 {
		a.messages = []api.Message{a.messages[0]}
	}
	a.estimatedTokens = estimateTokens(a.messages)
	a.apiCallCount = 0
	a.toolCallCount = 0
	a.decisionsMu.Lock()
	a.decisions = nil
	a.decisionsMu.Unlock()
}

// AddDecision records a decision the LLM just made. These persist across
// context compression so early architectural decisions survive summarization.
var decisionPatterns = []*regexp.Regexp{
	// English-style commitments: "I'll use SQLite", "Let's use XYZ", "I choose Go"
	regexp.MustCompile(`(?i)(?:i'?ll|I will|I'?d|let'?s)\s+(?:use|choose|go with|go for|pick|select|adopt)\s+([A-Za-z][\w\-+.#]+(?:\s+(?:as|for|with)\s+[\w\-+.#/]+){0,3})`),
	// Direct decision prefix: "Decision: SQLite" / "decided on Postgres"
	regexp.MustCompile(`(?i)(?:decision|decided|deciding|commitment|so i'?ll|choice)\s*[:：—–]?\s*["""]?([^\n"".]{4,80})`),
	// Chinese-style: "我决定用 SQLite", "我会选择 单文件 HTML"
	regexp.MustCompile(`(?:我(?:决定|选择|会|要)|采用|选用|使用|交付)\s*[:：]?\s*([^\n,，.。!！?？]{2,40})`),
	// Stable-choice pattern: "SQLite for storage", "Go for the backend"
	regexp.MustCompile(`(?i)[A-Z][\w\-+.#]+\s+for\s+(?:the\s+)?(?:storage|database|backend|frontend|CLI|output|format|deliverable|framework|language|library|tool)`),
}

// decisionExtractHook is a TagAudit Stop hook that parses the LLM's final
// reply for commitment/decision sentences and auto-registers any found
// via AddDecision (4.4). Only fires when input.Detail is non-empty.
func (a *Agent) decisionExtractHook(ctx context.Context, input hooks.HookInput) (hooks.HookOutput, error) {
	if input.HookType != hooks.Stop || input.Detail == "" {
		return hooks.HookOutput{Allow: true}, nil
	}

	seen := make(map[string]bool)
	for _, re := range decisionPatterns {
		matches := re.FindAllStringSubmatch(input.Detail, -1)
		for _, m := range matches {
			// Prefer capture group 1 when present, else full match.
			raw := m[0]
			if len(m) > 1 && m[1] != "" {
				raw = m[1]
			}
			d := cleanDecision(raw)
			if d == "" || seen[d] {
				continue
			}
			// Skip trivially short / irrelevant matches.
			if len(d) < 4 {
				continue
			}
			a.AddDecision(d)
			seen[d] = true
		}
	}

	return hooks.HookOutput{Allow: true}, nil
}

// cleanDecision normalizes a raw regex match into a human-readable decision string.
func cleanDecision(raw string) string {
	s := strings.TrimSpace(raw)
	// Normalize multiple spaces.
	s = regexp.MustCompile(`\s+`).ReplaceAllString(s, " ")
	// Trim trailing punctuation clutter.
	s = strings.TrimRight(s, "：:，,。.！!？?~")
	if len(s) > 120 {
		s = s[:120]
	}
	return strings.TrimSpace(s)
}

func (a *Agent) AddDecision(text string) {
	if text == "" {
		return
	}
	a.decisionsMu.Lock()
	defer a.decisionsMu.Unlock()
	a.decisions = append(a.decisions, text)
}

// Decisions returns the current decision list (copy) for inspection/UI.
func (a *Agent) Decisions() []string {
	a.decisionsMu.RLock()
	defer a.decisionsMu.RUnlock()
	out := make([]string, len(a.decisions))
	copy(out, a.decisions)
	return out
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

// Skills returns the skill registry for registration/inspection.
func (a *Agent) Skills() *skills.Registry {
	return a.skillRegistry
}

// LoadAgents loads agent definition files from a directory.
func (a *Agent) LoadAgents(dir string) error {
	// Agent loading is delegated to the skills system
	// which can swap system prompts based on the active agent
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("cannot read agents dir: %w", err)
	}
	loaded := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".md")
		path := filepath.Join(dir, entry.Name())
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		// Register a skill for each agent that loads the agent's system prompt
		agentName := name
		agentContent := string(data)
		a.skillRegistry.Register(agentName, agentSkillHandler(agentContent))
		loaded++
	}
	if loaded > 0 {
		a.logger.Printf("[agents] loaded %d agent definitions from %s", loaded, dir)
	}
	return nil
}

func (a *Agent) Run(ctx context.Context, userInput string) (string, error) {
	// Fire UserPromptSubmit hook
	if a.hookRegistry != nil {
		if _, err := a.hookRegistry.FireUserPromptSubmit(ctx, userInput); err != nil {
			a.logger.Printf("[hooks] UserPromptSubmit error: %v", err)
		}
	}

	// Execute SessionStart hook on first use
	if a.hookRegistry != nil && a.apiCallCount == 0 {
		a.hookRegistry.FireSessionStart(ctx, a.genSessionID(), "startup")
	}

	// Check if input is a slash command (skill invocation)
	if a.skillRegistry != nil {
		if parsed := skills.Parse(userInput); parsed != nil {
			agentCtx := a.buildAgentContext()
			output, err := a.skillRegistry.Execute(ctx, *parsed, agentCtx)
			if err != nil {
				return "", fmt.Errorf("skill error: %w", err)
			}

			if output.Handled {
				if output.SystemPromptOverride != "" {
					a.overrideSystemPrompt(output.SystemPromptOverride)
				}
				if output.RunOnce {
					return output.Result, nil
				}
				if output.InjectContext != "" {
					userInput = output.InjectContext
				}
			}
		}
	}

	a.messages = append(a.messages, api.Message{Role: "user", Content: userInput})
	a.estimatedTokens = estimateTokens(a.messages)

	emptyReplyRetries := 0
	for {
		if err := a.maybeCompress(ctx); err != nil {
			return "", fmt.Errorf("context compression failed: %w", err)
		}

		req := api.ChatCompletionRequest{
			Model:    a.model,
			Messages: a.messages,
		}
		if a.usesTools {
			req.Tools = a.tools
		}

		resp, err := a.provider.CreateChatCompletion(ctx, req)
		// DESIGN-015 L3 — runtime fallback: provider said it supports tools
		// but the actual call rejected them. Retry this Round once without tools
		// and flag the provider so subsequent round-trips skip tool attach.
		if err != nil && a.usesTools && len(a.tools) > 0 && errors.Is(err, provider.ErrUnsupportedTools) && !a.runtimeToolFail {
			a.logger.Printf("[tools] provider %s rejected tool call at runtime: %v (disabling tools for this session)", a.provider.Name(), err)
			a.runtimeToolFail = true
			req.Tools = nil
			resp, err = a.provider.CreateChatCompletion(ctx, req)
		}
		if err != nil {
			return "", err
		}
		a.usesTools = a.usesTools && !a.runtimeToolFail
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
		msg := choice.Message

		if resp.Truncated {
			a.logger.Printf("[warn] response truncated mid-stream; content may be incomplete")
		}

		// Fallback: some small/local models emit <tool_call> text instead of
		// native tool_calls. Parse and execute those before treating the
		// content as the final answer.
		if len(msg.ToolCalls) == 0 && a.usesTools && len(a.tools) > 0 {
			if calls, rest, ok := parseTextToolCalls(msg.Content); ok {
				a.logger.Printf("[tools] model emitted text-format <tool_call>, using fallback parser (%d call(s))", len(calls))
				for i := range calls {
					calls[i].Function.Name = a.resolveToolName(calls[i].Function.Name)
					for _, t := range a.tools {
						if t.Function.Name == calls[i].Function.Name {
							normalizeTextCallArgs(&calls[i], t)
							break
						}
					}
				}
				msg.ToolCalls = calls
				msg.Content = rest
			}
		}

		a.messages = append(a.messages, msg)

		if len(msg.ToolCalls) == 0 {
			// An empty final reply (some models stall on long tool histories)
			// would surface as silence. Nudge once by re-asking before giving up.
			if strings.TrimSpace(msg.Content) == "" && emptyReplyRetries < 1 {
				emptyReplyRetries++
				a.logger.Printf("[warn] model returned an empty response, retrying once")
				a.messages = a.messages[:len(a.messages)-1]
				continue
			}
			if strings.TrimSpace(msg.Content) == "" && emptyReplyRetries >= 1 {
				return "", errors.New("model returned an empty response")
			}
			if a.hookRegistry != nil {
				// 4.4: pass LLM final content via Detail so decision extractor
				// (registered as Stop) can parse it.
				a.hookRegistry.Fire(ctx, hooks.HookInput{
					HookType: hooks.Stop,
					Detail:   msg.Content,
				})
			}
			return msg.Content, nil
		}

		for _, tc := range msg.ToolCalls {
			result := a.executeToolCallWithHooks(ctx, tc)
			a.messages = append(a.messages, api.Message{
				Role:       "tool",
				Content:    result,
				ToolCallID: tc.ID,
			})
		}
		a.estimatedTokens = estimateTokens(a.messages)
	}
}

// executeToolCallWithHooks wraps executeToolCall with Pre/Post hook firing.
func (a *Agent) executeToolCallWithHooks(ctx context.Context, tc api.ToolCall) string {
	args, _ := parseToolArguments(tc.Function.Arguments)

	if a.hookRegistry != nil {
		allowed, reason, err := a.hookRegistry.FirePreToolUse(ctx, tc.Function.Name, args)
		if err == nil && !allowed {
			return fmt.Sprintf("BLOCKED by PreToolUse hook: %s", reason)
		}
	}

	result := a.executeToolCall(tc)

	if a.hookRegistry != nil {
		a.hookRegistry.FirePostToolUse(ctx, tc.Function.Name, args, result)
	}

	return result
}

func (a *Agent) overrideSystemPrompt(prompt string) {
	if len(a.messages) > 0 {
		a.messages[0].Content = prompt
	}
	a.currentSkill = "active"
}

func (a *Agent) buildAgentContext() skills.AgentContext {
	msgs := make([]skills.MessageSummary, 0, len(a.messages))
	for _, m := range a.messages {
		msgs = append(msgs, skills.MessageSummary{Role: m.Role, Content: m.Content})
	}
	return skills.AgentContext{
		Model:         a.model,
		Messages:      msgs,
		TurnCount:     a.apiCallCount,
		ToolCallCount: a.toolCallCount,
	}
}

func (a *Agent) genSessionID() string {
	pid := os.Getpid()
	return fmt.Sprintf("ta-session-%d", pid)
}

// PushNamespace adds a namespace to the top of the active stack
// (DESIGN-013). Scoped hooks registered under `ns` will start firing on
// the next Fire() call. Typically invoked by a skill's onActivate callback.
func (a *Agent) PushNamespace(ns string) {
	a.activeNSMu.Lock()
	defer a.activeNSMu.Unlock()
	a.activeNS = append(a.activeNS, ns)
}

// PopNamespace removes the top namespace from the active stack
// (DESIGN-013). Scoped hooks registered under the popped namespace no
// longer fire. Typically invoked by a skill's onDeactivate callback.
func (a *Agent) PopNamespace() {
	a.activeNSMu.Lock()
	defer a.activeNSMu.Unlock()
	if len(a.activeNS) > 0 {
		a.activeNS = a.activeNS[:len(a.activeNS)-1]
	}
}

// activeNamespaces returns the full stack (base first) with the empty
// (global) namespace appended last. Implements the callback expected by
// hooks.Registry.activeNSFunc. Always includes the global namespace so
// the default safety-net hooks fire regardless of active skill.
func (a *Agent) activeNamespaces() []string {
	a.activeNSMu.RLock()
	defer a.activeNSMu.RUnlock()
	result := make([]string, len(a.activeNS)+1)
	copy(result, a.activeNS)
	result[len(result)-1] = "" // always include global at the end
	return result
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
	if a.statusHooks != nil && a.statusHooks.OnToolStart != nil {
		a.statusHooks.OnToolStart(name, args)
	}
}

func (a *Agent) fireToolEnd(name string) {
	if a.statusHooks != nil && a.statusHooks.OnToolEnd != nil {
		a.statusHooks.OnToolEnd(name)
	}
}

// FireSessionEnd fires the SessionEnd hook. Call this when the session is
// about to close so that audit loggers and cleanup handlers can run.
func (a *Agent) FireSessionEnd(ctx context.Context) {
	if a.hookRegistry != nil {
		a.hookRegistry.Fire(ctx, hooks.HookInput{HookType: hooks.SessionEnd, SessionID: a.genSessionID()})
	}
}

// agentSkillHandler creates a skill handler that activates an agent's system prompt.
func agentSkillHandler(agentMarkdown string) skills.Handler {
	return func(ctx context.Context, input skills.Input, agentCtx skills.AgentContext) (skills.Output, error) {
		return skills.Output{
			Handled:              true,
			SystemPromptOverride: agentMarkdown,
			InjectContext:        fmt.Sprintf("Agent persona loaded. Args: %v", input.Args),
		}, nil
	}
}
