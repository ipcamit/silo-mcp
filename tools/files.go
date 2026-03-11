package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/container"
)

// RegisterFileTools registers file_read, file_write, file_list tools.
func RegisterFileTools(s ToolAdder, mgr *container.Manager) {
	// file_read
	s.AddTool(
		mcp.NewTool("file_read",
			mcp.WithDescription("Read the contents of a file inside the remote container."),
			mcp.WithString("path",
				mcp.Required(),
				mcp.Description("Absolute path to the file inside the container."),
			),
			mcp.WithNumber("offset",
				mcp.Description("Line number to start reading from (1-indexed). Default: 1"),
			),
			mcp.WithNumber("limit",
				mcp.Description("Maximum number of lines to read. Default: 2000"),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			path, err := req.RequireString("path")
			if err != nil {
				return mcp.NewToolResultError("path is required"), nil
			}

			offset := int(req.GetFloat("offset", 1))
			limit := int(req.GetFloat("limit", 2000))

			cmd := fmt.Sprintf("sed -n '%d,%dp' '%s' 2>&1", offset, offset+limit-1, path)
			result, err := mgr.Exec(ctx, cmd)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}
			if result.ExitCode != 0 {
				return mcp.NewToolResultError(fmt.Sprintf("Error: %s", result.Stderr)), nil
			}
			return mcp.NewToolResultText(result.Stdout), nil
		},
	)

	// file_write
	s.AddTool(
		mcp.NewTool("file_write",
			mcp.WithDescription(
				"Write content to a file inside the remote container. "+
					"Creates the file and parent directories if they don't exist. Overwrites existing content."),
			mcp.WithString("path",
				mcp.Required(),
				mcp.Description("Absolute path to the file inside the container."),
			),
			mcp.WithString("content",
				mcp.Required(),
				mcp.Description("The content to write to the file."),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			path, err := req.RequireString("path")
			if err != nil {
				return mcp.NewToolResultError("path is required"), nil
			}
			content, err := req.RequireString("content")
			if err != nil {
				return mcp.NewToolResultError("content is required"), nil
			}

			// Use heredoc to handle special characters safely
			cmd := fmt.Sprintf("mkdir -p \"$(dirname '%s')\" && cat > '%s' << 'SILO_MCP_EOF'\n%s\nSILO_MCP_EOF", path, path, content)
			result, err := mgr.Exec(ctx, cmd)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}
			if result.ExitCode != 0 {
				return mcp.NewToolResultError(fmt.Sprintf("Error: %s", result.Stderr)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Written %d bytes to %s", len(content), path)), nil
		},
	)

	// file_list
	s.AddTool(
		mcp.NewTool("file_list",
			mcp.WithDescription("List directory contents inside the remote container."),
			mcp.WithString("path",
				mcp.Required(),
				mcp.Description("Absolute path to the directory inside the container."),
			),
			mcp.WithString("flags",
				mcp.Description("Additional flags for ls command. Default: '-la'"),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			path, err := req.RequireString("path")
			if err != nil {
				return mcp.NewToolResultError("path is required"), nil
			}

			flags := req.GetString("flags", "-la")
			cmd := fmt.Sprintf("ls %s '%s' 2>&1", flags, path)
			result, execErr := mgr.Exec(ctx, cmd)
			if execErr != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", execErr)), nil
			}

			output := struct {
				Path     string `json:"path"`
				Contents string `json:"contents"`
				ExitCode int    `json:"exit_code"`
			}{
				Path:     path,
				Contents: result.Stdout,
				ExitCode: result.ExitCode,
			}
			data, _ := json.MarshalIndent(output, "", "  ")
			return mcp.NewToolResultText(string(data)), nil
		},
	)
}
