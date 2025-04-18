// Package client implements the MCP client logic.
package client

import (
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/mark3labs/mcp-go/client"
)

// SSEMCPClient provides the Server-Sent Events implementation of the MCP client
type SSEMCPClient = client.SSEMCPClient

// NewSSEMCPClient creates a new SSE MCP client
func NewSSEMCPClient(url string) (*SSEMCPClient, error) {
	return client.NewSSEMCPClient(url)
}

// NewEnhancedMCPClient creates an MCP client with improved error handling
// It wraps the standard SSE client with our enhanced error detection
func NewEnhancedMCPClient(url string, logger log.Logger, onError func(error), onClose func()) (*SSEMCPClientWrapper, error) {
	return NewEnhancedSSEClient(url, logger, onError, onClose)
}
