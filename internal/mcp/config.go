// Package mcp implements the MCP server logic.
package mcp

import (
	"github.com/co-browser/agent-browser/internal/log"
	"go.uber.org/fx"
)

// RemoteMCPServer defines a remote MCP server to connect to
type RemoteMCPServer struct {
	URL         string `json:"url"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// MCPServerConfig holds the configuration for the MCP server
type MCPServerConfig struct {
	RemoteServers []RemoteMCPServer `json:"remote_servers"`
	Port          int               `json:"port" default:"8087"`
}

// ConfigParams contains the parameters needed for configuration
type ConfigParams struct {
	fx.In

	Logger log.Logger
}

// ConfigResult contains the configuration output
type ConfigResult struct {
	fx.Out

	Config MCPServerConfig
}

// NewMCPConfig creates a new MCP configuration
func NewMCPConfig(p ConfigParams) (ConfigResult, error) {
	// TODO: Load from environment or config file
	config := MCPServerConfig{
		Port: 8087,
		RemoteServers: []RemoteMCPServer{
			{
				URL:         "http://0.0.0.0:8001/sse",
				Name:        "Local Test Server",
				Description: "Local MCP test server",
			},
			{
				URL:         "https://api-gateway.cobrowser.xyz/mcp/api/sse?api_key=REDACTED_API_KEY",
				Name:        "API Gateway",
				Description: "API Gateway MCP server",
			},
		},
	}

	p.Logger.Info().
		Int("port", config.Port).
		Int("remote_servers", len(config.RemoteServers)).
		Msg("MCP configuration loaded")

	return ConfigResult{Config: config}, nil
}
