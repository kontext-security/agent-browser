// Package connection implements MCP connection handling.
package connection

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/log"
	mcpclient "github.com/co-browser/agent-browser/internal/mcp/client"
	"github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/mark3labs/mcp-go/mcp"
)

// MCPConnection represents a connection to a remote MCP server
type MCPConnection struct {
	Client *mcpclient.SSEMCPClient
	URL    string
	Ctx    context.Context
	Cancel context.CancelFunc
	Tools  []mcp.Tool
	mu     sync.RWMutex
}

// GetTools returns the tools list in a thread-safe way
func (c *MCPConnection) GetTools() []mcp.Tool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.Tools
}

// RemoteConnections stores active connections to remote servers
var RemoteConnections = make(map[string]*MCPConnection)
var ConnectionsMutex sync.RWMutex

// ConnectToRemoteServer establishes a connection to a remote MCP server
func ConnectToRemoteServer(ctx context.Context, logger log.Logger, remote config.RemoteMCPServer) (*MCPConnection, error) {
	// Check for existing connection
	ConnectionsMutex.RLock()
	existingConn, alreadyConnected := RemoteConnections[remote.URL]
	ConnectionsMutex.RUnlock()

	if alreadyConnected && existingConn.Ctx != nil && existingConn.Ctx.Err() == nil {
		// Verify connection is actually healthy before reusing
		if existingConn.Client != nil {
			checkCtx, checkCancel := context.WithTimeout(existingConn.Ctx, 3*time.Second)
			toolsRequest := mcp.ListToolsRequest{}
			_, err := existingConn.Client.ListTools(checkCtx, toolsRequest)
			checkCancel()
			if err == nil {
				logger.Debug().Str("url", remote.URL).Msg("Reusing existing healthy connection")
				return existingConn, nil
			}
			logger.Warn().Err(err).Str("url", remote.URL).Msg("Existing connection found but failed health check, proceeding to reconnect.")
		}
	}

	// Create new connection
	logger.Debug().Str("url", remote.URL).Msg("Creating new MCP client")
	mcpClient, err := mcpclient.NewSSEMCPClient(remote.URL)
	if err != nil {
		return nil, fmt.Errorf("failed to create client for %s: %w", remote.URL, err)
	}

	// Create connection context
	connCtx, baseCancel := context.WithCancel(ctx)
	cancel := func() {
		logger.Warn().Str("url", remote.URL).Msgf("Cancelling connection context")
		baseCancel()
	}

	// Start client
	logger.Debug().Str("url", remote.URL).Msg("Starting new MCP client")
	if err := mcpClient.Start(connCtx); err != nil {
		cancel()
		return nil, fmt.Errorf("failed to start client: %w", err)
	}

	// Initialize the client
	logger.Debug().Str("url", remote.URL).Msg("Initializing new MCP client")
	initRequest := mcp.InitializeRequest{}
	initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initRequest.Params.ClientInfo = mcp.Implementation{
		Name:    "cobrowser-agent",
		Version: "1.0.0",
	}
	if _, err := mcpClient.Initialize(connCtx, initRequest); err != nil {
		cancel()
		mcpClient.Close()
		return nil, fmt.Errorf("failed to initialize client: %w", err)
	}

	// Get initial tools list
	logger.Debug().Str("url", remote.URL).Msg("Listing tools from new MCP client")
	toolsRequest := mcp.ListToolsRequest{}
	toolsResult, err := mcpClient.ListTools(connCtx, toolsRequest)
	if err != nil {
		cancel()
		mcpClient.Close()
		return nil, fmt.Errorf("failed to list tools: %w", err)
	}

	// Create the new connection object
	newConn := &MCPConnection{
		Client: mcpClient,
		URL:    remote.URL,
		Ctx:    connCtx,
		Cancel: cancel,
		Tools:  toolsResult.Tools,
	}

	// Replace any existing connection
	ConnectionsMutex.Lock()
	connToReplace, existsNow := RemoteConnections[remote.URL]
	var oldConnToCleanup *MCPConnection
	if existsNow && connToReplace != nil {
		if connToReplace != newConn {
			logger.Warn().Str("url", remote.URL).Msg("Marking existing connection for cleanup.")
			oldConnToCleanup = connToReplace
		}
	} else if alreadyConnected && existingConn != nil {
		if existingConn != newConn {
			logger.Info().Str("url", remote.URL).Msg("Marking previous connection for cleanup.")
			oldConnToCleanup = existingConn
		}
	}

	// Store the new connection
	RemoteConnections[remote.URL] = newConn
	ConnectionsMutex.Unlock()

	// Clean up old connection asynchronously if necessary
	if oldConnToCleanup != nil {
		go func(connToClose *MCPConnection) {
			logger.Info().Str("url", connToClose.URL).Msg("Starting asynchronous cleanup of old connection...")
			time.Sleep(50 * time.Millisecond)
			if connToClose.Cancel != nil {
				logger.Info().Str("url", connToClose.URL).Msg("Asynchronously cancelling old connection context.")
				connToClose.Cancel()
			}
			if connToClose.Client != nil {
				logger.Info().Str("url", connToClose.URL).Msg("Asynchronously closing old connection client.")
				connToClose.Client.Close()
			}
			logger.Info().Str("url", connToClose.URL).Msg("Asynchronous cleanup of old connection finished.")
		}(oldConnToCleanup)
	}

	logger.Info().
		Str("url", remote.URL).
		Int("tool_count", len(newConn.Tools)).
		Msg("Successfully established and stored new MCP connection")

	return newConn, nil
}

// CleanupConnections closes all active connections
func CleanupConnections(logger log.Logger) {
	ConnectionsMutex.Lock()
	defer ConnectionsMutex.Unlock()

	for url, conn := range RemoteConnections {
		if conn.Cancel != nil {
			conn.Cancel()
		}
		if conn.Client != nil {
			conn.Client.Close()
		}
		delete(RemoteConnections, url)
	}

	logger.Info().Msg("All connections cleaned up")
}
