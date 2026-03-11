package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/container"
)

// RegisterProcessTools registers process_list and process_kill tools.
func RegisterProcessTools(s ToolAdder, mgr *container.Manager) {
	// process_list
	s.AddTool(
		mcp.NewTool("process_list",
			mcp.WithDescription("List running processes inside the remote container."),
			mcp.WithString("filter",
				mcp.Description("Optional grep filter to narrow results."),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			filter := req.GetString("filter", "")

			var cmd string
			if filter != "" {
				cmd = fmt.Sprintf("ps aux | head -1; ps aux | grep -i '%s' | grep -v grep", filter)
			} else {
				cmd = "ps aux"
			}

			result, err := mgr.Exec(ctx, cmd)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}
			return mcp.NewToolResultText(result.Stdout), nil
		},
	)

	// process_kill
	s.AddTool(
		mcp.NewTool("process_kill",
			mcp.WithDescription("Kill a process inside the remote container by PID or name."),
			mcp.WithString("target",
				mcp.Required(),
				mcp.Description("PID (number) or process name to kill."),
			),
			mcp.WithString("signal",
				mcp.Description("Signal to send. Default: TERM. Examples: KILL, 9, HUP"),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			target, err := req.RequireString("target")
			if err != nil {
				return mcp.NewToolResultError("target is required"), nil
			}

			signal := req.GetString("signal", "TERM")

			// Check if target is a PID (number) or name
			cmd := fmt.Sprintf("kill -%s %s 2>&1 || pkill -%s '%s' 2>&1", signal, target, signal, target)

			result, execErr := mgr.Exec(ctx, cmd)
			if execErr != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", execErr)), nil
			}

			output := struct {
				Target   string `json:"target"`
				Signal   string `json:"signal"`
				Output   string `json:"output"`
				ExitCode int    `json:"exit_code"`
			}{
				Target:   target,
				Signal:   signal,
				Output:   result.Stdout + result.Stderr,
				ExitCode: result.ExitCode,
			}
			data, _ := json.MarshalIndent(output, "", "  ")
			return mcp.NewToolResultText(string(data)), nil
		},
	)
}
