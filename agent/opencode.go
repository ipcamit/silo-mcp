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

// OpencodeRunner launches opencode inside the container.
type OpencodeRunner struct {
	agentCfg config.AgentConfig
	manager  *container.Manager
}

// NewOpencodeRunner creates a new opencode runner.
func NewOpencodeRunner(agentCfg config.AgentConfig, manager *container.Manager) *OpencodeRunner {
	return &OpencodeRunner{
		agentCfg: agentCfg,
		manager:  manager,
	}
}

// Name returns "opencode".
func (o *OpencodeRunner) Name() string { return "opencode" }

// Run launches opencode with the given task.
func (o *OpencodeRunner) Run(ctx context.Context, task string, workdir string, timeout time.Duration) (*Result, error) {
	if workdir == "" {
		workdir = "/workspace"
	}

	// Enable permissions for opencode by setting "permission": "allow" in
	// the workspace opencode.json config. This lets opencode run tools
	// (bash, edit, write, etc.) without interactive approval prompts.
	if err := o.enablePermissions(ctx, workdir); err != nil {
		// Non-fatal: log but continue — opencode may still work with defaults
		_ = err
	}
	// Ensure permissions config is restored after the run
	defer o.restoreConfig(ctx, workdir)

	// Build the opencode command.
	// opencode supports non-interactive mode via piped input or CLI flags
	// depending on the version. We'll use a prompt-based approach.
	fullPrompt := buildOpencodePrompt(task)

	// Escape the prompt for shell
	escapedPrompt := strings.ReplaceAll(fullPrompt, "'", "'\\''")

	// Use opencode's -p flag for non-interactive prompt mode
	cmd := fmt.Sprintf(
		". /root/.silo-mcp-env 2>/dev/null; cd %s && timeout %d opencode -p '%s' 2>&1",
		workdir, int(timeout.Seconds()), escapedPrompt)

	start := time.Now()
	result, err := o.manager.Exec(ctx, cmd)
	duration := time.Since(start)

	if err != nil {
		return &Result{
			Summary:  fmt.Sprintf("opencode failed to execute: %v", err),
			Output:   "",
			ExitCode: -1,
			Duration: duration.String(),
		}, err
	}

	output := result.Stdout
	if result.Stderr != "" {
		output += "\n--- STDERR ---\n" + result.Stderr
	}

	// Truncate if needed
	const maxOutput = 100000
	truncated := false
	if len(output) > maxOutput {
		output = output[:maxOutput] + "\n... (output truncated)"
		truncated = true
	}

	return &Result{
		Summary:   parseOpencodeOutput(output),
		Output:    output,
		ExitCode:  result.ExitCode,
		Duration:  duration.String(),
		Truncated: truncated,
	}, nil
}

// buildOpencodePrompt wraps the user's task with instructions.
func buildOpencodePrompt(task string) string {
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

// parseOpencodeOutput tries to extract a summary from opencode output.
func parseOpencodeOutput(output string) string {
	// opencode output format varies by version.
	// Best effort: take the last portion as the summary.
	if len(output) > 3000 {
		return "..." + output[len(output)-3000:]
	}
	return output
}

const (
	opencodeConfigName       = "opencode.json"
	opencodeConfigBackupName = "opencode.json.silo-mcp-backup"
	// opencodeGlobalConfigPath is the global config that may also affect permissions.
	// opencode reads from both ~/.config/opencode/opencode.json and <workdir>/opencode.json.
	opencodeGlobalConfigDir = "/root/.config/opencode"
)

// enablePermissions configures opencode's permission system to allow all tools
// without interactive prompts. opencode uses "permission": "allow" in opencode.json.
//
// We update both the workspace-level config and the global config to ensure
// permissions are allowed regardless of which config opencode reads first.
func (o *OpencodeRunner) enablePermissions(ctx context.Context, workdir string) error {
	// Update workspace-level config
	if err := o.patchOpencodeConfig(ctx, workdir); err != nil {
		return fmt.Errorf("patching workspace opencode config: %w", err)
	}

	// Update global config
	if err := o.patchOpencodeConfig(ctx, opencodeGlobalConfigDir); err != nil {
		return fmt.Errorf("patching global opencode config: %w", err)
	}

	return nil
}

// patchOpencodeConfig reads the opencode.json at the given directory,
// sets "permission": "allow", and writes it back. Backs up the original first.
func (o *OpencodeRunner) patchOpencodeConfig(ctx context.Context, dir string) error {
	configPath := dir + "/" + opencodeConfigName
	backupPath := dir + "/" + opencodeConfigBackupName

	// Backup the original config (if it exists)
	backupCmd := fmt.Sprintf(
		"if [ -f '%s' ]; then cp '%s' '%s'; fi",
		configPath, configPath, backupPath)
	if _, err := o.manager.Exec(ctx, backupCmd); err != nil {
		return fmt.Errorf("backing up opencode config at %s: %w", dir, err)
	}

	// Read existing config or start with empty object
	readCmd := fmt.Sprintf("cat '%s' 2>/dev/null || echo '{}'", configPath)
	readResult, err := o.manager.Exec(ctx, readCmd)
	if err != nil {
		return fmt.Errorf("reading opencode config at %s: %w", dir, err)
	}

	configJSON := strings.TrimSpace(readResult.Stdout)
	if configJSON == "" {
		configJSON = "{}"
	}

	// Parse existing config
	var opencodeConfig map[string]interface{}
	if err := json.Unmarshal([]byte(configJSON), &opencodeConfig); err != nil {
		opencodeConfig = map[string]interface{}{}
	}

	// Set permission to allow all tools
	opencodeConfig["permission"] = "allow"

	// Marshal back
	newConfig, err := json.Marshal(opencodeConfig)
	if err != nil {
		return fmt.Errorf("marshaling opencode config: %w", err)
	}

	// Ensure directory exists and write config
	escaped := strings.ReplaceAll(string(newConfig), "'", "'\\''")
	writeCmd := fmt.Sprintf("mkdir -p '%s' && echo '%s' > '%s'", dir, escaped, configPath)
	if _, err := o.manager.Exec(ctx, writeCmd); err != nil {
		return fmt.Errorf("writing opencode config at %s: %w", dir, err)
	}

	return nil
}

// restoreConfig restores the original opencode.json files from backups
// made before enablePermissions modified them.
func (o *OpencodeRunner) restoreConfig(ctx context.Context, workdir string) {
	for _, dir := range []string{workdir, opencodeGlobalConfigDir} {
		configPath := dir + "/" + opencodeConfigName
		backupPath := dir + "/" + opencodeConfigBackupName
		restoreCmd := fmt.Sprintf(
			"if [ -f '%s' ]; then mv '%s' '%s'; elif [ -f '%s' ]; then rm -f '%s'; fi",
			backupPath, backupPath, configPath, configPath, configPath)
		_, _ = o.manager.Exec(context.Background(), restoreCmd)
	}
}
