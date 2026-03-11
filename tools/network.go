package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mark3labs/mcp-go/mcp"

	"github.com/amitb913/silo-mcp/container"
)

// RegisterNetworkTools registers network_request and port_check tools.
func RegisterNetworkTools(s ToolAdder, mgr *container.Manager) {
	// network_request
	s.AddTool(
		mcp.NewTool("network_request",
			mcp.WithDescription(
				"Make an HTTP request from inside the remote container. "+
					"Uses curl. Useful for testing APIs, downloading files, etc."),
			mcp.WithString("url",
				mcp.Required(),
				mcp.Description("The URL to request."),
			),
			mcp.WithString("method",
				mcp.Description("HTTP method: GET, POST, PUT, DELETE, etc. Default: GET"),
			),
			mcp.WithString("body",
				mcp.Description("Request body (for POST/PUT)."),
			),
			mcp.WithString("headers",
				mcp.Description("Comma-separated headers. Example: 'Content-Type: application/json,Authorization: Bearer xxx'"),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			url, err := req.RequireString("url")
			if err != nil {
				return mcp.NewToolResultError("url is required"), nil
			}

			method := req.GetString("method", "GET")
			body := req.GetString("body", "")
			headers := req.GetString("headers", "")

			cmd := fmt.Sprintf("curl -s -w '\\n---HTTP_CODE:%%{http_code}---' -X %s", method)

			if headers != "" {
				for _, h := range splitAndTrim(headers, ",") {
					cmd += fmt.Sprintf(" -H '%s'", h)
				}
			}
			if body != "" {
				cmd += fmt.Sprintf(" -d '%s'", body)
			}
			cmd += fmt.Sprintf(" '%s' 2>&1", url)

			result, execErr := mgr.Exec(ctx, cmd)
			if execErr != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", execErr)), nil
			}

			return mcp.NewToolResultText(result.Stdout), nil
		},
	)

	// port_check
	s.AddTool(
		mcp.NewTool("port_check",
			mcp.WithDescription("Check if a port is open/listening inside the remote container or on a remote host."),
			mcp.WithString("host",
				mcp.Description("Host to check. Default: localhost"),
			),
			mcp.WithNumber("port",
				mcp.Required(),
				mcp.Description("Port number to check."),
			),
		),
		func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			host := req.GetString("host", "localhost")
			port := int(req.GetFloat("port", 0))
			if port == 0 {
				return mcp.NewToolResultError("port is required"), nil
			}

			cmd := fmt.Sprintf(
				"(echo >/dev/tcp/%s/%d) 2>/dev/null && echo 'OPEN' || echo 'CLOSED'",
				host, port)

			result, err := mgr.Exec(ctx, cmd)
			if err != nil {
				return mcp.NewToolResultError(fmt.Sprintf("Failed: %v", err)), nil
			}

			output := struct {
				Host   string `json:"host"`
				Port   int    `json:"port"`
				Status string `json:"status"`
			}{
				Host:   host,
				Port:   port,
				Status: trimSpace(result.Stdout),
			}
			data, _ := json.MarshalIndent(output, "", "  ")
			return mcp.NewToolResultText(string(data)), nil
		},
	)
}
