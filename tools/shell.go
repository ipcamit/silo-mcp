package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/container"
)

// RegisterShell registers the shell_exec tool.
func RegisterShell(s ToolAdder, mgr *container.Manager) {
	tool := mcp.NewTool("shell_exec",
		mcp.WithDescription(
			"Execute an arbitrary shell command as root inside the remote container. "+
				"Returns stdout, stderr, and exit code. Use for running builds, tests, "+
				"installing packages, or any system command."),
		mcp.WithString("command",
			mcp.Required(),
			mcp.Description("The shell command to execute (runs via bash -c)."),
		),
		mcp.WithString("workdir",
			mcp.Description("Working directory inside the container. Default: /workspace"),
		),
	)

	s.AddTool(tool, func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		command, err := req.RequireString("command")
		if err != nil {
			return mcp.NewToolResultError("command parameter is required"), nil
		}

		workdir := req.GetString("workdir", "/workspace")
		fullCmd := fmt.Sprintf("cd %s && %s", workdir, command)

		result, err := mgr.Exec(ctx, fullCmd)
		if err != nil {
			return mcp.NewToolResultError(fmt.Sprintf("Execution failed: %v", err)), nil
		}

		output := struct {
			Stdout   string `json:"stdout"`
			Stderr   string `json:"stderr"`
			ExitCode int    `json:"exit_code"`
		}{
			Stdout:   result.Stdout,
			Stderr:   result.Stderr,
			ExitCode: result.ExitCode,
		}

		data, _ := json.MarshalIndent(output, "", "  ")
		return mcp.NewToolResultText(string(data)), nil
	})
}
