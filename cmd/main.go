package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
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

func main() {
	logFile, err := os.OpenFile("tiny-agent.log", os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0666)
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
		if apiKey == "" {
			apiKey = "dummy" // Allow dummy for local Ollama without auth
		}
		if *baseURL == "" {
			logger.Printf("base-url is required for openai-compatible provider")
			fmt.Fprintln(os.Stderr, "base-url is required for openai-compatible provider")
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

	interactiveLoop(ag, modeMgr, bar, logger)

	// Fire session-end hook after loop exits (reached only on EOF, Ctrl+C, Ctrl+D, /exit).
	ag.FireSessionEnd(context.Background())
}

func interactiveLoop(ag *agent.Agent, modeMgr *shellmode.Manager, bar *ui.StatusBar, logger *log.Logger) {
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
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Failed to init readline: %v\n", err)
		return
	}
	defer rl.Close()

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

		input := strings.TrimSpace(line)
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
			fmt.Println("History cleared.")
			continue
		case "/help":
			printHelp(ag)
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
	}
}

func printHelp(ag *agent.Agent) {
	fmt.Println("tiny-agent commands:")
	fmt.Println("  /exit       Exit the CLI")
	fmt.Println("  /clear      Clear conversation history")
	fmt.Println("  /help       Show this help")
	fmt.Println("  /ai         Force switch to AI mode")
	fmt.Println("\nMode toggle:")
	fmt.Println("  ! + Enter   Toggle between AI and Shell modes")
	fmt.Println("             (Shift+1 on US keyboards produces !)")
	fmt.Println("\nIn Shell mode:")
	fmt.Println("  Any input is executed as a shell command")
	fmt.Println("\nIn AI mode:")
	fmt.Println("  Messages are sent to the AI agent which can use tools")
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
