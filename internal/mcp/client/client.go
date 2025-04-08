// Package client implements the MCP client logic.
package client

import (
	"github.com/mark3labs/mcp-go/client"
)

// Re-export the SSEMCPClient from mark3labs/mcp-go/client
type SSEMCPClient = client.SSEMCPClient

// NewSSEMCPClient creates a new SSE MCP client
var NewSSEMCPClient = client.NewSSEMCPClient
