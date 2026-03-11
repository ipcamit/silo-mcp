package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/mark3labs/mcp-go/mcp"

	agentPkg "github.com/amitb913/silo-mcp/agent"
	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
)

// RegisterAgentTools registers start_remote_agent and get_agent_status tools.
func RegisterAgentTools(s ToolAdder, cfg *config.Config, mgr *container.Manager) {
	// start_remote_agent
	s.AddTool(
		mcp.NewTool("start_remote_agent",
			mcp.WithDescription(
				"Launch an AI agent (Claude Code or opencode) inside the remote container "+
					"with a task. The agent runs autonomously and returns its output. "+
					"Make sure files are synced and auth is injected first (or use delegate_task instead)."),
			mcp.WithString("task",
				mcp.Required(),
				mcp.Description("The task description for the remote agent."),
			),
			mcp.WithString("agent",
				mcp.Description(`Which agent: "claude" or "opencode". Default: from config.`),
			),
			mcp.WithNumber("timeout",
				mcp.Description("Maximum time in seconds. Default: 600 (10 minutes)."),
			),
			mcp.WithString("workdir",
				mcp.Description("Working directory inside the container. Default: /workspace"),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			task, err := req.RequireString("task")
			if err != nil {
				return mcp.NewToolResultError("task is required"), nil
			}

			agentName := req.GetString("agent", cfg.DefaultAgent)
			timeoutSec := req.GetFloat("timeout", 600)
			workdir := req.GetString("workdir", "/workspace")
			timeout := time.Duration(timeoutSec) * time.Second

			runner, err := agentPkg.NewRunner(agentName, cfg, mgr)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Creating agent: %v", err)), nil
			}

			result, err := runner.Run(ctx, task, workdir, timeout)
			if err != nil && result == nil {
				return mcp.NewToolResultError(fmt.Sprintf("Agent failed: %v", err)), nil
			}

			data, _ := json.MarshalIndent(result, "", "  ")
			return mcp.NewToolResultText(string(data)), nil
		},
	)

	// inject_auth
	s.AddTool(
		mcp.NewTool("inject_auth",
			mcp.WithDescription(
				"Copy authentication credentials (auth dirs, cache dirs) into the remote container "+
					"for the specified agent. Run this before start_remote_agent if using low-level tools."),
			mcp.WithString("agent",
				mcp.Description(`Which agent's auth to inject: "claude" or "opencode". Default: from config.`),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			agentName := req.GetString("agent", cfg.DefaultAgent)

			agentCfg, ok := cfg.Agents[agentName]
			if !ok {
				return mcp.NewToolResultError(fmt.Sprintf("Unknown agent: %s", agentName)), nil
			}

			auth := container.NewAuthInjector(mgr, agentCfg)
			if err := auth.Inject(ctx); err != nil {
				return mcp.NewToolResultError(fmt.Sprintf(
					"Auth injection failed: %v\nStatus: %s", err, auth.AuthStatus())), nil
			}

			return mcp.NewToolResultText(fmt.Sprintf(
				"Auth injected for %s.\nStatus: %s", agentName, auth.AuthStatus())), nil
		},
	)
}
