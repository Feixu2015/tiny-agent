package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/chzyer/readline"

	"tiny-agent/internal/agent"
	"tiny-agent/internal/config"
	"tiny-agent/internal/provider"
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

	var (
		providerFlag = flag.String("provider", "openai", "AI provider: openai, openai-compatible, or ollama")
		model        = flag.String("model", "gpt-4o", "Model name")
		maxTokens    = flag.Int("max-tokens", 128000, "Maximum context tokens")
		baseURL      = flag.String("base-url", "", "API base URL")
		promptFile   = flag.String("prompt-file", "", "Path to JSON prompt config file")
		mcpFile      = flag.String("mcp-file", "", "Path to JSON MCP config file")
		noTools      = flag.Bool("no-tools", false, "Disable all tools (built-in and MCP)")
		userPrompt   = flag.String("prompt", "", "User prompt to run once in non-interactive mode")
		workDir      = flag.String("work-dir", "", "Working directory for the agent")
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
			logger.Printf("API_KEY or OPENAI_API_KEY not set")
			fmt.Fprintln(os.Stderr, "API_KEY or OPENAI_API_KEY not set")
			os.Exit(1)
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

	ag := agent.NewAgent(p, *model, *maxTokens, prompts, mcpConfig, *noTools, logger)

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

	// Permanent ticker: updates elapsed time every second during agent execution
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

	rl, err := readline.NewEx(&readline.Config{
		Prompt:          "🚀 ",
		HistoryFile:     filepath.Join(os.TempDir(), "tiny-agent-history"),
		InterruptPrompt: "^C",
		EOFPrompt:       "/exit",
	})
	if err != nil {
		logger.Printf("Error initializing readline: %v", err)
		fmt.Fprintf(os.Stderr, "Error initializing readline: %v\n", err)
		os.Exit(1)
	}
	defer rl.Close()

	for {
		line, err := rl.Readline()
		if err == readline.ErrInterrupt {
			continue
		}
		if err == io.EOF {
			return
		}
		if err != nil {
			logger.Printf("Readline error: %v", err)
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}

		input := line

		for strings.HasSuffix(input, "\\") {
			input = strings.TrimSuffix(input, "\\") + "\n"
			rl.SetPrompt("  ")
			next, err := rl.Readline()
			rl.SetPrompt("> ")
			if err != nil {
				break
			}
			input += next
		}

		input = strings.TrimSpace(input)
		switch input {
		case "/exit":
			return
		case "clear":
			ag.ClearHistory()
			fmt.Println("History cleared.")
			continue
		case "":
			continue
		}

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
