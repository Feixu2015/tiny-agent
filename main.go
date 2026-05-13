package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/chzyer/readline"
)

func main() {
	var (
		providerFlag = flag.String("provider", "openai", "AI provider: openai or ollama")
		model        = flag.String("model", "gpt-4o", "Model name")
		maxTokens    = flag.Int("max-tokens", 128000, "Maximum context tokens")
		baseURL      = flag.String("base-url", "", "API base URL")
		promptFile   = flag.String("prompt-file", "", "Path to JSON prompt config file")
		mcpFile      = flag.String("mcp-file", "", "Path to JSON MCP config file")
	)
	flag.Parse()

	var provider Provider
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
		provider = NewOpenAIClient(*baseURL, apiKey)
	case "ollama":
		if *baseURL == "" {
			*baseURL = "http://localhost:11434"
		}
		provider = NewOllamaClient(*baseURL)
	default:
		fmt.Fprintf(os.Stderr, "Unknown provider: %s\n", *providerFlag)
		os.Exit(1)
	}

	prompts := DefaultPromptConfig()
	if *promptFile != "" {
		loaded, err := LoadPromptConfig(*promptFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Failed to load prompt config: %v\n", err)
			os.Exit(1)
		}
		prompts = loaded
	}

	mcpConfig := MCPConfig{}
	if *mcpFile != "" {
		if _, err := os.Stat(*mcpFile); err == nil {
			loaded, err := LoadMCPConfig(*mcpFile)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Failed to load MCP config: %v\n", err)
				os.Exit(1)
			}
			mcpConfig = loaded
		}
	}

	agent := NewAgent(provider, *model, *maxTokens, prompts, mcpConfig)

	rl, err := readline.NewEx(&readline.Config{
		Prompt:          "> ",
		HistoryFile:     filepath.Join(os.TempDir(), "tiny-agent-history"),
		InterruptPrompt: "^C",
		EOFPrompt:       "exit",
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error initializing readline: %v\n", err)
		os.Exit(1)
	}
	defer rl.Close()

	fmt.Println("Tiny Agent CLI. Type 'exit' to quit, 'clear' to clear history.")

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

		// Backslash continuation for manual multiline input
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
			agent.ClearHistory()
			fmt.Println("History cleared.")
			continue
		case "":
			continue
		}

		resp, err := agent.Run(context.Background(), input)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			continue
		}
		fmt.Println(resp)
	}
}
