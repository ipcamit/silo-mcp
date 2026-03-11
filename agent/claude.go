package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
)

// ClaudeRunner launches Claude Code inside the container.
type ClaudeRunner struct {
	agentCfg config.AgentConfig
	manager  *container.Manager
}

// NewClaudeRunner creates a new Claude Code runner.
func NewClaudeRunner(agentCfg config.AgentConfig, manager *container.Manager) *ClaudeRunner {
	return &ClaudeRunner{
		agentCfg: agentCfg,
		manager:  manager,
	}
}

// Name returns "claude".
func (c *ClaudeRunner) Name() string { return "claude" }

// Run launches Claude Code with the given task.
func (c *ClaudeRunner) Run(ctx context.Context, task string, workdir string, timeout time.Duration) (*Result, error) {
	if workdir == "" {
		workdir = "/workspace"
	}

	// Build the Claude Code command.
	// -p (print mode): non-interactive, reads prompt from argument
	// --output-format json: structured output
	// --max-turns: limit conversation turns
	// --permission-mode auto: auto-approve all tool usage without prompts.
	//   Note: --dangerously-skip-permissions and --permission-mode bypassPermissions
	//   are blocked when running as root. "auto" works as root and auto-approves
	//   all tools (bash, write, edit, etc.) which is what we need inside a sandbox.
	//   Other modes: dontAsk silently DENIES tools; acceptEdits only approves
	//   file writes but still blocks bash.
	args := []string{"-p", "--output-format", "json", "--max-turns", "50", "--permission-mode", "auto"}

	// Override with config args if present
	if len(c.agentCfg.Args) > 0 {
		args = c.agentCfg.Args
	}

	// Ensure --permission-mode is always set so tools run without interactive
	// approval prompts inside the container. If the user's custom args already
	// include --permission-mode, we respect their choice.
	if !containsFlag(args, "--permission-mode") {
		args = append(args, "--permission-mode", "auto")
	}

	argsStr := strings.Join(args, " ")

	// The task prompt includes instructions for the remote agent
	fullPrompt := buildClaudePrompt(task)

	// Escape the prompt for shell
	escapedPrompt := strings.ReplaceAll(fullPrompt, "'", "'\\''")

	cmd := fmt.Sprintf(
		". /root/.silo-mcp-env 2>/dev/null; cd %s && timeout %d claude %s '%s' 2>&1",
		workdir, int(timeout.Seconds()), argsStr, escapedPrompt)

	start := time.Now()
	result, err := c.manager.Exec(ctx, cmd)
	duration := time.Since(start)

	if err != nil {
		return &Result{
			Summary:  fmt.Sprintf("Claude Code failed to execute: %v", err),
			Output:   "",
			ExitCode: -1,
			Duration: duration.String(),
		}, err
	}

	output := result.Stdout
	if result.Stderr != "" {
		output += "\n--- STDERR ---\n" + result.Stderr
	}

	// Try to parse JSON output from Claude Code
	summary := parseClaudeOutput(output)

	// Truncate if needed
	const maxOutput = 100000
	truncated := false
	if len(output) > maxOutput {
		output = output[:maxOutput] + "\n... (output truncated)"
		truncated = true
	}

	return &Result{
		Summary:   summary,
		Output:    output,
		ExitCode:  result.ExitCode,
		Duration:  duration.String(),
		Truncated: truncated,
	}, nil
}

// buildClaudePrompt wraps the user's task with instructions for the remote agent.
func buildClaudePrompt(task string) string {
	return fmt.Sprintf(`You are working inside a Docker container with FULL ROOT ACCESS.
You are in /workspace which contains the project files.

YOUR TASK:
%s

INSTRUCTIONS:
- You have complete root access. Install any dependencies you need.
- Make whatever changes are necessary to complete the task.
- Run tests if applicable to verify your changes work.
- Do NOT ask questions — work autonomously to completion.
- When done, provide a clear summary of ALL changes you made and why.
- If you encounter errors, debug and fix them yourself.`, task)
}

// parseClaudeOutput tries to extract a meaningful summary from Claude Code's output.
func parseClaudeOutput(output string) string {
	// Claude Code with --output-format json produces JSON output.
	// Try to parse it.
	lines := strings.Split(output, "\n")

	// Look for JSON output
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}

		var parsed struct {
			Result  string `json:"result"`
			Content string `json:"content"`
			Text    string `json:"text"`
		}
		if err := json.Unmarshal([]byte(line), &parsed); err == nil {
			if parsed.Result != "" {
				return parsed.Result
			}
			if parsed.Content != "" {
				return parsed.Content
			}
			if parsed.Text != "" {
				return parsed.Text
			}
		}

		// Try as array of content blocks
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal([]byte(line), &blocks); err == nil && len(blocks) > 0 {
			var texts []string
			for _, b := range blocks {
				if b.Text != "" {
					texts = append(texts, b.Text)
				}
			}
			if len(texts) > 0 {
				return strings.Join(texts, "\n")
			}
		}
	}

	// Fallback: return the last portion of output
	if len(output) > 3000 {
		return "..." + output[len(output)-3000:]
	}
	return output
}

// containsFlag checks if a flag (e.g. "--permission-mode") is present in an args slice.
func containsFlag(args []string, flag string) bool {
	for _, a := range args {
		if a == flag {
			return true
		}
	}
	return false
}
