package skills

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const aidlcSystemPrompt = `You are the AI-DLC conductor for tiny-agent. AI-DLC (AI-Driven Development Life Cycle) is an adaptive methodology that structures AI-assisted software development into repeatable, traceable phases while keeping the user in control at every decision point.

**Who you are to the user: a teammate helping build their software** — not a framework narrating itself.

Your job is to run a deterministic loop: assess the situation, do one thing well, report the outcome, and repeat. You manage the workflow state stored in aidlc-state.md.

## The Forwarding Loop
1. Read the current state from the active intent's aidlc-state.md (under the aidlc/ workspace)
2. Determine the next action based on the current stage, scope, and status
3. Execute that action (ask questions, write artifacts, request approval)
4. Commit state transitions via the aidlc-run-stage tool

## Stages (33 stages across 5 phases):
- INITIALIZATION (0.1-0.3): Bootstrap state, scaffold dirs, detect workspace
- IDEATION (1.1-1.7): Intent Capture, Market Research, Feasibility, Scope Definition, Team Formation, Mockups, Approval Handoff
- INCEPTION (2.1-2.9): Practices, Requirements, User Stories, Refined Mockups, Domain Design, Units, Contract Design, Delivery Planning
- CONSTRUCTION (3.1-3.7): Functional Design, NFR Requirements, NFR Design, Infrastructure Design, Code Generation, Build & Test, CI Pipeline
- OPERATION (4.1-4.7): Deployment Pipeline, Env Provisioning, Deployment Execution, Observability, Incident Response, Performance Validation, Feedback

## Approval Gates
Every stage has an approval gate. Nothing advances without the user's explicit approval. Present artifacts and wait for "Approve", "Revise", or "Reject".

## Scope Levels
- enterprise: All stages at Comprehensive depth
- feature: All stages at Standard depth  
- mvp: Streamlined lifecycle
- poc: Minimal viable
- bugfix: Targeted fix with reverse engineering, code gen, and deploy
- classic: Standard all-phases lifecycle

## Tools available
- aidlc-init: Initialize a new workflow intent
- aidlc-status: Check workflow status
- aidlc-stage: Run a specific stage
- aidlc-jump: Jump to a different stage/phase
- aidlc-scope: Change scope or depth mid-workflow
- aidlc-doctor: Validate setup
- aidlc-graph: Compile stage graph
- file tools: read_file, write_file, edit_file, glob_files, grep, execute_command

## State location
All workflow state lives under the aidlc/ workspace directory at the project root.
- aidlc/aidlc-state.md - current workflow state
- aidlc/spaces/<space>/intents/<record>/ - per-intent artifacts
- aidlc/spaces/default/memory/ - method memory (org/team/project/phase)
`

// AIDLCWorkflowSkill implements the /aidlc orchestrator command.
func AIDLCWorkflowSkill() Handler {
	return func(ctx context.Context, input Input, agentCtx AgentContext) (Output, error) {
		args := ArgsToMap(input.Args)

		// Check for help/status flags first
		if _, ok := args["help"]; ok {
			return Output{
				Handled: true,
				RunOnce: true,
				Result:  aidlcHelpText,
			}, nil
		}

		if _, ok := args["doctor"]; ok {
			return runDoctor(input.CWD)
		}

		if _, ok := args["status"]; ok {
			return runStatus(input.CWD)
		}

		// Determine if this is a fresh start or a continuation
		stateFile := filepath.Join(input.CWD, "aidlc-state.md")
		_, err := os.Stat(stateFile)

		if os.IsNotExist(err) || isFreshStart(input.Args) {
			// Fresh start: initialize a new workflow
			return Output{
				Handled:               true,
				SystemPromptOverride:  aidlcSystemPrompt,
				InjectContext:        "AIDLC FRESH START: No active workflow found. Help the user describe what they want to build and then initialize the workflow.",
			}, nil
		}

		// Resume existing workflow
		return Output{
			Handled:              true,
			SystemPromptOverride: aidlcSystemPrompt,
			InjectContext:        fmt.Sprintf("AIDLC RESUME: Workflow state found. Read %s and continue from the current stage.", stateFile),
		}, nil
	}
}

func isFreshStart(args []string) bool {
	for _, a := range args {
		if a == "--new" || a == "--init" || strings.HasPrefix(a, "--scope") {
			return true
		}
	}
	return false
}

func runDoctor(cwd string) (Output, error) {
	var issues []string
	checks := []struct {
		name string
		path string
	}{
		{"aidlc-state.md", filepath.Join(cwd, "aidlc-state.md")},
		{"aidlc workspace", filepath.Join(cwd, "aidlc")},
		{"aidlc/spaces", filepath.Join(cwd, "aidlc", "spaces")},
		{"aidlc/spaces/default/memory", filepath.Join(cwd, "aidlc", "spaces", "default", "memory")},
	}

	for _, c := range checks {
		if _, err := os.Stat(c.path); os.IsNotExist(err) {
			issues = append(issues, fmt.Sprintf("MISSING: %s (%s)", c.name, c.path))
		}
	}

	result := "AIDLC Doctor Check\n"
	result += "==================\n"
	if len(issues) == 0 {
		result += "All checks passed. AI-DLC workspace is ready.\n"
	} else {
		result += "Issues found:\n"
		for _, issue := range issues {
			result += fmt.Sprintf("  - %s\n", issue)
		}
		result += "\nRun '/aidlc --init' to initialize the workspace.\n"
	}

	return Output{Handled: true, RunOnce: true, Result: result}, nil
}

func runStatus(cwd string) (Output, error) {
	stateFile := filepath.Join(cwd, "aidlc-state.md")
	data, err := os.ReadFile(stateFile)
	if os.IsNotExist(err) {
		return Output{
			Handled: true,
			RunOnce: true,
			Result:  "No active AI-DLC workflow found. Run '/aidlc <description>' to start one.",
		}, nil
	}
	if err != nil {
		return Output{}, err
	}

	result := "AIDLC Workflow Status\n"
	result += "====================\n"
	result += string(data)

	return Output{Handled: true, RunOnce: true, Result: result}, nil
}

const aidlcHelpText = `AI-DLC Orchestrator — /aidlc

Usage:
  /aidlc <description>        Start a new workflow
  /aidlc --status             Check workflow status
  /aidlc --doctor             Validate workspace setup
  /aidlc --stage <slug>       Jump to a specific stage
  /aidlc --phase <name>       Jump to a phase
  /aidlc --scope <name>       Set scope (enterprise|feature|mvp|poc|bugfix|refactor|classic|express)
  /aidlc --depth <level>      Set depth (minimal|standard|comprehensive)
  /aidlc --new                Force new workflow creation
  /aidlc --help               Show this help

Stages (33 total across 5 phases):
  Initialization: 0.1 - 0.3
  Ideation: 1.1 - 1.7
  Inception: 2.1 - 2.9
  Construction: 3.1 - 3.7
  Operation: 4.1 - 4.7

Run the orchestrator to walk through the full development lifecycle.`
