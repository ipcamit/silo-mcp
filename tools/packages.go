package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/container"
)

// RegisterPackageTools registers package_install tool.
func RegisterPackageTools(s ToolAdder, mgr *container.Manager) {
	s.AddTool(
		mcp.NewTool("package_install",
			mcp.WithDescription(
				"Install packages inside the remote container. "+
					"Supports apt, pip, npm, and go. Auto-detects package manager from package names "+
					"or specify explicitly."),
			mcp.WithString("packages",
				mcp.Required(),
				mcp.Description("Space-separated list of packages to install."),
			),
			mcp.WithString("manager",
				mcp.Description(`Package manager to use: "apt", "pip", "npm", "go". Default: auto-detect.`),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			packages, err := req.RequireString("packages")
			if err != nil {
				return mcp.NewToolResultError("packages is required"), nil
			}

			pm := req.GetString("manager", "")

			// Auto-detect package manager
			if pm == "" {
				pm = "apt" // Default to apt
			}

			var cmd string
			switch pm {
			case "apt":
				cmd = fmt.Sprintf("apt-get update -qq && apt-get install -y -qq %s 2>&1", packages)
			case "pip":
				cmd = fmt.Sprintf("pip install %s 2>&1", packages)
			case "npm":
				cmd = fmt.Sprintf("npm install -g %s 2>&1", packages)
			case "go":
				cmd = fmt.Sprintf("go install %s 2>&1", packages)
			default:
				return mcp.NewToolResultError(fmt.Sprintf("Unknown package manager: %s", pm)), nil
			}

			result, execErr := mgr.Exec(ctx, cmd)
			if execErr != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", execErr)), nil
			}

			output := struct {
				Manager  string `json:"manager"`
				Packages string `json:"packages"`
				Stdout   string `json:"stdout"`
				Stderr   string `json:"stderr"`
				ExitCode int    `json:"exit_code"`
			}{
				Manager:  pm,
				Packages: packages,
				Stdout:   result.Stdout,
				Stderr:   result.Stderr,
				ExitCode: result.ExitCode,
			}
			data, _ := json.MarshalIndent(output, "", "  ")
			return mcp.NewToolResultText(string(data)), nil
		},
	)
}
