// Package health provides health check functionality for MCP connections.
package health

import (
	"context"
	"time"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/co-browser/agent-browser/internal/mcp/connection"
	"github.com/mark3labs/mcp-go/mcp"
)

// IsConnectionHealthy checks if a connection is working properly
func IsConnectionHealthy(conn *connection.MCPConnection, timeout time.Duration, logger log.Logger) bool {
	// Use the existing connection context which has the session ID
	ctx, cancel := context.WithTimeout(conn.Ctx, timeout)
	defer cancel()

	// Use the same ListTools request as during initial connection
	toolsRequest := mcp.ListToolsRequest{}
	_, err := conn.Client.ListTools(ctx, toolsRequest)
	if err != nil {
		logger.Debug().
			Err(err).
			Str("url", conn.URL).
			Msg("Health check failed")
		return false
	}

	logger.Debug().
		Str("url", conn.URL).
		Msg("Health check successful")
	return true
}

// SendHeartbeat sends a lightweight ping to keep connections alive
func SendHeartbeat(cfg config.ServerConfig, logger log.Logger) {
	connection.ConnectionsMutex.RLock()
	defer connection.ConnectionsMutex.RUnlock()

	for url, conn := range connection.RemoteConnections {
		if conn.Client != nil {
			// Send a lightweight ping using ListTools
			ctx, cancel := context.WithTimeout(conn.Ctx, cfg.ConnectionTimeout)
			_, err := conn.Client.ListTools(ctx, mcp.ListToolsRequest{})
			cancel()

			if err != nil {
				logger.Debug().
					Err(err).
					Str("url", url).
					Msg("Heartbeat failed")
			} else {
				logger.Debug().
					Str("url", url).
					Msg("Heartbeat successful")
			}
		}
	}
}

// Min returns the minimum of two durations
func Min(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
