package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	agentPkg "github.com/amitb913/silo-mcp/agent"
	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
	syncPkg "github.com/amitb913/silo-mcp/sync"
)

// DelegateTaskResult is the structured result of a delegated task.
type DelegateTaskResult struct {
	Summary      string   `json:"summary"`
	Diff         string   `json:"diff"`
	FilesChanged []string `json:"files_changed"`
	FilesCreated []string `json:"files_created"`
	FilesDeleted []string `json:"files_deleted"`
	ExitCode     int      `json:"exit_code"`
	AgentLog     string   `json:"agent_log"`
	Duration     string   `json:"duration"`
	Agent        string   `json:"agent"`
}

// RegisterDelegateTask registers the high-level delegate_task tool.
func RegisterDelegateTask(s ToolAdder, cfg *config.Config, mgr *container.Manager) {
	tool := mcp.NewTool("delegate_task",
		mcp.WithDescription(
			"Delegate a coding task to a remote AI agent running in an isolated Docker container. "+
				"The agent gets a copy of your files, works autonomously with full root access "+
				"(installs deps, edits code, runs tests), and returns a diff + summary of all changes. "+
				"Use this for dangerous/experimental work, complex refactors, or tasks requiring "+
				"dependency installation."),
		mcp.WithString("task",
			mcp.Required(),
			mcp.Description("The task description for the remote agent. Be specific about what you want done."),
		),
		mcp.WithString("files",
			mcp.Description(
				"Comma-separated list of files or directories to sync to the remote container. "+
					"Defaults to the current working directory. Example: './src,./tests,./package.json'"),
		),
		mcp.WithString("agent",
			mcp.Description(`Which AI agent to use: "claude" or "opencode". Defaults to config setting.`),
		),
		mcp.WithString("exclude_patterns",
			mcp.Description(
				"Comma-separated glob patterns to exclude from sync. "+
					"Added on top of defaults (.git, node_modules, __pycache__, .venv, vendor, .DS_Store). "+
					"Example: '*.log,dist,build'"),
		),
		mcp.WithNumber("timeout",
			mcp.Description("Maximum time in seconds for the remote agent to run. Default: 600 (10 minutes)."),
		),
	)

	s.AddTool(tool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return handleDelegateTask(ctx, req, cfg, mgr)
	})
}

func handleDelegateTask(ctx context.Context, req mcp.CallToolRequest, cfg *config.Config, mgr *container.Manager) (*mcp.CallToolResult, error) {
	// Parse parameters
	task, err := req.RequireString("task")
	if err != nil {
		return mcp.NewToolResultError("task parameter is required"), nil
	}

	filesStr := req.GetString("files", "")
	agentName := req.GetString("agent", cfg.DefaultAgent)
	excludeStr := req.GetString("exclude_patterns", "")
	timeoutSec := req.GetFloat("timeout", 600)

	// Parse file paths
	var filePaths []string
	if filesStr != "" {
		for _, f := range splitAndTrim(filesStr, ",") {
			if f != "" {
				filePaths = append(filePaths, f)
			}
		}
	} else {
		// Default to current working directory
		cwd, cwdErr := os.Getwd()
		if cwdErr != nil {
			return mcp.NewToolResultError(fmt.Sprintf("getting cwd: %v", cwdErr)), nil
		}
		filePaths = []string{cwd}
	}

	// Parse exclude patterns
	var extraExcludes []string
	if excludeStr != "" {
		extraExcludes = splitAndTrim(excludeStr, ",")
	}

	timeout := time.Duration(timeoutSec) * time.Second

	// Step 1: Ensure container is running
	if err := mgr.EnsureReady(ctx); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Failed to start container: %v", err)), nil
	}

	// Step 2: Inject auth (use the requested agent, not the default)
	agentCfg, ok := cfg.Agents[agentName]
	if !ok {
		return mcp.NewToolResultError(fmt.Sprintf("Unknown agent: %s", agentName)), nil
	}

	auth := container.NewAuthInjector(mgr, agentCfg)
	if err := auth.Inject(ctx); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf(
			"Auth injection failed: %v\nAuth status: %s", err, auth.AuthStatus())), nil
	}

	// Step 3: Sync files to container
	syncer := syncPkg.NewSyncer(mgr, cfg)
	if err := syncer.SyncToContainer(ctx, filePaths, "/workspace", extraExcludes); err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("File sync failed: %v", err)), nil
	}

	// Step 4: Launch remote agent
	runner, err := agentPkg.NewRunner(agentName, cfg, mgr)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Creating agent runner: %v", err)), nil
	}

	agentResult, err := runner.Run(ctx, task, "/workspace", timeout)
	if err != nil {
		// Agent failed but we may still have partial results
		if agentResult == nil {
			return mcp.NewToolResultError(fmt.Sprintf("Agent execution failed: %v", err)), nil
		}
	}

	// Step 5: Collect diff
	diff, diffErr := syncer.GetDiff(ctx, "/workspace")
	if diffErr != nil {
		diff = fmt.Sprintf("(failed to get diff: %v)", diffErr)
	}

	// Step 6: Collect changed files
	added, modified, deleted, _ := syncer.GetChangedFiles(ctx, "/workspace")

	// Build result
	result := DelegateTaskResult{
		Summary:      agentResult.Summary,
		Diff:         diff,
		FilesChanged: modified,
		FilesCreated: added,
		FilesDeleted: deleted,
		ExitCode:     agentResult.ExitCode,
		AgentLog:     agentResult.Output,
		Duration:     agentResult.Duration,
		Agent:        runner.Name(),
	}

	resultJSON, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Marshaling result: %v", err)), nil
	}

	return mcp.NewToolResultText(string(resultJSON)), nil
}

// splitAndTrim splits a string and trims whitespace from each part.
func splitAndTrim(s, sep string) []string {
	var result []string
	for _, part := range splitString(s, sep) {
		trimmed := trimSpace(part)
		if trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func splitString(s, sep string) []string {
	var parts []string
	for {
		idx := indexOf(s, sep)
		if idx < 0 {
			parts = append(parts, s)
			break
		}
		parts = append(parts, s[:idx])
		s = s[idx+len(sep):]
	}
	return parts
}

func indexOf(s, substr string) int {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}

func trimSpace(s string) string {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t' || s[start] == '\n' || s[start] == '\r') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t' || s[end-1] == '\n' || s[end-1] == '\r') {
		end--
	}
	return s[start:end]
}


