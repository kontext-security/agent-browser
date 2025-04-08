// Package client implements the MCP client logic.
package client

import (
	"time"

	"github.com/mark3labs/mcp-go/client"
)

// Re-export the SSEMCPClient from mark3labs/mcp-go/client
type SSEMCPClient = client.SSEMCPClient

// NewSSEMCPClient creates a new SSE MCP client with a 60 second timeout
func NewSSEMCPClient(url string) (*SSEMCPClient, error) {
	return client.NewSSEMCPClient(url,
		client.WithSSEReadTimeout(1200*time.Second),
	)
}
