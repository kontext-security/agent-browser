package client

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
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

	t.Logf("Creating new SSE client for %s", url)
	client, err := NewSSEMCPClient(url)
	if err != nil {
		cancel()
		t.Fatalf("Failed to create client for %s: %v", url, err)
	}

	t.Logf("Starting SSE client...")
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

	t.Logf("Initializing SSE client...")
	result, err := client.Initialize(ctx, initRequest)
	if err != nil {
		cancel()
		t.Fatalf("Failed to initialize client for %s: %v", url, err)
	}
	t.Logf("Successfully connected to server at %s: %s", url, result.ServerInfo.Name)

	return &MCPConnection{
		client: client,
		url:    url,
		ctx:    ctx,
		cancel: cancel,
	}
}

func checkConnection(t *testing.T, conn *MCPConnection) error {
	t.Log("Checking connection status...")
	// Create a context with a short timeout for the check
	checkCtx, cancel := context.WithTimeout(conn.ctx, 5*time.Second)
	defer cancel()

	// Try a simple ListTools request to verify connection
	toolsRequest := mcp.ListToolsRequest{}
	_, err := conn.client.ListTools(checkCtx, toolsRequest)
	if err != nil {
		t.Logf("Connection check failed: %v", err)
		return err
	}
	t.Log("Connection check successful")
	return nil
}

func TestMultipleMCPServers(t *testing.T) {
	// Define our MCP servers
	servers := []string{
		"http://0.0.0.0:8000/sse"}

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

func TestBrowserTools(t *testing.T) {
	// Setup connection to the MCP server
	conn := setupMCPClient(t, "http://0.0.0.0:8000/sse")
	defer func() {
		t.Log("Cleaning up connection...")
		conn.cancel()       // Cancel the context first
		conn.client.Close() // Then close the client
		t.Log("Connection cleanup complete")
	}()

	// Create a context with timeout for the first operation
	ctx1, cancel1 := context.WithTimeout(conn.ctx, 60*time.Second)
	defer cancel1()

	// First tool call: browser_use
	t.Log("Making browser_use tool call...")
	browserUseRequest := mcp.CallToolRequest{
		Params: struct {
			Name      string                 `json:"name"`
			Arguments map[string]interface{} `json:"arguments,omitempty"`
			Meta      *struct {
				ProgressToken mcp.ProgressToken `json:"progressToken,omitempty"`
			} `json:"_meta,omitempty"`
		}{
			Name: "browser_use",
			Arguments: map[string]interface{}{
				"action": "top 5 headlines",
				"url":    "https://news.google.com/home?hl=en-US&gl=US&ceid=US:en",
			},
		},
	}

	browserUseResult, err := conn.client.CallTool(ctx1, browserUseRequest)
	if err != nil {
		t.Fatalf("Failed to call browser_use: %v", err)
	}

	// Log the raw result for debugging
	t.Logf("Raw browser_use result: %+v", browserUseResult)

	// Extract task ID from the result
	var taskID string
	if len(browserUseResult.Content) > 0 {
		content := browserUseResult.Content[0]
		// Convert the content to string for regex matching
		contentBytes, err := json.Marshal(content)
		if err != nil {
			t.Fatalf("Failed to marshal content: %v", err)
		}
		contentStr := string(contentBytes)

		// First extract the text field content
		textRegex := regexp.MustCompile(`"text":\s*"({[^}]+})"`)
		textMatches := textRegex.FindStringSubmatch(contentStr)
		if len(textMatches) < 2 {
			t.Fatalf("Could not find text content in response: %s", contentStr)
		}

		// The text field contains escaped JSON, so we need to unescape it
		textContent := textMatches[1]
		textContent = strings.ReplaceAll(textContent, `\n`, "\n")
		textContent = strings.ReplaceAll(textContent, `\"`, `"`)

		// Now extract the task_id from the unescaped JSON
		taskIDRegex := regexp.MustCompile(`"task_id":\s*"([^"]+)"`)
		matches := taskIDRegex.FindStringSubmatch(textContent)
		if len(matches) < 2 {
			t.Fatalf("Could not find task_id in text content: %s", textContent)
		}
		taskID = matches[1]
		t.Logf("Got task ID: %s", taskID)
	} else {
		t.Fatalf("No content in result")
	}

	// Wait 40 seconds before checking result
	t.Log("Waiting 40 seconds before checking result...")
	time.Sleep(40 * time.Second)

	// Create a fresh context for the second operation
	ctx2, cancel2 := context.WithTimeout(conn.ctx, 60*time.Second)
	defer cancel2()

	// Second tool call: browser_get_result
	t.Log("Making browser_get_result tool call...")
	browserGetResultRequest := mcp.CallToolRequest{
		Params: struct {
			Name      string                 `json:"name"`
			Arguments map[string]interface{} `json:"arguments,omitempty"`
			Meta      *struct {
				ProgressToken mcp.ProgressToken `json:"progressToken,omitempty"`
			} `json:"_meta,omitempty"`
		}{
			Name: "browser_get_result",
			Arguments: map[string]interface{}{
				"task_id": taskID,
			},
		},
	}

	browserGetResultResult, err := conn.client.CallTool(ctx2, browserGetResultRequest)
	if err != nil {
		t.Fatalf("Failed to call browser_get_result: %v", err)
	}

	// Log the final result
	if len(browserGetResultResult.Content) > 0 {
		content := browserGetResultResult.Content[0]
		contentBytes, err := json.Marshal(content)
		if err != nil {
			t.Fatalf("Failed to marshal content: %v", err)
		}
		t.Logf("Final result: %s", string(contentBytes))
	} else {
		t.Fatalf("No content in final result")
	}
}
