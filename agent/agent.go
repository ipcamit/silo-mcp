package agent

import (
	"context"
	"fmt"
	"time"

	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
)

// Result holds the outcome of a remote agent execution.
type Result struct {
	Summary   string `json:"summary"`
	Output    string `json:"output"`
	ExitCode  int    `json:"exit_code"`
	Duration  string `json:"duration"`
	Truncated bool   `json:"truncated"`
}

// Runner is the interface for launching an AI agent inside a container.
type Runner interface {
	// Run launches the agent with the given task and waits for completion.
	Run(ctx context.Context, task string, workdir string, timeout time.Duration) (*Result, error)

	// Name returns the agent name.
	Name() string
}

// NewRunner creates an agent runner based on the config.
func NewRunner(agentName string, cfg *config.Config, manager *container.Manager) (Runner, error) {
	agentCfg, ok := cfg.Agents[agentName]
	if !ok {
		return nil, fmt.Errorf("unknown agent: %s (available: claude, opencode)", agentName)
	}

	switch agentName {
	case "claude":
		return NewClaudeRunner(agentCfg, manager), nil
	case "opencode":
		return NewOpencodeRunner(agentCfg, manager), nil
	default:
		// Generic runner — just runs the command
		return NewGenericRunner(agentName, agentCfg, manager), nil
	}
}

// GenericRunner runs any agent by invoking its command inside the container.
type GenericRunner struct {
	name    string
	agentCfg config.AgentConfig
	manager  *container.Manager
}

// NewGenericRunner creates a generic agent runner.
func NewGenericRunner(name string, agentCfg config.AgentConfig, manager *container.Manager) *GenericRunner {
	return &GenericRunner{
		name:     name,
		agentCfg: agentCfg,
		manager:  manager,
	}
}

// Name returns the agent name.
func (g *GenericRunner) Name() string { return g.name }

// Run launches the generic agent.
func (g *GenericRunner) Run(ctx context.Context, task string, workdir string, timeout time.Duration) (*Result, error) {
	if workdir == "" {
		workdir = "/workspace"
	}

	// Build command
	args := ""
	for _, a := range g.agentCfg.Args {
		args += " " + a
	}

	cmd := fmt.Sprintf(
		"cd %s && timeout %d %s%s %q 2>&1",
		workdir, int(timeout.Seconds()), g.agentCfg.Command, args, task)

	start := time.Now()
	result, err := g.manager.Exec(ctx, cmd)
	duration := time.Since(start)

	if err != nil {
		return &Result{
			Summary:  fmt.Sprintf("Agent %s failed to execute: %v", g.name, err),
			Output:   "",
			ExitCode: -1,
			Duration: duration.String(),
		}, err
	}

	output := result.Stdout
	if result.Stderr != "" {
		output += "\n--- STDERR ---\n" + result.Stderr
	}

	// Truncate if too large
	const maxOutput = 100000
	truncated := false
	if len(output) > maxOutput {
		output = output[:maxOutput] + "\n... (output truncated)"
		truncated = true
	}

	return &Result{
		Summary:   extractSummary(output),
		Output:    output,
		ExitCode:  result.ExitCode,
		Duration:  duration.String(),
		Truncated: truncated,
	}, nil
}

// extractSummary tries to pull out a summary from agent output.
// This is a best-effort heuristic.
func extractSummary(output string) string {
	// Take the last 2000 chars as a rough summary
	if len(output) > 2000 {
		return "..." + output[len(output)-2000:]
	}
	return output
}
