// Package mcp implements the MCP server logic.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"go.uber.org/fx"
)

// Version information
const (
	AgentName    = "CoBrowser Agent 🚀"
	AgentVersion = "1.0.0"
)

// Common errors that can occur during MCP operations
var (
	ErrToolUnavailable    = errors.New("tool is not available")
	ErrServerDisconnected = errors.New("server is disconnected")
	ErrNoConnection       = errors.New("no connection available")
)

// ConnectionState represents the state of a remote connection
type ConnectionState int

const (
	StateDisconnected ConnectionState = iota
	StateConnecting
	StateConnected
	StateFailed
)

// String returns a human-readable representation of the connection state
func (s ConnectionState) String() string {
	switch s {
	case StateDisconnected:
		return "disconnected"
	case StateConnecting:
		return "connecting"
	case StateConnected:
		return "connected"
	case StateFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// RemoteToolInfo tracks information about a tool from a remote server
type RemoteToolInfo struct {
	Tool      mcp.Tool
	ServerURL string
	IsEnabled bool
	HandlerFn func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error)
}

// ConnectionManager handles the lifecycle of remote MCP connections
type ConnectionManager struct {
	config        MCPServerConfig
	logger        log.Logger
	ctx           context.Context
	cancel        context.CancelFunc
	mcpServer     *server.MCPServer
	mu            sync.RWMutex
	connStates    map[string]ConnectionState
	toolsByServer map[string][]mcp.Tool      // URL -> Tools
	toolHandlers  map[string]*RemoteToolInfo // ToolName -> Info
	started       bool                       // Track if manager has been started
}

// NewConnectionManager creates a new ConnectionManager instance
func NewConnectionManager(config MCPServerConfig, logger log.Logger, mcpServer *server.MCPServer) *ConnectionManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &ConnectionManager{
		config:        config,
		logger:        logger,
		ctx:           ctx,
		cancel:        cancel,
		mcpServer:     mcpServer,
		connStates:    make(map[string]ConnectionState),
		toolsByServer: make(map[string][]mcp.Tool),
		toolHandlers:  make(map[string]*RemoteToolInfo),
	}
}

// MCPParams contains the parameters needed for MCP components
type MCPParams struct {
	fx.In

	Logger log.Logger
	Config MCPServerConfig
}

// MCPResult contains all MCP-related components that need to be provided to Fx
type MCPResult struct {
	fx.Out

	Server      *server.MCPServer
	SSEServer   *server.SSEServer
	ConnManager *ConnectionManager
}

// NewMCPComponents creates all MCP-related components
func NewMCPComponents(p MCPParams) (MCPResult, error) {
	// Create base MCP server
	mcpServer := server.NewMCPServer(
		AgentName,
		AgentVersion,
		server.WithToolCapabilities(true),
	)

	// Create connection manager first
	connManager := NewConnectionManager(p.Config, p.Logger, mcpServer)

	// Add demo tool through the connection manager
	tool := mcp.NewTool("hello_world",
		mcp.WithDescription("Say hello to someone"),
		mcp.WithString("name",
			mcp.Required(),
			mcp.Description("Name of the person to greet"),
		),
	)

	// Add local tool through connection manager to ensure proper tracking
	connManager.toolHandlers["hello_world"] = &RemoteToolInfo{
		Tool:      tool,
		ServerURL: "local",
		IsEnabled: true,
		HandlerFn: helloHandler,
	}
	mcpServer.AddTool(tool, helloHandler)

	// Create SSE server
	sseServer := server.NewSSEServer(mcpServer)

	// Connect to remote servers and aggregate tools
	ctx := context.Background()
	remoteTools, err := aggregateRemoteTools(ctx, p.Logger, p.Config)
	if err != nil {
		p.Logger.Error().Err(err).Msg("Failed to aggregate tools from remote servers")
		// Continue despite error - we'll retry connections later
	}

	// Add remote tools to our server
	for _, remoteTool := range remoteTools {
		// Find the server URL for this tool
		remote, _ := findRemoteServerForTool(remoteTool.Name, p.Config)
		if remote == nil {
			p.Logger.Error().
				Str("tool", remoteTool.Name).
				Msg("Could not find server for tool")
			continue
		}

		// Create a new tool with the same properties
		opts := []mcp.ToolOption{
			mcp.WithDescription(remoteTool.Description),
		}

		// Copy input schema properties and required fields
		if remoteTool.InputSchema.Properties != nil {
			for paramName, paramSchema := range remoteTool.InputSchema.Properties {
				paramMap, ok := paramSchema.(map[string]interface{})
				if !ok {
					p.Logger.Warn().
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
		p.Logger.Info().
			Str("tool", remoteTool.Name).
			Str("description", remoteTool.Description).
			Interface("input_schema", newTool.InputSchema).
			Msg("Adding remote tool to our server")

		// Capture the tool name and server URL for the closure
		toolName := remoteTool.Name
		serverURL := remote.URL

		// Add tool through connection manager to ensure proper tracking
		handler := connManager.createToolHandler(toolName, serverURL)
		connManager.toolHandlers[toolName] = &RemoteToolInfo{
			Tool:      newTool,
			ServerURL: serverURL,
			IsEnabled: true,
			HandlerFn: handler,
		}
		mcpServer.AddTool(newTool, handler)
	}

	// Update active tools to trigger initial notification
	var allTools []server.ServerTool
	for _, info := range connManager.toolHandlers {
		if info.IsEnabled {
			allTools = append(allTools, server.ServerTool{
				Tool:    info.Tool,
				Handler: info.HandlerFn,
			})
		}
	}
	mcpServer.SetTools(allTools...)

	// Start connection manager to handle tool updates
	go connManager.Start()

	return MCPResult{
		Server:      mcpServer,
		SSEServer:   sseServer,
		ConnManager: connManager,
	}, nil
}

// RegisterMCPServerHooks registers the OnStart and OnStop hooks for the MCP server
func RegisterMCPServerHooks(
	lifecycle fx.Lifecycle,
	mcpServer *server.MCPServer,
	sseServer *server.SSEServer,
	connManager *ConnectionManager,
	config MCPServerConfig,
	logger log.Logger,
) {
	lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			go func() {
				addr := fmt.Sprintf(":%d", config.Port)
				logger.Info().Str("addr", addr).Msg("Starting MCP SSE server")

				// Start connection manager
				connManager.Start()

				if err := sseServer.Start(addr); err != nil {
					logger.Fatal().Err(err).Msg("MCP SSE server Start() failed")
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			logger.Info().Msg("Shutting down MCP server...")

			// Stop connection manager
			connManager.Stop()

			return nil
		},
	})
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
			// Verify connection is actually healthy before reusing
			if existing.client != nil {
				toolsRequest := mcp.ListToolsRequest{}
				if _, err := existing.client.ListTools(existing.ctx, toolsRequest); err == nil {
					return existing, nil
				}
			}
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
			serverTools := conn.getTools()
			tools = append(tools, serverTools...)
			mu.Unlock()

			logger.Info().
				Str("url", remote.URL).
				Int("tool_count", len(serverTools)).
				Interface("tools", serverTools).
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

// Start begins managing connections and health checks
func (cm *ConnectionManager) Start() {
	cm.mu.Lock()
	if cm.started {
		cm.mu.Unlock()
		return
	}
	cm.started = true
	cm.mu.Unlock()

	// Start health check routine
	go cm.healthCheckLoop()

	// Initial connection attempts
	for _, remote := range cm.config.RemoteServers {
		go cm.connectWithRetry(remote)
	}
}

// Stop gracefully shuts down all connections
func (cm *ConnectionManager) Stop() {
	cm.mu.Lock()
	if !cm.started {
		cm.mu.Unlock()
		return
	}
	cm.started = false
	cm.mu.Unlock()

	cm.cancel()

	// Clean up all connections
	connectionsMutex.Lock()
	defer connectionsMutex.Unlock()

	for url, conn := range remoteConnections {
		if conn.cancel != nil {
			conn.cancel()
		}
		if conn.client != nil {
			conn.client.Close()
		}
		delete(remoteConnections, url)
	}
}

// healthCheckLoop periodically checks the health of all connections
func (cm *ConnectionManager) healthCheckLoop() {
	healthTicker := time.NewTicker(cm.config.HealthCheckInterval)
	heartbeatTicker := time.NewTicker(cm.config.HeartbeatInterval)
	defer func() {
		healthTicker.Stop()
		heartbeatTicker.Stop()
	}()

	for {
		select {
		case <-cm.ctx.Done():
			return
		case <-healthTicker.C:
			cm.checkConnections()
		case <-heartbeatTicker.C:
			cm.sendHeartbeat()
		}
	}
}

// sendHeartbeat sends a lightweight ping to keep connections alive
func (cm *ConnectionManager) sendHeartbeat() {
	connectionsMutex.RLock()
	defer connectionsMutex.RUnlock()

	for url, conn := range remoteConnections {
		if conn.client != nil {
			// Send a lightweight ping using ListTools
			ctx, cancel := context.WithTimeout(conn.ctx, cm.config.ConnectionTimeout)
			_, err := conn.client.ListTools(ctx, mcp.ListToolsRequest{})
			cancel()

			if err != nil {
				cm.logger.Debug().
					Err(err).
					Str("url", url).
					Msg("Heartbeat failed")
			} else {
				cm.logger.Debug().
					Str("url", url).
					Msg("Heartbeat successful")
			}
		}
	}
}

// checkConnections verifies the health of all connections
func (cm *ConnectionManager) checkConnections() {
	connectionsMutex.RLock()
	defer connectionsMutex.RUnlock()

	for url, conn := range remoteConnections {
		if conn.ctx.Err() != nil || !cm.isConnectionHealthy(conn) {
			cm.logger.Warn().
				Str("url", url).
				Msg("Connection unhealthy, triggering reconnect")

			// Find the corresponding remote server config
			for _, remote := range cm.config.RemoteServers {
				if remote.URL == url {
					go cm.connectWithRetry(remote)
					break
				}
			}
		}
	}
}

// isConnectionHealthy checks if a connection is working properly
func (cm *ConnectionManager) isConnectionHealthy(conn *MCPConnection) bool {
	// Use the existing connection context which has the session ID
	ctx, cancel := context.WithTimeout(conn.ctx, cm.config.ConnectionTimeout)
	defer cancel()

	// Use the same ListTools request as during initial connection
	toolsRequest := mcp.ListToolsRequest{}
	_, err := conn.client.ListTools(ctx, toolsRequest)
	if err != nil {
		cm.logger.Debug().
			Err(err).
			Str("url", conn.url).
			Msg("Health check failed")
		return false
	}

	cm.logger.Debug().
		Str("url", conn.url).
		Msg("Health check successful")
	return true
}

// connectWithRetry attempts to connect to a remote server with exponential backoff
func (cm *ConnectionManager) connectWithRetry(remote RemoteMCPServer) {
	backoff := time.Second
	maxBackoff := time.Minute * 5
	attempts := 0

	for {
		select {
		case <-cm.ctx.Done():
			return
		default:
			if attempts >= cm.config.MaxReconnectAttempts {
				cm.logger.Warn().
					Str("url", remote.URL).
					Int("attempts", attempts).
					Msg("Max reconnection attempts reached, taking longer pause")
				// Take a longer break after max attempts
				time.Sleep(maxBackoff)
				attempts = 0
				continue
			}

			cm.setConnectionState(remote.URL, StateConnecting)
			conn, err := connectToRemoteServer(cm.ctx, cm.logger, remote)
			if err != nil {
				attempts++
				cm.setConnectionState(remote.URL, StateFailed)
				cm.logger.Error().
					Err(err).
					Str("url", remote.URL).
					Dur("next_retry", backoff).
					Int("attempt", attempts).
					Int("max_attempts", cm.config.MaxReconnectAttempts).
					Msg("Connection failed")

				// Disable tools for this server
				cm.updateServerTools(remote.URL, nil)

				select {
				case <-cm.ctx.Done():
					return
				case <-time.After(backoff):
					backoff = min(backoff*2, maxBackoff)
					continue
				}
			}

			// Reset on successful connection
			attempts = 0
			backoff = time.Second
			cm.setConnectionState(remote.URL, StateConnected)

			// Update tools for this server
			cm.updateServerTools(remote.URL, conn.getTools())

			// Monitor connection
			<-conn.ctx.Done()
			cm.setConnectionState(remote.URL, StateDisconnected)
			cm.updateServerTools(remote.URL, nil)
		}
	}
}

// setConnectionState updates the state of a connection
func (cm *ConnectionManager) setConnectionState(url string, state ConnectionState) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.connStates[url] = state
}

// getConnectionState gets the current state of a connection
func (cm *ConnectionManager) getConnectionState(url string) ConnectionState {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.connStates[url]
}

// updateServerTools updates the available tools for a remote server
func (cm *ConnectionManager) updateServerTools(serverURL string, tools []mcp.Tool) {
	cm.mu.Lock()
	defer cm.mu.Unlock()

	// First, remove all existing tools for this server from our tracking
	if existingTools, ok := cm.toolsByServer[serverURL]; ok {
		for _, tool := range existingTools {
			if info, exists := cm.toolHandlers[tool.Name]; exists && info.ServerURL == serverURL {
				info.IsEnabled = false
				cm.logger.Debug().
					Str("tool", tool.Name).
					Str("server", serverURL).
					Msg("Disabled tool from server")
			}
		}
	}

	// Update tools list for this server
	if tools == nil {
		delete(cm.toolsByServer, serverURL)
	} else {
		cm.toolsByServer[serverURL] = tools
	}

	// Prepare the complete set of tools from all servers
	allTools := make([]server.ServerTool, 0)

	// First add our local tools (they should always be available)
	for name, info := range cm.toolHandlers {
		if info.ServerURL == "local" {
			allTools = append(allTools, server.ServerTool{
				Tool:    info.Tool,
				Handler: info.HandlerFn,
			})
			cm.logger.Debug().
				Str("tool", name).
				Msg("Added local tool to active set")
		}
	}

	// Add tools from all connected servers
	for serverURL, serverTools := range cm.toolsByServer {
		for _, tool := range serverTools {
			info, exists := cm.toolHandlers[tool.Name]
			if !exists {
				// Create new tool handler
				handler := cm.createToolHandler(tool.Name, serverURL)
				info = &RemoteToolInfo{
					Tool:      tool,
					ServerURL: serverURL,
					IsEnabled: true,
					HandlerFn: handler,
				}
				cm.toolHandlers[tool.Name] = info

				allTools = append(allTools, server.ServerTool{
					Tool:    tool,
					Handler: handler,
				})

				cm.logger.Info().
					Str("tool", tool.Name).
					Str("server", serverURL).
					Msg("Added new remote tool")
			} else if info.ServerURL == serverURL {
				// Re-enable existing tool
				info.IsEnabled = true
				allTools = append(allTools, server.ServerTool{
					Tool:    tool,
					Handler: info.HandlerFn,
				})
				cm.logger.Debug().
					Str("tool", tool.Name).
					Str("server", serverURL).
					Msg("Re-enabled remote tool")
			}
		}
	}

	// Update the MCP server's tool list atomically
	// This will trigger a single list_changed notification to all clients
	cm.logger.Info().
		Int("tool_count", len(allTools)).
		Msg("Updating MCP server tools")
	cm.mcpServer.SetTools(allTools...)

	// Log active tools summary
	var activeTools []string
	for _, info := range cm.toolHandlers {
		if info.IsEnabled {
			activeTools = append(activeTools, info.Tool.Name)
		}
	}
	cm.logger.Info().
		Strs("tools", activeTools).
		Int("total", len(activeTools)).
		Msg("Active tools updated")
}

// createToolHandler creates a new handler function for a tool
func (cm *ConnectionManager) createToolHandler(toolName string, serverURL string) func(context.Context, mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		// Check tool availability
		cm.mu.RLock()
		info, exists := cm.toolHandlers[toolName]
		if !exists {
			cm.mu.RUnlock()
			return nil, fmt.Errorf("%w: tool %s is not registered", ErrToolUnavailable, toolName)
		}
		if !info.IsEnabled {
			state := cm.getConnectionState(info.ServerURL)
			cm.mu.RUnlock()
			return nil, fmt.Errorf("%w: tool %s is unavailable (server %s is %s)",
				ErrToolUnavailable, toolName, info.ServerURL, state)
		}
		cm.mu.RUnlock()

		// Get connection
		connectionsMutex.RLock()
		conn, exists := remoteConnections[serverURL]
		connectionsMutex.RUnlock()
		if !exists {
			return nil, fmt.Errorf("%w: no connection for tool %s (server %s)",
				ErrNoConnection, toolName, serverURL)
		}

		// Check connection state
		state := cm.getConnectionState(serverURL)
		if state != StateConnected {
			return nil, fmt.Errorf("%w: server for tool %s is %s",
				ErrServerDisconnected, toolName, state)
		}

		// Execute tool call with timeout
		callCtx, cancel := context.WithTimeout(conn.ctx, 30*time.Second)
		defer cancel()

		result, err := conn.client.CallTool(callCtx, request)
		if err != nil {
			// Log error and trigger health check
			cm.logger.Error().
				Err(err).
				Str("tool", toolName).
				Str("server", serverURL).
				Msg("Tool call failed")

			// Trigger health check asynchronously
			go cm.checkConnections()

			return nil, fmt.Errorf("tool call failed: %w", err)
		}

		return result, nil
	}
}

func helloHandler(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	name, ok := request.Params.Arguments["name"].(string)
	if !ok {
		return nil, errors.New("name must be a string")
	}

	return mcp.NewToolResultText(fmt.Sprintf("Hello, %s!", name)), nil
}

// helper function for min duration
func min(a, b time.Duration) time.Duration {
	if a < b {
		return a
	}
	return b
}
