package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/container"
)

// RegisterContainerTools registers container management tools.
func RegisterContainerTools(s ToolAdder, mgr *container.Manager) {
	// container_status
	s.AddTool(
		mcp.NewTool("container_status",
			mcp.WithDescription("Get the current status of the remote container (running, stopped, etc.) and resource usage."),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			status, err := mgr.Status(ctx)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}

			// Try to get resource usage if container is running
			running, _ := mgr.Backend().IsRunning(ctx)
			diskUsage := ""
			memUsage := ""
			if running {
				if r, err := mgr.Exec(ctx, "df -h /workspace | tail -1"); err == nil {
					diskUsage = r.Stdout
				}
				if r, err := mgr.Exec(ctx, "free -h | head -2"); err == nil {
					memUsage = r.Stdout
				}
			}

			output := struct {
				Status    string `json:"status"`
				Running   bool   `json:"running"`
				DiskUsage string `json:"disk_usage,omitempty"`
				Memory    string `json:"memory,omitempty"`
			}{
				Status:    status,
				Running:   running,
				DiskUsage: diskUsage,
				Memory:    memUsage,
			}
			data, _ := json.MarshalIndent(output, "", "  ")
			return mcp.NewToolResultText(string(data)), nil
		},
	)

	// container_restart
	s.AddTool(
		mcp.NewTool("container_restart",
			mcp.WithDescription("Restart the remote container. Useful if it's in a bad state."),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if err := mgr.Restart(ctx); err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}
			return mcp.NewToolResultText("Container restarted successfully."), nil
		},
	)

	// container_stop
	s.AddTool(
		mcp.NewTool("container_stop",
			mcp.WithDescription("Stop and shut down the remote container."),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			if err := mgr.Stop(ctx); err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}
			return mcp.NewToolResultText("Container stopped."), nil
		},
	)
}
