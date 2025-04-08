package client

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/mcp"
)

// MCPConnection represents a connection to an MCP server
type MCPConnection struct {
	client *SSEMCPClient
	url    string
	ctx    context.Context
	cancel context.CancelFunc
}

func setupMCPClient(t *testing.T, url string) *MCPConnection {
	// Create a context for this specific connection
	ctx, cancel := context.WithCancel(context.Background())

	client, err := NewSSEMCPClient(url)
	if err != nil {
		cancel()
		t.Fatalf("Failed to create client for %s: %v", url, err)
	}

	if err := client.Start(ctx); err != nil {
		cancel()
		t.Fatalf("Failed to start client for %s: %v", url, err)
	}

	// Initialize the client
	initRequest := mcp.InitializeRequest{}
	initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initRequest.Params.ClientInfo = mcp.Implementation{
		Name:    "test-client",
		Version: "1.0.0",
	}

	result, err := client.Initialize(ctx, initRequest)
	if err != nil {
		cancel()
		t.Fatalf("Failed to initialize client for %s: %v", url, err)
	}
	t.Logf("Connected to server at %s: %s", url, result.ServerInfo.Name)

	return &MCPConnection{
		client: client,
		url:    url,
		ctx:    ctx,
		cancel: cancel,
	}
}

func TestMultipleMCPServers(t *testing.T) {
	// Define our MCP servers
	servers := []string{
		"http://0.0.0.0:8000/sse",
	}

	// Create connections to all servers
	connections := make([]*MCPConnection, 0, len(servers))
	for _, url := range servers {
		conn := setupMCPClient(t, url)
		connections = append(connections, conn)
		// Ensure we clean up each connection properly
		defer func(conn *MCPConnection) {
			conn.cancel()       // Cancel the context first
			conn.client.Close() // Then close the client
		}(conn)
	}

	// Create a WaitGroup to wait for all concurrent operations
	var wg sync.WaitGroup

	// Test ListTools on all servers concurrently
	for _, conn := range connections {
		wg.Add(1)
		go func(conn *MCPConnection) {
			defer wg.Done()

			// Create a timeout context for this specific operation
			opCtx, opCancel := context.WithTimeout(conn.ctx, 5*time.Second)
			defer opCancel()

			// Test ListTools
			toolsRequest := mcp.ListToolsRequest{}
			toolsResult, err := conn.client.ListTools(opCtx, toolsRequest)
			if err != nil {
				t.Errorf("Failed to list tools for %s: %v", conn.url, err)
				return
			}

			// Log the available tools
			t.Logf("Available tools for %s:", conn.url)
			for _, tool := range toolsResult.Tools {
				t.Logf("- %s: %s", tool.Name, tool.Description)
			}
		}(conn)
	}

	// Wait for all operations to complete
	wg.Wait()
}
