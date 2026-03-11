package tools

import (
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
)

// ToolAdder is the interface for registering tools on an MCP server.
type ToolAdder interface {
	AddTool(tool mcp.Tool, handler server.ToolHandlerFunc)
}

// RegisterAll registers all MCP tools on the server.
func RegisterAll(s ToolAdder, cfg *config.Config, mgr *container.Manager) {
	// High-level tool
	RegisterDelegateTask(s, cfg, mgr)

	// Low-level tools
	RegisterShell(s, mgr)
	RegisterFileTools(s, mgr)
	RegisterSearchTools(s, mgr)
	RegisterPackageTools(s, mgr)
	RegisterProcessTools(s, mgr)
	RegisterNetworkTools(s, mgr)
	RegisterContainerTools(s, mgr)
	RegisterSyncTools(s, cfg, mgr)
	RegisterAgentTools(s, cfg, mgr)
}
