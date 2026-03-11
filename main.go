package main

import (
	"fmt"
	"log"
	"os"

	"github.com/mark3labs/mcp-go/server"

	"github.com/amitb913/silo-mcp/config"
	"github.com/amitb913/silo-mcp/container"
	"github.com/amitb913/silo-mcp/tools"
)

const (
	serverName    = "silo-mcp"
	serverVersion = "0.1.0"
)

func main() {
	// Redirect all internal logging to stderr so it doesn't pollute MCP stdio
	log.SetOutput(os.Stderr)
	log.SetPrefix("[silo-mcp] ")

	// Parse CLI flags
	flags := config.ParseFlags()

	// Load configuration (file → env → flags layered)
	cfg, err := config.Load(flags)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Log active profile info
	profile, err := cfg.ActiveProfile()
	if err != nil {
		log.Fatalf("Invalid profile: %v", err)
	}
	log.Printf("Profile: %s (mode=%s)", cfg.DefaultProfile, profile.Mode)
	log.Printf("Agent: %s", cfg.DefaultAgent)

	// Create the container manager (lazy — doesn't start anything yet)
	mgr, err := container.NewManager(cfg)
	if err != nil {
		log.Fatalf("Failed to create container manager: %v", err)
	}

	// Create the MCP server
	s := server.NewMCPServer(
		serverName,
		serverVersion,
		server.WithToolCapabilities(false),
		server.WithRecovery(),
	)

	// Register all tools
	tools.RegisterAll(s, cfg, mgr)

	log.Printf("Starting %s v%s (stdio transport)", serverName, serverVersion)

	// Start the stdio transport — this blocks until stdin is closed
	if err := server.ServeStdio(s); err != nil {
		fmt.Fprintf(os.Stderr, "Server error: %v\n", err)
		os.Exit(1)
	}
}

// Ensure the server satisfies our tool registration interface at compile time.
var _ tools.ToolAdder = (*server.MCPServer)(nil)
