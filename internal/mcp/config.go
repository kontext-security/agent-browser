// Package mcp implements the MCP server logic.
package mcp

import (
	"time"

	"github.com/co-browser/agent-browser/internal/log"
	"go.uber.org/fx"
)

// RemoteMCPServer defines a remote MCP server to connect to
type RemoteMCPServer struct {
	URL         string `json:"url"`
	Name        string `json:"name"`
	Description string `json:"description"`
	ID          int64  `json:"-"` // Add ID field, exclude from JSON config if needed
}

// MCPServerConfig holds the configuration for the MCP server
type MCPServerConfig struct {
	Port                 int           `json:"port" default:"8087"`
	HeartbeatInterval    time.Duration `json:"heartbeat_interval" default:"15s"`
	HealthCheckInterval  time.Duration `json:"health_check_interval" default:"30s"`
	ConnectionTimeout    time.Duration `json:"connection_timeout" default:"5s"`
	MaxReconnectAttempts int           `json:"max_reconnect_attempts" default:"10"`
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
	config := MCPServerConfig{
		Port:                 8087,
		HeartbeatInterval:    15 * time.Second,
		HealthCheckInterval:  30 * time.Second,
		ConnectionTimeout:    5 * time.Second,
		MaxReconnectAttempts: 10,
	}

	p.Logger.Info().
		Int("port", config.Port).
		Dur("heartbeat", config.HeartbeatInterval).
		Dur("health_check", config.HealthCheckInterval).
		Int("max_reconnect", config.MaxReconnectAttempts).
		Msg("MCP configuration loaded")

	return ConfigResult{Config: config}, nil
}
