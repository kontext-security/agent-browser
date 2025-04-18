// Package tools provides functionality for managing MCP tools.
package tools

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/mcp/connection"
	"github.com/mark3labs/mcp-go/mcp"
)

// Common errors that can occur during MCP tool operations
var (
	ErrToolUnavailable    = errors.New("tool is not available")
	ErrServerDisconnected = errors.New("server is disconnected")
	ErrNoConnection       = errors.New("no connection available")
)

// RemoteToolInfo tracks information about a tool from a remote server
type RemoteToolInfo struct {
	Tool      mcp.Tool
	ServerURL string
	IsEnabled bool
	HandlerFn func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)
}

// HelloHandler handles the hello_world tool call
func HelloHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	name, ok := request.Params.Arguments["name"].(string)
	if !ok {
		return nil, errors.New("name must be a string")
	}

	return mcp.NewToolResultText(fmt.Sprintf("Hello, %s!", name)), nil
}

// CreateToolHandler creates a handler for a remote MCP tool
func CreateToolHandler(
	toolName string,
	serverURL string,
	getConnectionState func(string) models.ConnectionState,
	getToolHandlers func() map[string]*RemoteToolInfo,
	checkConnections func(),
) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Get tool handlers map
		toolHandlers := getToolHandlers()

		// Check tool availability
		info, exists := toolHandlers[toolName]
		if !exists {
			return nil, fmt.Errorf("%w: tool %s is not registered", ErrToolUnavailable, toolName)
		}
		if !info.IsEnabled {
			state := getConnectionState(info.ServerURL)
			return nil, fmt.Errorf("%w: tool %s is unavailable (server %s is %s)",
				ErrToolUnavailable, toolName, info.ServerURL, state)
		}

		// Get connection
		connection.ConnectionsMutex.RLock()
		conn, exists := connection.RemoteConnections[serverURL]
		connection.ConnectionsMutex.RUnlock()
		if !exists {
			return nil, fmt.Errorf("%w: no connection for tool %s (server %s)",
				ErrNoConnection, toolName, serverURL)
		}

		// Check connection state
		state := getConnectionState(serverURL)
		if state != models.ConnectionStateConnected {
			return nil, fmt.Errorf("%w: server for tool %s is %s",
				ErrServerDisconnected, toolName, state)
		}

		// Execute tool call with timeout
		callCtx, cancel := context.WithTimeout(conn.Ctx, 30*time.Second)
		defer cancel()

		result, err := conn.Client.CallTool(callCtx, request)
		if err != nil {
			// Trigger health check asynchronously
			go checkConnections()

			return nil, fmt.Errorf("tool call failed: %w", err)
		}

		return result, nil
	}
}
