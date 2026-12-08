package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/chzyer/readline"

	"tiny-agent/internal/agent"
	"tiny-agent/internal/config"
	"tiny-agent/internal/provider"
	"tiny-agent/internal/shellmode"
	"tiny-agent/internal/skills"
	"tiny-agent/internal/ui"
)

// isLoopbackBaseURL reports whether the base URL points at the local machine.
// Credential-less access is permitted only for loopback gateways (for example a
// local Ollama shim); remote endpoints must present a key.
func isLoopbackBaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch u.Hostname() {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func main() {
	logFile, err := os.OpenFile("tiny-agent.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to open log file: %v\n", err)
		os.Exit(1)
	}
	defer logFile.Close()
	logger := log.New(logFile, "[tiny-agent] ", log.LstdFlags|log.Lmicroseconds)

	// L3: capture SIGINT/SIGTERM to ensure SessionEnd hook always fires.
	_, cancel := context.WithCancel(context.Background())
	defer cancel()
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		cancel()
	}()

	var (
		providerFlag     = flag.String("provider", "openai", "AI provider: openai, openai-compatible, or ollama")
		model            = flag.String("model", "gpt-4o", "Model name")
		maxTokens        = flag.Int("max-tokens", 128000, "Maximum context tokens")
		baseURL          = flag.String("base-url", "", "API base URL")
		promptFile       = flag.String("prompt-file", "", "Path to JSON prompt config file")
		mcpFile          = flag.String("mcp-file", "", "Path to JSON MCP config file")
		noTools          = flag.Bool("no-tools", false, "Disable all tools (built-in and MCP)")
		userPrompt       = flag.String("prompt", "", "User prompt to run once in non-interactive mode")
		workDir          = flag.String("work-dir", "", "Working directory for the agent")
		useExtendedTools = flag.Bool("extended-tools", true, "Use extended tool set (edit_file, glob_files, grep)")
		agentsDir        = flag.String("agents-dir", "", "Path to agent definitions directory")
		resumeSession    = flag.String("resume", "", "Resume a saved session by id (see -list-sessions)")
		listSessions     = flag.Bool("list-sessions", false, "List saved sessions and exit")
	)
	flag.Parse()

	if *workDir != "" {
		info, err := os.Stat(*workDir)
		if err != nil || !info.IsDir() {
			logger.Printf("Invalid work-dir: %s", *workDir)
			fmt.Fprintf(os.Stderr, "Invalid work-dir: %s\n", *workDir)
			os.Exit(1)
		}
		if err := os.Chdir(*workDir); err != nil {
			logger.Printf("Failed to change work-dir: %v", err)
			fmt.Fprintf(os.Stderr, "Failed to change work-dir: %v\n", err)
			os.Exit(1)
		}
		logger.Printf("work-dir=%s", *workDir)
	}

	var p provider.Provider
	switch *providerFlag {
	case "openai":
		apiKey := os.Getenv("OPENAI_API_KEY")
		if apiKey == "" {
			logger.Printf("OPENAI_API_KEY not set")
			fmt.Fprintln(os.Stderr, "OPENAI_API_KEY not set")
			os.Exit(1)
		}
		if *baseURL == "" {
			*baseURL = "https://api.openai.com/v1"
		}
		p = provider.NewOpenAIClient(*baseURL, apiKey)
	case "openai-compatible":
		apiKey := os.Getenv("OPENAI_API_KEY")
		if apiKey == "" {
			apiKey = os.Getenv("API_KEY")
		}
		if *baseURL == "" {
			logger.Printf("base-url is required for openai-compatible provider")
			fmt.Fprintln(os.Stderr, "base-url is required for openai-compatible provider")
			os.Exit(1)
		}
		// Keyless access is allowed only for loopback gateways (e.g. a local
		// Ollama shim). Remote endpoints must present a credential.
		if apiKey == "" && !isLoopbackBaseURL(*baseURL) {
			logger.Printf("OPENAI_API_KEY or API_KEY not set (required for non-loopback base-url)")
			fmt.Fprintln(os.Stderr, "OPENAI_API_KEY or API_KEY not set (required for non-loopback base-url)")
			os.Exit(1)
		}
		p = provider.NewOpenAIClient(*baseURL, apiKey)
	case "ollama":
		if *baseURL == "" {
			*baseURL = "http://localhost:11434"
		}
		p = provider.NewOllamaClient(*baseURL)
	default:
		logger.Printf("Unknown provider: %s", *providerFlag)
		fmt.Fprintf(os.Stderr, "Unknown provider: %s\n", *providerFlag)
		os.Exit(1)
	}
	logger.Printf("provider=%s model=%s baseURL=%s", *providerFlag, *model, *baseURL)

	prompts := config.DefaultPromptConfig()
	if *promptFile != "" {
		loaded, err := config.LoadPromptConfig(*promptFile)
		if err != nil {
			logger.Printf("Failed to load prompt config: %v", err)
			fmt.Fprintf(os.Stderr, "Failed to load prompt config: %v\n", err)
			os.Exit(1)
		}
		prompts = loaded
	}

	mcpConfig := config.MCPConfig{}
	if *mcpFile != "" {
		if _, err := os.Stat(*mcpFile); err == nil {
			loaded, err := config.LoadMCPConfig(*mcpFile)
			if err != nil {
				logger.Printf("Failed to load MCP config: %v", err)
				fmt.Fprintf(os.Stderr, "Failed to load MCP config: %v\n", err)
				os.Exit(1)
			}
			mcpConfig = loaded
		}
	}

	if *listSessions {
		ids, err := agent.ListSessions()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		if len(ids) == 0 {
			fmt.Println("No saved sessions.")
			return
		}
		fmt.Println("Saved sessions:")
		for _, id := range ids {
			fmt.Printf("  %s\n", id)
		}
		return
	}

	ag := agent.NewAgent(p, *model, *maxTokens, prompts, mcpConfig, *noTools, logger, *useExtendedTools)

	// Register AI-DLC workflow skill
	ag.Skills().Register("aidlc", skills.AIDLCWorkflowSkill())
	ag.Skills().RegisterAlias("status", "aidlc")
	ag.Skills().RegisterAlias("doctor", "aidlc")

	// Load agent definitions if provided
	if *agentsDir != "" {
		if err := ag.LoadAgents(*agentsDir); err != nil {
			logger.Printf("Failed to load agents: %v", err)
		}
	}

	// Session persistence: every interactive conversation is auto-saved
	// (after each turn) to ~/.tiny-agent/sessions/<id>.json and can be
	// resumed with -resume <id>.
	sessionID := time.Now().Format("20060102-150405")
	if *resumeSession != "" {
		n, err := ag.LoadSession(*resumeSession)
		if err != nil {
			logger.Printf("Failed to resume session: %v", err)
			fmt.Fprintf(os.Stderr, "Failed to resume session: %v\n", err)
			os.Exit(1)
		}
		sessionID = *resumeSession
		logger.Printf("resumed session %s (%d messages)", sessionID, n)
		fmt.Printf("\033[36mSession resumed: %s (%d messages, %d API calls)\033[0m\n", sessionID, n, ag.APICallCount())
	}

	bar := ui.NewStatusBar(os.Stderr)
	bar.Setup()
	defer bar.Teardown()
	bar.SetModel(*model, *maxTokens)

	ag.SetStatusHooks(&agent.StatusHooks{
		OnToolStart: func(name string, args map[string]any) {
			bar.SetTool(name, args)
			bar.SetCounts(ag.APICallCount(), ag.ToolCallCount())
			bar.Render()
		},
		OnToolEnd: func(name string) {
			bar.SetTool("", nil)
			bar.SetCounts(ag.APICallCount(), ag.ToolCallCount())
			bar.Render()
		},
	})

	// Status bar ticker
	go func() {
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			<-ticker.C
			bar.SetTokens(ag.EstimatedTokens())
			bar.SetToolsSupported(ag.ToolsSupported())
			bar.SetCounts(ag.APICallCount(), ag.ToolCallCount())
			bar.Render()
		}
	}()

	// Non-interactive mode
	if *userPrompt != "" {
		logger.Printf("user prompt: %s", *userPrompt)
		bar.StartTimer()
		resp, err := ag.Run(context.Background(), *userPrompt)
		bar.SetCounts(ag.APICallCount(), ag.ToolCallCount())
		bar.StopTimer()
		if err != nil {
			logger.Printf("agent error: %v", err)
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		logger.Printf("assistant response: %s", resp)
		fmt.Println(resp)
		return
	}

	// Interactive mode with raw terminal input
	modeMgr := shellmode.NewManager()

	fmt.Println("\033[36m╔══════════════════════════════════════════════╗\033[0m")
	fmt.Println("\033[36m║\033[0m  \033[1m\033[36mtiny-agent\033[0m with AI-DLC + Shell mode       \033[36m║\033[0m")
	fmt.Println("\033[36m╠══════════════════════════════════════════════╣\033[0m")
	fmt.Println("\033[36m║\033[0m  AI mode: type normally                      \033[36m║\033[0m")
	fmt.Println("\033[36m║\033[0m  Shell mode: press \033[33m!\033[0m then Enter                \033[36m║\033[0m")
	fmt.Println("\033[36m║\033[0m  (in both modes: \033[33m!\033[0m + Enter toggles)           \033[36m║\033[0m")
	fmt.Println("\033[36m║\033[0m  Commands: /exit, /clear, /help, /aidlc     \033[36m║\033[0m")
	fmt.Println("\033[36m╚══════════════════════════════════════════════╝\033[0m")
	fmt.Println()

	interactiveLoop(ag, modeMgr, bar, logger, &sessionID)

	// Fire session-end hook after loop exits (reached only on EOF, Ctrl+C, Ctrl+D, /exit).
	ag.FireSessionEnd(context.Background())
}

func interactiveLoop(ag *agent.Agent, modeMgr *shellmode.Manager, bar *ui.StatusBar, logger *log.Logger, sessionID *string) {
	// saveSession persists the current conversation so it survives crashes
	// and Ctrl+C, not just a clean /exit. Sessions without any user input are
	// not persisted, so empty runs never overwrite a previous session file.
	saveSession := func() (string, bool) {
		hasUser := false
		for _, m := range ag.History() {
			if m.Role == "user" {
				hasUser = true
				break
			}
		}
		if !hasUser {
			logger.Printf("skip saving session %s: no user input", *sessionID)
			return "", false
		}
		path, err := ag.SaveSession(*sessionID)
		if err != nil {
			logger.Printf("failed to save session: %v", err)
			return "", false
		}
		logger.Printf("session saved: %s", path)
		return path, true
	}

	historyFile := ""
	if home, err := os.UserHomeDir(); err == nil {
		historyFile = filepath.Join(home, ".tiny-agent-history")
	}
	rl, err := readline.NewEx(&readline.Config{
		Prompt:                 modeMgr.Prompt(),
		HistoryFile:            historyFile,
		DisableAutoSaveHistory: true,
		InterruptPrompt:        "^C",
		EOFPrompt:              "exit",
		HistorySearchFold:      true,
		Stdin:                  io.NopCloser(shellmode.NewPasteReader(os.Stdin)),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to init readline: %v\n", err)
		return
	}
	defer rl.Close()
	// Bracketed paste lets the terminal wrap multi-line pastes so they can be
	// captured as a single message instead of submitting one line at a time.
	shellmode.EnableBracketedPaste(os.Stdout)
	defer shellmode.DisableBracketedPaste(os.Stdout)
	// Save on every exit path of the loop (/exit, Ctrl+C, Ctrl+D, errors)
	// and remind the user how to resume this session later.
	defer func() {
		if _, ok := saveSession(); ok {
			fmt.Printf("\033[36mSession saved. Resume with: tiny-agent -resume %s\033[0m\n", *sessionID)
		}
	}()

	for {
		rl.SetPrompt(modeMgr.Prompt())

		line, err := rl.Readline()
		if err == readline.ErrInterrupt || err == io.EOF {
			fmt.Println()
			return
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading input: %v\n", err)
			return
		}

		input := strings.TrimSpace(shellmode.RestorePaste(line))
		if input == "" {
			continue
		}

		// Shift+1 = '!' on empty line — toggle between AI and Shell modes
		if input == "!" {
			newMode := modeMgr.Toggle()
			if newMode == shellmode.ModeShell {
				if modeMgr.FirstShellEnter() {
					fmt.Println("\033[31m⚠ SHELL MODE — NO SANDBOX. Commands run as your user. Press ! again to exit.\033[0m")
					modeMgr.ClearFirstShellEnter()
				} else {
					fmt.Println("\033[31m→ Shell mode\033[0m")
				}
			} else {
				fmt.Println("\033[36m→ AI mode\033[0m")
			}
			continue
		}

		rl.SaveHistory(line)

		// Handle built-in commands in both modes
		switch input {
		case "/exit":
			return
		case "/clear":
			ag.ClearHistory()
			saveSession()
			fmt.Println("History cleared.")
			continue
		case "/save":
			path, ok := saveSession()
			if !ok {
				fmt.Println("Nothing to save: no user input in this session.")
				continue
			}
			fmt.Printf("Session saved: %s (resume with: tiny-agent -resume %s)\n", path, *sessionID)
			continue
		case "/help":
			printHelp(ag)
			continue
		case "/history":
			// Pick a saved session and restore its context to continue it.
			id, workDir, ok := pickSession()
			if ok {
				saveSession() // keep the old session tied to its own directory
				if workDir != "" {
					if cwd, _ := os.Getwd(); cwd != workDir {
						if err := os.Chdir(workDir); err != nil {
							fmt.Fprintf(os.Stderr, "Failed to switch to session directory %s: %v\n", workDir, err)
							continue
						}
						fmt.Printf("\033[36m→ Working directory: %s\033[0m\n", workDir)
					}
				}
				n, err := ag.LoadSession(id)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Failed to load session: %v\n", err)
					continue
				}
				*sessionID = id
				bar.SetCounts(ag.APICallCount(), ag.ToolCallCount())
				bar.Render()
				fmt.Printf("\033[36mSession restored: %s (%d messages, %d API calls)\033[0m\n", id, n, ag.APICallCount())
			}
			continue
		}
		// "/history view [N]" — show messages of the current session
		if fields := strings.Fields(input); len(fields) >= 2 && fields[0] == "/history" && fields[1] == "view" {
			n := 20
			if len(fields) == 3 {
				if parsed, err := strconv.Atoi(fields[2]); err == nil && parsed > 0 {
					n = parsed
				}
			}
			printHistory(ag, n)
			continue
		}

		// If in Shell mode, execute directly
		if modeMgr.Mode() == shellmode.ModeShell {
			output, err := shellmode.ExecuteShell(input)
			fmt.Println(output)
			if err != nil {
				fmt.Fprintf(os.Stderr, "exit code: %v\n", err)
			}
			continue
		}

		// AI mode: run through agent
		logger.Printf("user input: %s", input)
		bar.StartTimer()
		resp, err := ag.Run(context.Background(), input)
		bar.SetCounts(ag.APICallCount(), ag.ToolCallCount())
		bar.StopTimer()
		if err != nil {
			logger.Printf("agent error: %v", err)
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}
		logger.Printf("assistant response: %s", resp)
		fmt.Println(resp)
		saveSession()
	}
}

func printHistory(ag *agent.Agent, limit int) {
	msgs := ag.History()
	if len(msgs) == 0 {
		fmt.Println("No history.")
		return
	}
	start := 0
	if len(msgs) > limit {
		start = len(msgs) - limit
	}
	for i := start; i < len(msgs); i++ {
		m := msgs[i]
		switch {
		case m.Role == "system":
			fmt.Printf("%3d \033[90m[system]\033[0m %s\n", i, truncateLine(m.Content, 100))
		case m.Role == "user":
			fmt.Printf("%3d \033[33m[user]\033[0m %s\n", i, truncateLine(m.Content, 200))
		case m.Role == "assistant" && len(m.ToolCalls) > 0:
			for _, tc := range m.ToolCalls {
				fmt.Printf("%3d \033[36m[tool call]\033[0m %s %s\n", i, tc.Function.Name, truncateLine(string(tc.Function.Arguments), 120))
			}
			if m.Content != "" {
				fmt.Printf("    \033[36m[assistant]\033[0m %s\n", truncateLine(m.Content, 200))
			}
		case m.Role == "assistant":
			fmt.Printf("%3d \033[32m[assistant]\033[0m %s\n", i, truncateLine(m.Content, 200))
		case m.Role == "tool":
			fmt.Printf("%3d \033[35m[tool result]\033[0m %s\n", i, truncateLine(m.Content, 120))
		default:
			fmt.Printf("%3d [%s] %s\n", i, m.Role, truncateLine(m.Content, 120))
		}
	}
	fmt.Printf("(%d/%d messages, ~%d tokens)\n", len(msgs)-start, len(msgs), ag.EstimatedTokens())
}

// pickSession shows an interactive session list and lets the user pick one
// with arrow keys (or j/k) and Enter. Only sessions belonging to the current
// working directory (or one of its subdirectories) are shown; subdirectory
// sessions are marked with their relative path. Returns the selected session
// id and its recorded working directory, or ("", "", false) when cancelled
// or when no matching sessions exist.
func pickSession() (string, string, bool) {
	summaries, err := agent.DescribeSessions()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to list sessions: %v\n", err)
		return "", "", false
	}

	cwd, _ := os.Getwd()
	sep := string(os.PathSeparator)
	// Keep sessions of the current directory and its subdirectories.
	// Sessions with no recorded work_dir (written by older builds) are
	// treated as current-directory sessions.
	visible := summaries[:0:0]
	for _, s := range summaries {
		if s.WorkDir == "" || s.WorkDir == cwd || strings.HasPrefix(s.WorkDir, cwd+sep) {
			visible = append(visible, s)
		}
	}
	if len(visible) == 0 {
		fmt.Println("No saved sessions for this directory.")
		return "", "", false
	}

	const maxShown = 15
	shown := visible
	truncated := false
	if len(shown) > maxShown {
		shown = shown[:maxShown]
		truncated = true
	}

	fd := int(os.Stdin.Fd())
	oldState, err := shellmode.MakeRawVTIME(fd, 2) // 0.2s read timeout
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to set raw mode: %v\n", err)
		return "", "", false
	}
	defer shellmode.Restore(fd, oldState)

	render := func(cursor int) {
		fmt.Print("\033[2K\r\033[36mSelect a session (↑/↓ or j/k, Enter=restore, q/Esc=cancel)\033[0m\r\n")
		for i, s := range shown {
			marker := ""
			if s.WorkDir != "" && s.WorkDir != cwd {
				if rel, err := filepath.Rel(cwd, s.WorkDir); err == nil {
					marker = " \033[33m[" + rel + "]\033[0m"
				}
			}
			line := fmt.Sprintf("  %2d  %s  %s  (%d msgs)%s  %s",
				i+1, s.ID, s.ModifiedAt.Format("2006-01-02 15:04"), s.MessageCount, marker, s.FirstUser)
			line = truncateLine(line, 110)
			if i == cursor {
				fmt.Printf("\033[7m\033[36m%s\033[0m\r\n", line)
			} else {
				fmt.Printf("  %s\r\n", line)
			}
		}
		if truncated {
			fmt.Printf("  ... and %d more\r\n", len(visible)-maxShown)
		}
	}

	listLines := len(shown) + 1
	if truncated {
		listLines++
	}
	clearList := func() { fmt.Printf("\x1b[%dA\x1b[J", listLines) }

	cursor := 0
	render(cursor)
	buf := make([]byte, 16)
	for {
		n, err := os.Stdin.Read(buf)
		if err != nil {
			break
		}
		if n == 0 { // VTIME expired after a lone Escape
			clearList()
			return "", "", false
		}
		action := ""
		b := buf[:n]
		for i := 0; i < len(b); i++ {
			c := b[i]
			switch {
			case c == 'q' || c == 0x03:
				clearList()
				return "", "", false
			case c == '\r':
				clearList()
				return shown[cursor].ID, shown[cursor].WorkDir, true
			case c == 'j':
				action = "down"
			case c == 'k':
				action = "up"
			case c == 0x1b:
				if i+2 < len(b) && b[i+1] == '[' {
					if b[i+2] == 'B' {
						action = "down"
					} else if b[i+2] == 'A' {
						action = "up"
					}
					i += 2
				}
			}
		}
		if action == "down" && cursor < len(shown)-1 {
			cursor++
			fmt.Printf("\x1b[%dA", listLines)
			render(cursor)
		} else if action == "up" && cursor > 0 {
			cursor--
			fmt.Printf("\x1b[%dA", listLines)
			render(cursor)
		}
	}
	clearList()
	return "", "", false
}

// truncateLine collapses whitespace/newlines and truncates s for single-line display.
func truncateLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > max {
		return s[:max] + "…"
	}
	return s
}

func printHelp(ag *agent.Agent) {
	fmt.Println("tiny-agent commands:")
	fmt.Println("  /exit       Exit the CLI")
	fmt.Println("  /clear      Clear conversation history")
	fmt.Println("  /save       Save the current session to disk")
	fmt.Println("  /history    Pick a saved session (↑/↓, Enter) and continue it")
	fmt.Println("  /history view [N]  Show messages of the current session")
	fmt.Println("  /help       Show this help")
	fmt.Println("  /ai         Force switch to AI mode")
	fmt.Println("\nMode toggle:")
	fmt.Println("  ! + Enter   Toggle between AI and Shell modes")
	fmt.Println("             (Shift+1 on US keyboards produces !)")
	fmt.Println("\nIn Shell mode:")
	fmt.Println("  Any input is executed as a shell command")
	fmt.Println("\nIn AI mode:")
	fmt.Println("  Messages are sent to the AI agent which can use tools")
	fmt.Println("  Multi-line text: just paste it — it is sent as one message")
	fmt.Println("\nAvailable skills:")
	if sks := ag.Skills(); sks != nil {
		for _, _ = range sks.List() {
			// just to show we have skills
		}
		fmt.Println("  /aidlc      AI-DLC workflow orchestrator")
		fmt.Println("  /aidlc --status  Check workflow status")
		fmt.Println("  /aidlc --doctor Validate workspace")
	}
}
