package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	var (
		model      = flag.String("model", "gpt-4o", "Model name")
		maxTokens  = flag.Int("max-tokens", 128000, "Maximum context tokens")
		baseURL    = flag.String("base-url", "https://api.openai.com/v1", "API base URL")
		promptFile = flag.String("prompt-file", "", "Path to JSON prompt config file")
	)
	flag.Parse()

	apiKey := os.Getenv("OPENAI_API_KEY")
	if apiKey == "" {
		fmt.Fprintln(os.Stderr, "OPENAI_API_KEY not set")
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

	client := NewOpenAIClient(*baseURL, apiKey)
	agent := NewAgent(client, *model, *maxTokens, prompts)

	reader := bufio.NewReader(os.Stdin)
	fmt.Println("Tiny Agent CLI. Type 'exit' to quit, 'clear' to clear history.")

	for {
		fmt.Print("> ")
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}

		input := line

		// Backslash continuation for manual multiline input
		for strings.HasSuffix(strings.TrimRight(input, "\n"), "\\") {
			input = strings.TrimSuffix(strings.TrimRight(input, "\n"), "\\") + "\n"
			fmt.Print("  ")
			next, err := reader.ReadString('\n')
			if err != nil {
				break
			}
			input += next
		}

		// Detect pasted multiline content: if there's more data immediately
		// available in the buffer, read it all.
		for reader.Buffered() > 0 {
			next, err := reader.ReadString('\n')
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
