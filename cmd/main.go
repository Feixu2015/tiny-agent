package main

import (
	"context"
	"flag"
	"fmt"
	"io"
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
	var (
		providerFlag = flag.String("provider", "openai", "AI provider: openai, openai-compatible, or ollama")
		model        = flag.String("model", "gpt-4o", "Model name")
		maxTokens    = flag.Int("max-tokens", 128000, "Maximum context tokens")
		baseURL      = flag.String("base-url", "", "API base URL")
		promptFile   = flag.String("prompt-file", "", "Path to JSON prompt config file")
		mcpFile      = flag.String("mcp-file", "", "Path to JSON MCP config file")
		noTools      = flag.Bool("no-tools", false, "Disable all tools (built-in and MCP)")
	)
	flag.Parse()

	var p provider.Provider
	switch *providerFlag {
	case "openai":
		apiKey := os.Getenv("OPENAI_API_KEY")
		if apiKey == "" {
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
			fmt.Fprintln(os.Stderr, "API_KEY or OPENAI_API_KEY not set")
			os.Exit(1)
		}
		if *baseURL == "" {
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
		fmt.Fprintf(os.Stderr, "Unknown provider: %s\n", *providerFlag)
		os.Exit(1)
	}

	prompts := config.DefaultPromptConfig()
	if *promptFile != "" {
		loaded, err := config.LoadPromptConfig(*promptFile)
		if err != nil {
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
				fmt.Fprintf(os.Stderr, "Failed to load MCP config: %v\n", err)
				os.Exit(1)
			}
			mcpConfig = loaded
		}
	}

	ag := agent.NewAgent(p, *model, *maxTokens, prompts, mcpConfig, *noTools)

	bar := ui.NewStatusBar(os.Stderr)
	bar.Setup()
	defer bar.Teardown()
	bar.SetModel(*model, *maxTokens)

	ag.SetStatusHooks(&agent.StatusHooks{
		OnToolStart: func(name string, args map[string]any) {
			bar.SetTool(name, args)
			bar.Render()
		},
		OnToolEnd: func(name string) {
			bar.SetTool("", nil)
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
			bar.Render()
		}
	}()

	rl, err := readline.NewEx(&readline.Config{
		Prompt:          "🚀 ",
		HistoryFile:     filepath.Join(os.TempDir(), "tiny-agent-history"),
		InterruptPrompt: "^C",
		EOFPrompt:       "exit",
	})
	if err != nil {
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
		case "exit", "quit":
			return
		case "clear":
			ag.ClearHistory()
			fmt.Println("History cleared.")
			continue
		case "":
			continue
		}

		bar.StartTimer()
		resp, err := ag.Run(context.Background(), input)
		bar.StopTimer()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}
		fmt.Println(resp)
	}
}
