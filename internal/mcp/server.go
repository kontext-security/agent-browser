// Package mcp implements the MCP server logic.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"go.uber.org/fx"
)

// RemoteMCPServer defines a remote MCP server to connect to
type RemoteMCPServer struct {
	URL         string
	Name        string
	Description string
}

// MCPServerConfig holds the configuration for the MCP server
type MCPServerConfig struct {
	RemoteServers []RemoteMCPServer
}

// DefaultMCPConfig returns the default configuration
func DefaultMCPConfig() MCPServerConfig {
	return MCPServerConfig{
		RemoteServers: []RemoteMCPServer{
			{
				URL:         "http://0.0.0.0:8000/sse",
				Name:        "Local Test Server",
				Description: "Local MCP test server",
			},
			// Add more remote servers here
		},
	}
}

// MCPConnection represents a connection to a remote MCP server
type MCPConnection struct {
	client *client.SSEMCPClient
	url    string
	ctx    context.Context
	cancel context.CancelFunc
	tools  []mcp.Tool   // Track which tools this connection provides
	mu     sync.RWMutex // Mutex for thread-safe operations
}

// getTools returns the tools list in a thread-safe way
func (c *MCPConnection) getTools() []mcp.Tool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.tools
}

// updateTools updates the tools list in a thread-safe way
func (c *MCPConnection) updateTools(tools []mcp.Tool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.tools = tools
}

// remoteConnections stores active connections to remote servers
var remoteConnections = make(map[string]*MCPConnection)
var connectionsMutex sync.RWMutex

// connectToRemoteServer establishes a connection to a remote MCP server
func connectToRemoteServer(ctx context.Context, logger log.Logger, remote RemoteMCPServer) (*MCPConnection, error) {
	// Check if we already have a valid connection
	connectionsMutex.RLock()
	if existing, exists := remoteConnections[remote.URL]; exists {
		connectionsMutex.RUnlock()
		if existing.ctx != nil && existing.ctx.Err() == nil {
			return existing, nil
		}
	} else {
		connectionsMutex.RUnlock()
	}

	mcpClient, err := client.NewSSEMCPClient(remote.URL)
	if err != nil {
		return nil, fmt.Errorf("failed to create client for %s: %v", remote.URL, err)
	}

	// Create new context
	connCtx, cancel := context.WithCancel(ctx)

	// Start the client
	if err := mcpClient.Start(connCtx); err != nil {
		cancel()
		return nil, fmt.Errorf("failed to start client: %v", err)
	}

	// Initialize the client
	initRequest := mcp.InitializeRequest{}
	initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initRequest.Params.ClientInfo = mcp.Implementation{
		Name:    "cobrowser-agent",
		Version: "1.0.0",
	}

	if _, err := mcpClient.Initialize(connCtx, initRequest); err != nil {
		cancel()
		return nil, fmt.Errorf("failed to initialize client: %v", err)
	}

	// Get initial tools list
	toolsRequest := mcp.ListToolsRequest{}
	toolsResult, err := mcpClient.ListTools(connCtx, toolsRequest)
	if err != nil {
		cancel()
		return nil, fmt.Errorf("failed to list tools: %v", err)
	}

	conn := &MCPConnection{
		client: mcpClient,
		url:    remote.URL,
		ctx:    connCtx,
		cancel: cancel,
		tools:  toolsResult.Tools,
	}

	// Store the connection in the map
	connectionsMutex.Lock()
	if existing, exists := remoteConnections[remote.URL]; exists && existing.cancel != nil {
		existing.cancel() // Clean up existing connection
		existing.client.Close()
	}
	remoteConnections[remote.URL] = conn
	connectionsMutex.Unlock()

	logger.Info().
		Str("url", remote.URL).
		Int("tool_count", len(toolsResult.Tools)).
		Msg("Successfully connected to MCP server")

	return conn, nil
}

// findRemoteServerForTool finds the remote server config for a tool
func findRemoteServerForTool(toolName string, config MCPServerConfig) (*RemoteMCPServer, *MCPConnection) {
	connectionsMutex.RLock()
	defer connectionsMutex.RUnlock()

	for _, remote := range config.RemoteServers {
		if conn, exists := remoteConnections[remote.URL]; exists {
			for _, tool := range conn.getTools() {
				if tool.Name == toolName {
					return &remote, conn
				}
			}
		}
	}
	return nil, nil
}

// aggregateRemoteTools connects to all remote servers and collects their tools
func aggregateRemoteTools(ctx context.Context, logger log.Logger, config MCPServerConfig) ([]mcp.Tool, error) {
	var tools []mcp.Tool
	var mu sync.Mutex
	var wg sync.WaitGroup
	var errs []error
	var errMu sync.Mutex

	for _, remote := range config.RemoteServers {
		wg.Add(1)
		go func(remote RemoteMCPServer) {
			defer wg.Done()

			conn, err := connectToRemoteServer(ctx, logger, remote)
			if err != nil {
				errMu.Lock()
				errs = append(errs, fmt.Errorf("failed to connect to %s: %v", remote.URL, err))
				errMu.Unlock()
				logger.Error().Err(err).Str("url", remote.URL).Msg("Failed to connect to remote MCP server")
				return
			}

			mu.Lock()
			tools = append(tools, conn.getTools()...)
			mu.Unlock()

			logger.Info().
				Str("url", remote.URL).
				Int("tool_count", len(conn.getTools())).
				Interface("tools", conn.getTools()).
				Msg("Retrieved tools from remote server")
		}(remote)
	}

	wg.Wait()

	if len(errs) > 0 {
		// Log errors but continue with any successful connections
		for _, err := range errs {
			logger.Error().Err(err).Msg("Error during tool aggregation")
		}
	}

	// Log the final state of connections
	connectionsMutex.RLock()
	for url, conn := range remoteConnections {
		logger.Info().
			Str("url", url).
			Int("tool_count", len(conn.getTools())).
			Interface("tools", conn.getTools()).
			Msg("Active connection status")
	}
	connectionsMutex.RUnlock()

	return tools, nil
}

// NewMCPServer creates a new MCP server with tools aggregated from remote servers
func NewMCPServer(logger log.Logger) *server.MCPServer {
	config := DefaultMCPConfig()

	// Create base MCP server
	mcpServer := server.NewMCPServer(
		"CoBrowser Agent 🚀",
		"1.0.0",
		server.WithToolCapabilities(true),
	)

	// Add demo tool
	tool := mcp.NewTool("hello_world",
		mcp.WithDescription("Say hello to someone"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the person to greet"),
		),
	)
	mcpServer.AddTool(tool, helloHandler)

	// Connect to remote servers and aggregate tools
	ctx := context.Background()
	remoteTools, err := aggregateRemoteTools(ctx, logger, config)
	if err != nil {
		logger.Error().Err(err).Msg("Failed to aggregate tools from remote servers")
	} else {
		// Add remote tools to our server
		for _, remoteTool := range remoteTools {
			// Create a new tool with the same properties
			opts := []mcp.ToolOption{
				mcp.WithDescription(remoteTool.Description),
			}

			// Copy input schema properties and required fields
			if remoteTool.InputSchema.Properties != nil {
				for paramName, paramSchema := range remoteTool.InputSchema.Properties {
					paramMap, ok := paramSchema.(map[string]interface{})
					if !ok {
						logger.Warn().
							Str("tool", remoteTool.Name).
							Str("param", paramName).
							Msg("Failed to parse parameter schema")
						continue
					}

					paramType, _ := paramMap["type"].(string)
					paramDesc, _ := paramMap["description"].(string)

					isRequired := false
					for _, req := range remoteTool.InputSchema.Required {
						if req == paramName {
							isRequired = true
							break
						}
					}

					var paramOpt mcp.ToolOption
					switch paramType {
					case "string":
						if isRequired {
							paramOpt = mcp.WithString(paramName, mcp.Required(), mcp.Description(paramDesc))
						} else {
							paramOpt = mcp.WithString(paramName, mcp.Description(paramDesc))
						}
					case "number":
						if isRequired {
							paramOpt = mcp.WithNumber(paramName, mcp.Required(), mcp.Description(paramDesc))
						} else {
							paramOpt = mcp.WithNumber(paramName, mcp.Description(paramDesc))
						}
					case "boolean":
						if isRequired {
							paramOpt = mcp.WithBoolean(paramName, mcp.Required(), mcp.Description(paramDesc))
						} else {
							paramOpt = mcp.WithBoolean(paramName, mcp.Description(paramDesc))
						}
					case "object":
						if isRequired {
							paramOpt = mcp.WithObject(paramName, mcp.Required(), mcp.Description(paramDesc))
						} else {
							paramOpt = mcp.WithObject(paramName, mcp.Description(paramDesc))
						}
					}
					opts = append(opts, paramOpt)
				}
			}

			newTool := mcp.NewTool(remoteTool.Name, opts...)

			// Add the tool with a proxy handler
			logger.Info().
				Str("tool", remoteTool.Name).
				Str("description", remoteTool.Description).
				Interface("input_schema", newTool.InputSchema).
				Msg("Adding remote tool to our server")

			// Capture the tool name for the closure
			toolName := remoteTool.Name

			mcpServer.AddTool(newTool, func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				// Find the remote server for this tool
				remote, conn := findRemoteServerForTool(toolName, config)
				if remote == nil || conn == nil {
					return nil, fmt.Errorf("no remote server found for tool %s", toolName)
				}

				// Use the connection's context for the tool call
				result, err := conn.client.CallTool(conn.ctx, request)
				if err != nil {
					return nil, fmt.Errorf("tool call failed for %s: %v", toolName, err)
				}

				return result, nil
			})
		}
	}

	return mcpServer
}

// NewSSEServer creates a new SSE server instance
func NewSSEServer(mcpServer *server.MCPServer) *server.SSEServer {
	return server.NewSSEServer(mcpServer)
}

// RegisterMCPServerHooks registers the OnStart and OnStop hooks for the MCP server
func RegisterMCPServerHooks(lifecycle fx.Lifecycle, sseServer *server.SSEServer, logger log.Logger) {
	lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			go func() {
				addr := ":8087"
				logger.Info().Str("addr", addr).Msg("Starting MCP SSE server")
				if err := sseServer.Start(addr); err != nil {
					logger.Fatal().Err(err).Msg("MCP SSE server Start() failed")
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			logger.Info().Msg("Shutting down MCP server...")
			return nil
		},
	})
}

func helloHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	name, ok := request.Params.Arguments["name"].(string)
	if !ok {
		return nil, errors.New("name must be a string")
	}

	return mcp.NewToolResultText(fmt.Sprintf("Hello, %s!", name)), nil
}
