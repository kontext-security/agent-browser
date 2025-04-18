// Package health provides health check functionality for MCP connections.
package health

import (
	"context"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/co-browser/agent-browser/internal/mcp/connection"
	"github.com/mark3labs/mcp-go/mcp"
)

// healthCheckState tracks ongoing health checks to prevent duplicates
var healthCheckState struct {
	sync.Mutex
	inProgress map[string]time.Time
}

func init() {
	healthCheckState.inProgress = make(map[string]time.Time)
}

// markHealthCheckInProgress marks a server as having an ongoing health check
// Returns true if the check should proceed, false if another check is already in progress
func markHealthCheckInProgress(url string) bool {
	healthCheckState.Lock()
	defer healthCheckState.Unlock()

	// Check if there's an existing health check less than 5 seconds old
	if lastCheck, exists := healthCheckState.inProgress[url]; exists {
		if time.Since(lastCheck) < 5*time.Second {
			// Skip this check since another one is already in progress
			return false
		}
	}

	// Record this check
	healthCheckState.inProgress[url] = time.Now()
	return true
}

// clearHealthCheckInProgress marks a health check as completed
func clearHealthCheckInProgress(url string) {
	healthCheckState.Lock()
	defer healthCheckState.Unlock()
	delete(healthCheckState.inProgress, url)
}

// IsConnectionHealthy checks if a connection is working properly
func IsConnectionHealthy(conn *connection.MCPConnection, timeout time.Duration, logger log.Logger) bool {
	// Skip if another check is already in progress
	if !markHealthCheckInProgress(conn.URL) {
		logger.Debug().
			Str("url", conn.URL).
			Msg("Skipping duplicate health check")
		return true // Assume healthy to avoid duplicate reconnects
	}
	defer clearHealthCheckInProgress(conn.URL)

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
		// Skip if connection is known to be in a bad state
		if conn.State() != connection.ConnectionStateConnected {
			continue
		}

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

				// Set the connection state to failed to prevent further heartbeats
				conn.SetState(connection.ConnectionStateFailed)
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
