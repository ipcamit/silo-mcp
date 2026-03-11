package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/container"
)

// RegisterSearchTools registers file_search_glob and file_search_grep tools.
func RegisterSearchTools(s ToolAdder, mgr *container.Manager) {
	// file_search_glob
	s.AddTool(
		mcp.NewTool("file_search_glob",
			mcp.WithDescription(
				"Find files matching a glob pattern inside the remote container. "+
					"Uses 'find' with name matching."),
			mcp.WithString("pattern",
				mcp.Required(),
				mcp.Description("Glob pattern to match files against. Example: '*.go', '*.ts'"),
			),
			mcp.WithString("path",
				mcp.Description("Directory to search in. Default: /workspace"),
			),
			mcp.WithNumber("max_results",
				mcp.Description("Maximum number of results. Default: 100"),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			pattern, err := req.RequireString("pattern")
			if err != nil {
				return mcp.NewToolResultError("pattern is required"), nil
			}

			path := req.GetString("path", "/workspace")
			maxResults := int(req.GetFloat("max_results", 100))

			// Try fd-find first (faster), fall back to find
			cmd := fmt.Sprintf(
				"(fdfind --glob '%s' '%s' 2>/dev/null || find '%s' -name '%s' -type f 2>/dev/null) | head -%d",
				pattern, path, path, pattern, maxResults)

			result, execErr := mgr.Exec(ctx, cmd)
			if execErr != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", execErr)), nil
			}

			return mcp.NewToolResultText(result.Stdout), nil
		},
	)

	// file_search_grep
	s.AddTool(
		mcp.NewTool("file_search_grep",
			mcp.WithDescription(
				"Search file contents by regex pattern inside the remote container. "+
					"Uses ripgrep (rg) if available, falls back to grep."),
			mcp.WithString("pattern",
				mcp.Required(),
				mcp.Description("Regex pattern to search for."),
			),
			mcp.WithString("path",
				mcp.Description("Directory to search in. Default: /workspace"),
			),
			mcp.WithString("include",
				mcp.Description("File glob to include. Example: '*.go'"),
			),
			mcp.WithNumber("max_results",
				mcp.Description("Maximum number of matching lines. Default: 100"),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			pattern, err := req.RequireString("pattern")
			if err != nil {
				return mcp.NewToolResultError("pattern is required"), nil
			}

			path := req.GetString("path", "/workspace")
			include := req.GetString("include", "")
			maxResults := int(req.GetFloat("max_results", 100))

			var cmd string
			if include != "" {
				cmd = fmt.Sprintf(
					"(rg --glob '%s' -n '%s' '%s' 2>/dev/null || grep -rn --include='%s' '%s' '%s' 2>/dev/null) | head -%d",
					include, pattern, path, include, pattern, path, maxResults)
			} else {
				cmd = fmt.Sprintf(
					"(rg -n '%s' '%s' 2>/dev/null || grep -rn '%s' '%s' 2>/dev/null) | head -%d",
					pattern, path, pattern, path, maxResults)
			}

			result, execErr := mgr.Exec(ctx, cmd)
			if execErr != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", execErr)), nil
			}

			output := struct {
				Pattern string `json:"pattern"`
				Matches string `json:"matches"`
			}{
				Pattern: pattern,
				Matches: result.Stdout,
			}
			data, _ := json.MarshalIndent(output, "", "  ")
			return mcp.NewToolResultText(string(data)), nil
		},
	)
}
