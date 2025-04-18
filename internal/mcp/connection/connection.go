// Package connection implements MCP connection handling.
package connection

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/co-browser/agent-browser/internal/log"
	mcpclient "github.com/co-browser/agent-browser/internal/mcp/client"
	"github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

// ConnectionState tracks the lifecycle state of a connection
type ConnectionState int32

const (
	ConnectionStateIdle ConnectionState = iota
	ConnectionStateConnecting
	ConnectionStateConnected
	ConnectionStateDisconnecting
	ConnectionStateDisconnected
	ConnectionStateFailed
)

// MCPConnection represents a connection to a remote MCP server
type MCPConnection struct {
	Client       *client.SSEMCPClient // Use original client type for compatibility
	URL          string
	Ctx          context.Context
	Cancel       context.CancelFunc
	Tools        []mcp.Tool
	mu           sync.RWMutex
	state        atomic.Int32
	EnhancedMode bool                           // Whether this connection uses the enhanced client wrapper
	wrapper      *mcpclient.SSEMCPClientWrapper // Store wrapper if using enhanced mode
}

// State gets the current connection state
func (c *MCPConnection) State() ConnectionState {
	return ConnectionState(c.state.Load())
}

// SetState sets the connection state atomically
func (c *MCPConnection) SetState(state ConnectionState) {
	c.state.Store(int32(state))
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

	if alreadyConnected && existingConn != nil {
		// If there's a valid existing connection
		if existingConn.Ctx != nil && existingConn.Ctx.Err() == nil {
			// Check if it's in a connecting or connected state
			state := existingConn.State()
			if state == ConnectionStateConnecting || state == ConnectionStateConnected {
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
			} else {
				logger.Debug().
					Str("url", remote.URL).
					Int32("state", int32(state)).
					Msg("Existing connection is in an invalid state for reuse")
			}
		}

		// Mark existing connection for cleanup
		if existingConn.State() != ConnectionStateDisconnecting && existingConn.State() != ConnectionStateDisconnected {
			existingConn.SetState(ConnectionStateDisconnecting)
			if existingConn.Cancel != nil {
				logger.Debug().Str("url", remote.URL).Msg("Cancelling existing connection before reconnect attempt")
				existingConn.Cancel()
			}
			// Short delay to allow clean shutdown
			time.Sleep(10 * time.Millisecond)
		}
	}

	// Create new connection context
	connCtx, baseCancel := context.WithCancel(ctx)

	// Create new enhanced client with callbacks
	logger.Debug().Str("url", remote.URL).Msg("Creating new enhanced MCP client")

	var basicClient *client.SSEMCPClient
	var enhancedWrapper *mcpclient.SSEMCPClientWrapper
	var err error
	var enhancedMode bool

	// Define error and close callbacks
	onError := func(err error) {
		logger.Warn().Err(err).Str("url", remote.URL).Msg("Enhanced client detected connection error")
		baseCancel() // Trigger immediate reconnect on error
	}

	onClose := func() {
		logger.Debug().Str("url", remote.URL).Msg("Enhanced client detected connection close")
	}

	// Try to create an enhanced client first
	enhancedWrapper, err = mcpclient.NewEnhancedMCPClient(remote.URL, logger, onError, onClose)
	if err != nil {
		logger.Warn().Err(err).Str("url", remote.URL).Msg("Failed to create enhanced client, falling back to basic client")

		// Fall back to basic client
		basicClient, err = mcpclient.NewSSEMCPClient(remote.URL)
		if err != nil {
			return nil, fmt.Errorf("failed to create client for %s: %w", remote.URL, err)
		}
		enhancedMode = false
	} else {
		basicClient = enhancedWrapper.SSEMCPClient
		enhancedMode = true
	}

	// Initialize new connection object
	newConn := &MCPConnection{
		Client:       basicClient,
		URL:          remote.URL,
		Ctx:          connCtx,
		Cancel:       baseCancel,
		Tools:        nil, // Will be populated after initialization
		EnhancedMode: enhancedMode,
		wrapper:      enhancedWrapper,
	}

	// Set initial state
	newConn.SetState(ConnectionStateConnecting)

	// Wrap cancel to update state
	cancel := func() {
		newConn.SetState(ConnectionStateDisconnecting)
		logger.Debug().Str("url", remote.URL).Msg("Cancelling connection context")
		baseCancel()
		newConn.SetState(ConnectionStateDisconnected)
	}
	newConn.Cancel = cancel

	// Start client
	logger.Debug().Str("url", remote.URL).Msg("Starting new MCP client")
	if enhancedMode {
		if err := enhancedWrapper.Start(connCtx); err != nil {
			cancel()
			return nil, fmt.Errorf("failed to start client: %w", err)
		}
	} else {
		if err := basicClient.Start(connCtx); err != nil {
			cancel()
			return nil, fmt.Errorf("failed to start client: %w", err)
		}
	}

	// Initialize the client
	logger.Debug().Str("url", remote.URL).Msg("Initializing new MCP client")
	initRequest := mcp.InitializeRequest{}
	initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initRequest.Params.ClientInfo = mcp.Implementation{
		Name:    "cobrowser-agent",
		Version: "1.0.0",
	}
	_, err = basicClient.Initialize(connCtx, initRequest)
	if err != nil {
		cancel()
		if enhancedMode {
			enhancedWrapper.Close()
		} else {
			basicClient.Close()
		}
		return nil, fmt.Errorf("failed to initialize client: %w", err)
	}

	// Get initial tools list
	logger.Debug().Str("url", remote.URL).Msg("Listing tools from new MCP client")
	toolsRequest := mcp.ListToolsRequest{}
	toolsResult, err := basicClient.ListTools(connCtx, toolsRequest)
	if err != nil {
		cancel()
		if enhancedMode {
			enhancedWrapper.Close()
		} else {
			basicClient.Close()
		}
		return nil, fmt.Errorf("failed to list tools: %w", err)
	}

	// Set tools and update state
	newConn.mu.Lock()
	newConn.Tools = toolsResult.Tools
	newConn.mu.Unlock()
	newConn.SetState(ConnectionStateConnected)

	// Replace any existing connection
	ConnectionsMutex.Lock()
	RemoteConnections[remote.URL] = newConn
	ConnectionsMutex.Unlock()

	// Success
	toolCount := len(toolsResult.Tools)
	logger.Info().Int("tool_count", toolCount).Str("url", remote.URL).Msg("Successfully established and stored new MCP connection")

	return newConn, nil
}

// CleanupConnections closes all active connections and clears the map
func CleanupConnections(logger log.Logger) {
	ConnectionsMutex.Lock()
	defer ConnectionsMutex.Unlock()

	for url, conn := range RemoteConnections {
		if conn != nil && conn.Cancel != nil {
			logger.Debug().Str("url", url).Msg("Cleaning up connection")
			conn.Cancel()
		}
	}

	// Clear the map
	for key := range RemoteConnections {
		delete(RemoteConnections, key)
	}
}
