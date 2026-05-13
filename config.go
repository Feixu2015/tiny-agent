package main

import (
	"encoding/json"
	"os"
)

type PromptConfig struct {
	SystemPrompt      string `json:"system_prompt"`
	CompressionPrompt string `json:"compression_prompt"`
}

type MCPConfig struct {
	MCPServers map[string]MCPServerConfig `json:"mcpServers"`
}

type MCPServerConfig struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

func DefaultPromptConfig() PromptConfig {
	return PromptConfig{
		SystemPrompt: "You are a helpful coding assistant. You have access to tools that let you read files, write files, execute shell commands, list directories, and search files. " +
			"Use tools when needed to answer user questions or complete tasks. Always think step by step.",
		CompressionPrompt: "Summarize the following conversation concisely. Preserve all decisions, file paths, code changes, and key facts. Output only the summary.",
	}
}

func LoadPromptConfig(path string) (PromptConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return PromptConfig{}, err
	}
	var cfg PromptConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return PromptConfig{}, err
	}
	return cfg, nil
}

func LoadMCPConfig(path string) (MCPConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return MCPConfig{}, err
	}
	var cfg MCPConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return MCPConfig{}, err
	}
	return cfg, nil
}
