package tools

import (
	"context"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
	syncPkg "github.com/amitb913/silo-mcp/sync"
)

// RegisterSyncTools registers sync_files_to_remote, sync_files_from_remote, and get_diff tools.
func RegisterSyncTools(s ToolAdder, cfg *config.Config, mgr *container.Manager) {
	syncer := syncPkg.NewSyncer(mgr, cfg)

	// sync_files_to_remote
	s.AddTool(
		mcp.NewTool("sync_files_to_remote",
			mcp.WithDescription(
				"Copy local files/directories into the remote container's /workspace. "+
					"Creates a git commit so changes can be diffed later."),
			mcp.WithString("paths",
				mcp.Required(),
				mcp.Description("Comma-separated local file/directory paths to sync."),
			),
			mcp.WithString("exclude_patterns",
				mcp.Description("Comma-separated glob patterns to exclude."),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			pathsStr, err := req.RequireString("paths")
			if err != nil {
				return mcp.NewToolResultError("paths is required"), nil
			}

			paths := splitAndTrim(pathsStr, ",")
			excludeStr := req.GetString("exclude_patterns", "")
			var excludes []string
			if excludeStr != "" {
				excludes = splitAndTrim(excludeStr, ",")
			}

			if err := syncer.SyncToContainer(ctx, paths, "/workspace", excludes); err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Sync failed: %v", err)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Synced %d paths to /workspace", len(paths))), nil
		},
	)

	// sync_files_from_remote
	s.AddTool(
		mcp.NewTool("sync_files_from_remote",
			mcp.WithDescription("Copy a file or directory from the remote container to the local filesystem."),
			mcp.WithString("remote_path",
				mcp.Required(),
				mcp.Description("Path inside the container to copy from."),
			),
			mcp.WithString("local_path",
				mcp.Required(),
				mcp.Description("Local destination path."),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			remotePath, err := req.RequireString("remote_path")
			if err != nil {
				return mcp.NewToolResultError("remote_path is required"), nil
			}
			localPath, err := req.RequireString("local_path")
			if err != nil {
				return mcp.NewToolResultError("local_path is required"), nil
			}

			if err := syncer.SyncFromContainer(ctx, remotePath, localPath); err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Sync failed: %v", err)), nil
			}
			return mcp.NewToolResultText(fmt.Sprintf("Copied %s to %s", remotePath, localPath)), nil
		},
	)

	// get_diff
	s.AddTool(
		mcp.NewTool("get_diff",
			mcp.WithDescription(
				"Get a git diff of all changes made in the remote container's /workspace "+
					"since the last file sync. Useful for reviewing what a remote agent changed."),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			diff, err := syncer.GetDiff(ctx, "/workspace")
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}
			if diff == "" {
				return mcp.NewToolResultText("No changes detected."), nil
			}
			return mcp.NewToolResultText(diff), nil
		},
	)
}
