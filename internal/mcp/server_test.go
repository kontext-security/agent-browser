package mcp

import (
	"context"
	"fmt"
	"net/http/httptest"
	"testing"
	"time"

	mcpclient "github.com/co-browser/agent-browser/internal/mcp/client"
	"github.com/co-browser/agent-browser/internal/mcp/tools"
	"github.com/google/go-cmp/cmp"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// TestMCPIntegration_HelloWorld tests the interaction between the client and
// a locally running server instance with the hello_world tool.
func TestMCPIntegration_HelloWorld(t *testing.T) {
	// 1. Setup Server Components
	mcpServer := server.NewMCPServer(
		"TestAgent",
		"0.1-test",
		server.WithToolCapabilities(true),
	)

	// Add the real hello_world tool
	helloTool := mcp.NewTool("hello_world",
		mcp.WithDescription("Say hello to someone"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the person to greet"),
		),
	)
	mcpServer.AddTool(helloTool, tools.HelloHandler) // Use the HelloHandler from tools package

	sseServer := server.NewSSEServer(mcpServer)

	// Start the SSE server using httptest
	testServer := httptest.NewServer(sseServer)
	defer testServer.Close() // Ensure server is closed when test finishes

	serverURL := testServer.URL // Get the dynamic URL

	// 2. Setup Client
	// Use the expected /sse path for the client connection
	clientURL := serverURL + "/sse"
	client, err := mcpclient.NewSSEMCPClient(clientURL) // Use clientURL
	if err != nil {
		t.Fatalf("NewSSEMCPClient failed: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second) // Use a reasonable timeout
	defer cancel()

	// 3. Run Client Operations
	if err := client.Start(ctx); err != nil {
		// Check context error for clearer timeout messages
		if ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("client.Start timed out: %v", err)
		}
		t.Fatalf("client.Start failed: %v", err)
	}
	defer client.Close() // Ensure client is closed

	// Initialize
	initRequest := mcp.InitializeRequest{
		Request: mcp.Request{Method: string(mcp.MethodInitialize)},
		Params: struct {
			ProtocolVersion string                 `json:"protocolVersion"`
			Capabilities    mcp.ClientCapabilities `json:"capabilities"`
			ClientInfo      mcp.Implementation     `json:"clientInfo"`
		}{
			ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
			ClientInfo:      mcp.Implementation{Name: "mcp-test-client", Version: "0.1"},
		},
	}
	initResult, err := client.Initialize(ctx, initRequest)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("client.Initialize timed out: %v", err)
		}
		t.Fatalf("client.Initialize failed: %v", err)
	}
	t.Logf("Initialized with server: %s %s", initResult.ServerInfo.Name, initResult.ServerInfo.Version)

	// Call hello_world tool
	toolName := "hello_world"
	personName := "Integration Test"
	callRequest := mcp.CallToolRequest{
		Request: mcp.Request{Method: string(mcp.MethodToolsCall)},
		Params: struct {
			Name      string                 `json:"name"`
			Arguments map[string]interface{} `json:"arguments,omitempty"`
			Meta      *struct {
				ProgressToken mcp.ProgressToken `json:"progressToken,omitempty"`
			} `json:"_meta,omitempty"`
		}{
			Name:      toolName,
			Arguments: map[string]interface{}{"name": personName},
		},
	}

	callResult, err := client.CallTool(ctx, callRequest)
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			t.Fatalf("client.CallTool timed out: %v", err)
		}
		t.Fatalf("client.CallTool failed: %v", err)
	}

	// 4. Assert Result
	expectedResponse := fmt.Sprintf("Hello, %s!", personName)
	if len(callResult.Content) != 1 {
		t.Fatalf("Expected 1 content block in result, got %d", len(callResult.Content))
	}

	// Type assert the content to check its value
	// Expect a value, not a pointer, based on observed behavior
	textContent, ok := callResult.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("Expected result content to be mcp.TextContent, got %T", callResult.Content[0])
	}

	if diff := cmp.Diff(expectedResponse, textContent.Text); diff != "" {
		t.Errorf("CallTool result text mismatch (-want +got):\n%s", diff)
	}

	t.Logf("Successfully called '%s' and got response: %s", toolName, textContent.Text)
}
