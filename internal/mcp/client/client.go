// Package client implements the MCP client logic.
package client

import (
	"github.com/mark3labs/mcp-go/client"
)

// SSEMCPClient provides the Server-Sent Events implementation of the MCP client
type SSEMCPClient = client.SSEMCPClient

// NewSSEMCPClient creates a new SSE MCP client
func NewSSEMCPClient(url string) (*SSEMCPClient, error) {
	return client.NewSSEMCPClient(url)
}
