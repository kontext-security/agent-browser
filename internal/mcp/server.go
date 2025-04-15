// Package mcp implements the MCP server logic.
package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	mcpclient "github.com/co-browser/agent-browser/internal/mcp/client"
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

// ConnectionManager handles the lifecycle of remote MCP connections.
// It maintains two types of state:
//
// 1. Runtime State (in memory):
//   - Active connections to remote servers
//   - Currently available tools and their handlers
//   - Connection health states
//     This state is ephemeral and rebuilt on restart.
//
// 2. Persistent State (in database through API):
//   - Configured server list
//   - Historical tool registrations
//   - Server health status
//     This state persists across restarts.
type ConnectionManager struct {
	config    MCPServerConfig
	logger    log.Logger
	eventBus  events.Bus
	ctx       context.Context
	cancel    context.CancelFunc
	mcpServer *server.MCPServer
	mu        sync.RWMutex

	// Runtime state
	connStates         map[string]ConnectionState // URL -> State
	toolsByServer      map[string][]mcp.Tool      // URL -> Tools
	toolHandlers       map[string]*RemoteToolInfo // ToolName -> Info
	permanentlyRemoved map[string]bool            // URL -> bool (Tracks servers explicitly removed via API/event)
	started            bool
}

// NewConnectionManager creates a new ConnectionManager instance
func NewConnectionManager(config MCPServerConfig, logger log.Logger, eventBus events.Bus, mcpServer *server.MCPServer) *ConnectionManager {
	ctx, cancel := context.WithCancel(context.Background())
	return &ConnectionManager{
		config:             config,
		logger:             logger,
		eventBus:           eventBus,
		ctx:                ctx,
		cancel:             cancel,
		mcpServer:          mcpServer,
		connStates:         make(map[string]ConnectionState),
		toolsByServer:      make(map[string][]mcp.Tool),
		toolHandlers:       make(map[string]*RemoteToolInfo),
		permanentlyRemoved: make(map[string]bool),
	}
}

// MCPParams contains the parameters needed for MCP components
type MCPParams struct {
	fx.In

	Logger   log.Logger
	Config   MCPServerConfig
	EventBus events.Bus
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

	// Create connection manager first, passing the event bus
	connManager := NewConnectionManager(p.Config, p.Logger, p.EventBus, mcpServer)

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
	// Need a way to get initial server list without API client.
	// This function needs refactoring or the initial list needs to be passed differently.
	// For now, comment out tool aggregation part that relies on apiClient.
	/*
		ctx := context.Background()
		remoteTools, err := aggregateRemoteTools(ctx, p.Logger, p.APIClient)
		if err != nil {
			p.Logger.Error().Err(err).Msg("Failed to aggregate tools from remote servers")
			// Continue despite error - we'll retry connections later
		}

		// Add remote tools to our server
		if len(remoteTools) > 0 {
			servers, err := p.APIClient.ListMCPServers(ctx) // apiClient needed here!
			if err != nil {
				p.Logger.Error().Err(err).Msg("Failed to list servers for tool setup")
				// Continue with what we have
			} else {
				for _, remoteTool := range remoteTools {
					// Find the server URL for this tool
					remote, conn := findRemoteServerForTool(remoteTool.Name, servers)
					if remote == nil || conn == nil {
						p.Logger.Error().
							Str("tool", remoteTool.Name).
							Msg("Could not find server for tool")
						continue
					}

					// ... (rest of tool aggregation logic) ...

					// Add to connection manager and server
					connManager.toolHandlers[remoteTool.Name] = &RemoteToolInfo{
						Tool:      tool, // NOTE: This 'tool' is actually the outer loop variable, should be the newly created tool
						ServerURL: remote.URL,
						IsEnabled: true,
						HandlerFn: handler,
					}
					mcpServer.AddTool(tool, handler) // NOTE: Same variable issue here
				}
			}
		}
	*/
	p.Logger.Warn().Msg("Tool aggregation during startup is temporarily disabled due to apiClient removal. Tools will be added upon successful connection.")

	return MCPResult{
		Server:      mcpServer,
		SSEServer:   sseServer,
		ConnManager: connManager,
	}, nil
}

// RegisterMCPServerHooks registers the OnStart and OnStop hooks for the MCP server
type MCPHookParams struct {
	fx.In

	Lifecycle   fx.Lifecycle
	MCPServer   *server.MCPServer
	SSEServer   *server.SSEServer
	ConnManager *ConnectionManager
	Config      MCPServerConfig
	Logger      log.Logger
}

func RegisterMCPServerHooks(p MCPHookParams) {
	p.Lifecycle.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			// Start the connection manager
			p.ConnManager.Start()

			// Start the SSE server
			addr := fmt.Sprintf(":%d", p.Config.Port)
			go func() {
				p.Logger.Info().Str("addr", addr).Msg("Starting SSE server")
				if err := p.SSEServer.Start(addr); err != nil {
					p.Logger.Fatal().Err(err).Msg("SSE server failed")
				}
			}()

			return nil
		},
		OnStop: func(ctx context.Context) error {
			p.Logger.Info().Msg("Shutting down MCP server...")
			p.ConnManager.Stop()
			return p.SSEServer.Shutdown(ctx)
		},
	})
}

// MCPConnection represents a connection to a remote MCP server
type MCPConnection struct {
	client *mcpclient.SSEMCPClient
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
	// --- Step 1: Check for existing connection (read lock) ---
	connectionsMutex.RLock()
	existingConn, alreadyConnected := remoteConnections[remote.URL]
	connectionsMutex.RUnlock()

	if alreadyConnected && existingConn.ctx != nil && existingConn.ctx.Err() == nil {
		// Verify connection is actually healthy before reusing
		if existingConn.client != nil {
			// Use a short timeout for the health check
			checkCtx, checkCancel := context.WithTimeout(existingConn.ctx, 3*time.Second)
			toolsRequest := mcp.ListToolsRequest{}
			_, err := existingConn.client.ListTools(checkCtx, toolsRequest)
			checkCancel()
			if err == nil {
				logger.Debug().Str("url", remote.URL).Msg("Reusing existing healthy connection")
				return existingConn, nil
			}
			logger.Warn().Err(err).Str("url", remote.URL).Msg("Existing connection found but failed health check, proceeding to reconnect.")
		}
	}

	// --- Step 2: Establish NEW connection (no lock held) ---
	logger.Debug().Str("url", remote.URL).Msg("Creating new MCP client")
	mcpClient, err := mcpclient.NewSSEMCPClient(remote.URL)
	if err != nil {
		return nil, fmt.Errorf("failed to create client for %s: %w", remote.URL, err)
	}

	// Create new context derived from the parent context (e.g., cm.ctx)
	connCtx, baseCancel := context.WithCancel(ctx) // Get base cancel func
	// Create a logging wrapper for the cancel function
	cancel := func() {
		logger.Warn().Str("url", remote.URL).Msgf("!!! Cancel function for context %p called !!!", connCtx)
		// Optional: Print stack trace for debugging
		// debug.PrintStack()
		baseCancel() // Call the original cancel func
	}

	logger.Debug().Str("url", remote.URL).Msg("Starting new MCP client")
	if err := mcpClient.Start(connCtx); err != nil {
		cancel() // Clean up the new context if start fails
		return nil, fmt.Errorf("failed to start client: %w", err)
	}

	// Initialize the client
	logger.Debug().Str("url", remote.URL).Msg("Initializing new MCP client")
	initRequest := mcp.InitializeRequest{}
	initRequest.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	initRequest.Params.ClientInfo = mcp.Implementation{
		Name:    "cobrowser-agent",
		Version: "1.0.0",
	}
	if _, err := mcpClient.Initialize(connCtx, initRequest); err != nil {
		cancel()          // Clean up the new context
		mcpClient.Close() // Close the client
		return nil, fmt.Errorf("failed to initialize client: %w", err)
	}

	// Get initial tools list
	logger.Debug().Str("url", remote.URL).Msg("Listing tools from new MCP client")
	toolsRequest := mcp.ListToolsRequest{}
	toolsResult, err := mcpClient.ListTools(connCtx, toolsRequest)
	if err != nil {
		cancel()          // Clean up the new context
		mcpClient.Close() // Close the client
		return nil, fmt.Errorf("failed to list tools: %w", err)
	}

	// Create the new connection object using the wrapped cancel func
	newConn := &MCPConnection{
		client: mcpClient,
		url:    remote.URL,
		ctx:    connCtx,
		cancel: cancel, // Use the logging wrapper cancel func
		tools:  toolsResult.Tools,
	}

	// --- Step 3: Atomically swap connections (write lock) ---
	connectionsMutex.Lock()
	// Check again for existing connection that might have appeared
	// or use the one we found in Step 1 (existingConn).
	connToReplace, existsNow := remoteConnections[remote.URL]
	var oldConnToCleanup *MCPConnection // Store the connection needing cleanup
	if existsNow && connToReplace != nil {
		if connToReplace != newConn { // Ensure we don't cleanup the one we just created
			logger.Warn().Str("url", remote.URL).Msg("Marking existing connection (found during final swap) for cleanup.")
			oldConnToCleanup = connToReplace
		} else {
			logger.Warn().Str("url", remote.URL).Msg("New connection object was already in map during final swap? Not cleaning up.")
		}
	} else if alreadyConnected && existingConn != nil { // Use the one from Step 1 if none appeared
		if existingConn != newConn {
			logger.Info().Str("url", remote.URL).Msg("Marking previous connection (from step 1) for cleanup.")
			oldConnToCleanup = existingConn
		}
	}

	// Store the NEW connection in the map
	remoteConnections[remote.URL] = newConn
	connectionsMutex.Unlock() // Release lock BEFORE cleanup

	// --- Step 4: Cleanup old connection asynchronously (if necessary) ---
	if oldConnToCleanup != nil {
		go func(connToClose *MCPConnection) {
			logger.Info().Str("url", connToClose.url).Msg("Starting asynchronous cleanup of old connection...")
			// Add a small delay just in case, although ideally not needed now
			time.Sleep(50 * time.Millisecond)
			if connToClose.cancel != nil {
				logger.Info().Str("url", connToClose.url).Msg("Asynchronously cancelling old connection context.")
				connToClose.cancel()
			}
			if connToClose.client != nil {
				logger.Info().Str("url", connToClose.url).Msg("Asynchronously closing old connection client.")
				connToClose.client.Close()
			}
			logger.Info().Str("url", connToClose.url).Msg("Asynchronous cleanup of old connection finished.")
		}(oldConnToCleanup) // Pass the connection to the goroutine
	}

	logger.Info().
		Str("url", remote.URL).
		Int("tool_count", len(newConn.tools)).
		Msg("Successfully established and stored new MCP connection")

	return newConn, nil
}

// findRemoteServerForTool finds the remote server config for a tool
func findRemoteServerForTool(toolName string, servers []models.MCPServer) (*RemoteMCPServer, *MCPConnection) {
	connectionsMutex.RLock()
	defer connectionsMutex.RUnlock()

	for _, server := range servers {
		if conn, exists := remoteConnections[server.URL]; exists {
			for _, tool := range conn.getTools() {
				if tool.Name == toolName {
					remote := RemoteMCPServer{
						URL:  server.URL,
						Name: server.Name,
					}
					return &remote, conn
				}
			}
		}
	}
	return nil, nil
}

// aggregateRemoteTools connects to remote servers and collects their tools
func aggregateRemoteTools(ctx context.Context, logger log.Logger /*, apiClient *webclient.Client*/) ([]*mcp.Tool, error) {
	logger.Warn().Msg("aggregateRemoteTools is disabled due to apiClient removal.")
	return nil, nil // Return empty list
	/*
		var tools []*mcp.Tool

		// Get servers from API
		servers, err := apiClient.ListMCPServers(ctx) // This is the dependency
		if err != nil {
			return nil, fmt.Errorf("failed to list servers: %w", err)
		}

		// Connect to each server and collect tools
		for _, server := range servers {
			conn, err := connectToRemoteServer(ctx, logger, RemoteMCPServer{
				URL:  server.URL,
				Name: server.Name,
			})
			if err != nil {
				logger.Error().Err(err).Str("url", server.URL).Msg("Failed to connect to remote server")
				continue
			}

			// Get tools from this server
			serverTools := conn.getTools()
			for i := range serverTools {
				tools = append(tools, &serverTools[i])
			}
		}

		return tools, nil
	*/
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

	// Subscribe to server add/remove events - MOVED to RegisterEventSubscribers
	// cm.eventBus.Subscribe(events.ServerAdded, cm.handleServerAdded)
	// cm.eventBus.Subscribe(events.ServerRemoved, cm.handleServerRemoved)
	// cm.logger.Info().Msg("Subscribed to ServerAdded and ServerRemoved events")

	// Start health check routine
	go cm.healthCheckLoop()

	// Add a small initial delay to ensure web server is ready?
	// No longer strictly needed maybe, as we rely on events now.
	// time.Sleep(2 * time.Second)

	// Initial connection attempts for all servers in database - MOVED TO InitModule
	// ... (commented out code remains commented out) ...
	cm.logger.Info().Msg("ConnectionManager started. Waiting for ServerAdded events to connect.")
}

// RegisterEventSubscribers registers the ConnectionManager's handlers with the event bus.
// This should be called via fx.Invoke during application setup.
func RegisterEventSubscribers(bus events.Bus, cm *ConnectionManager, logger log.Logger) {
	logger.Info().Msg("Registering ConnectionManager event subscribers...")
	bus.Subscribe(events.ServerAdded, cm.handleServerAdded)
	bus.Subscribe(events.ServerRemoved, cm.handleServerRemoved)
	bus.Subscribe(events.ToolsProcessedInDB, cm.handleToolsProcessed)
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

	cm.logger.Info().Msg("Stopping ConnectionManager...")

	// Unsubscribe from events
	// TODO: Implement Unsubscribe in event bus if needed for dynamic managers
	// cm.eventBus.Unsubscribe(events.ServerAdded, cm.handleServerAdded)
	// cm.eventBus.Unsubscribe(events.ServerRemoved, cm.handleServerRemoved)
	// cm.logger.Info().Msg("Unsubscribed from server events")

	cm.cancel() // Signal background loops (like healthCheckLoop) to stop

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

// checkConnections verifies the health of all currently managed connections
func (cm *ConnectionManager) checkConnections() {
	connectionsMutex.RLock()
	urlsToCheck := make([]string, 0, len(remoteConnections))
	for url := range remoteConnections {
		urlsToCheck = append(urlsToCheck, url)
	}
	connectionsMutex.RUnlock()

	cm.logger.Debug().Int("count", len(urlsToCheck)).Msg("Starting health check for managed connections")

	for _, url := range urlsToCheck {
		connectionsMutex.RLock()
		conn, exists := remoteConnections[url]
		connectionsMutex.RUnlock()

		if !exists {
			cm.logger.Debug().Str("url", url).Msg("Connection removed during health check loop, skipping")
			continue // Connection might have been removed by an event handler
		}

		if conn.ctx.Err() != nil {
			cm.logger.Warn().
				Str("url", url).
				Msg("Connection context cancelled, triggering reconnect")
			go cm.connectWithRetry(RemoteMCPServer{URL: url}) // Name isn't strictly needed for reconnect
			continue
		}

		if !cm.isConnectionHealthy(conn) {
			cm.logger.Warn().
				Str("url", url).
				Msg("Connection unhealthy, triggering reconnect")
			go cm.connectWithRetry(RemoteMCPServer{URL: url}) // Name isn't strictly needed for reconnect
		}
	}
	cm.logger.Debug().Msg("Health check loop finished")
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

	cm.logger.Debug().Str("url", remote.URL).Msg("Starting connectWithRetry loop")

	for {
		// --- Check if permanently removed ---
		cm.mu.RLock()
		isRemoved := cm.permanentlyRemoved[remote.URL]
		cm.mu.RUnlock()
		if isRemoved {
			cm.logger.Info().Str("url", remote.URL).Msg("Server was permanently removed, stopping connectWithRetry loop.")
			return // Exit goroutine permanently
		}

		select {
		case <-cm.ctx.Done():
			cm.logger.Debug().Str("url", remote.URL).Msg("ConnectionManager context done, stopping connectWithRetry loop.")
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
			cm.logger.Debug().Str("url", remote.URL).Msg("Connection successful, monitoring context...")
			<-conn.ctx.Done()
			// Log why the context was done
			ctxErr := conn.ctx.Err()
			cm.logger.Warn().Err(ctxErr).Str("url", remote.URL).Msg("Connection context finished. Reason logged.")

			// --- Check again if permanently removed *after* disconnect ---
			cm.mu.RLock()
			isRemovedAfterDisconnect := cm.permanentlyRemoved[remote.URL]
			cm.mu.RUnlock()
			if isRemovedAfterDisconnect {
				cm.logger.Info().Str("url", remote.URL).Msg("Server was permanently removed while connected, stopping connectWithRetry loop after disconnect.")
				return // Exit goroutine permanently
			}

			cm.setConnectionState(remote.URL, StateDisconnected)
			cm.updateServerTools(remote.URL, nil)
		}
	}
}

// setConnectionState updates both runtime and persistent connection state
func (cm *ConnectionManager) setConnectionState(url string, state ConnectionState) {
	// Keep runtime state update
	cm.mu.Lock()
	cm.connStates[url] = state
	mcpConnectionsTotal.WithLabelValues(state.String()).Inc()
	cm.mu.Unlock() // Unlock early before potentially blocking on event bus

	// Determine the server ID - we don't have it directly anymore!
	// We need a way to map URL back to ID. This implies either:
	// 1. The ConnectionManager needs access to the server list/DB (bad coupling).
	// 2. Events need to carry the ID, or we rely on URL.
	// Let's assume for now the BackendService can handle mapping URL->ID if needed,
	// or that the event payload is sufficient. We need the ID for the event.
	// TODO: Find a way to get server ID from URL if necessary for the event.
	// For now, we'll publish without an ID, which might break the handler.

	// Find server ID (This is a hack, assumes server exists in DB, inefficient)
	// Ideally, the ConnectionManager would store the ID when a connection is added/managed.
	// Let's skip finding ID for now and rely on the event handler to potentially look it up by URL if needed.
	var serverID int64 = 0 // Placeholder - ID is unknown here!

	// Determine error string for event
	var errStr *string
	if state == StateFailed {
		// We don't have the specific connection error here anymore.
		// The calling context (connectWithRetry) has it.
		// We should ideally pass the error to setConnectionState.
		// For now, use a generic message.
		errMsg := "connection failed"
		errStr = &errMsg
	}

	cm.logger.Info().Str("url", url).Str("state", state.String()).Msg("Publishing ServerStatusChangedEvent")
	// Publish event instead of calling API
	cm.eventBus.Publish(events.NewServerStatusChangedEvent(serverID, url, models.ConnectionState(state.String()), errStr))

	// --- Remove API Client Call ---
	/*
		start := time.Now()
		defer func() {
			mcpAPILatency.WithLabelValues("set_connection_state").Observe(time.Since(start).Seconds())
		}()

		cm.mu.Lock()
		defer cm.mu.Unlock()

		// Update runtime state
		cm.connStates[url] = state
		mcpConnectionsTotal.WithLabelValues(state.String()).Inc()

		// Update persistent state through API
		servers, err := cm.apiClient.ListMCPServers(cm.ctx)
		if err != nil {
			cm.logger.Error().Err(err).Msg("Failed to list servers for state update")
			mcpAPIErrors.WithLabelValues("list_servers").Inc()
			return
		}

		// Find server by URL and update its state
		for _, server := range servers {
			if server.URL == url {
				var err error
				if state == StateFailed {
					err = fmt.Errorf("connection failed")
				}
				apiState := models.ConnectionState(state.String())
				if updateErr := cm.apiClient.UpdateServerStatus(cm.ctx, server.ID, apiState, err); updateErr != nil {
					cm.logger.Error().Err(updateErr).Msg("Failed to update server status")
					mcpAPIErrors.WithLabelValues("update_status").Inc()
				}
				break
			}
		}
	*/
}

// getConnectionState gets the current state of a connection
func (cm *ConnectionManager) getConnectionState(url string) ConnectionState {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.connStates[url]
}

// updateServerTools synchronizes tool state between runtime and persistent storage
func (cm *ConnectionManager) updateServerTools(serverURL string, fetchedTools []mcp.Tool) {
	// Keep runtime state update
	cm.mu.Lock()
	if fetchedTools == nil {
		delete(cm.toolsByServer, serverURL)
		mcpToolsTotal.WithLabelValues(serverURL).Set(0)
	} else {
		cm.toolsByServer[serverURL] = fetchedTools
		mcpToolsTotal.WithLabelValues(serverURL).Set(float64(len(fetchedTools)))
	}
	// Update MCP server tools needs to happen *after* the event is processed
	// cm.refreshMCPServerTools() // Move this or trigger via another event?
	cm.mu.Unlock() // Unlock before publishing

	// TODO: Need server ID again. How to get it?
	// Assuming BackendService can look up by URL for now.
	var serverID int64 = 0 // Placeholder

	// Convert mcp.Tool to models.Tool for the event
	// This requires mapping. Assuming direct mapping for now, might need adjustment.
	modelTools := make([]models.Tool, 0, len(fetchedTools))
	for _, ft := range fetchedTools {
		// Basic mapping - adjust if models differ significantly
		modelTools = append(modelTools, models.Tool{
			ExternalID:     ft.Name,  // Assuming ExternalID is the tool name from MCP lib
			SourceServerID: serverID, // Placeholder!
			Name:           ft.Name,
			Description:    ft.Description,
			// UpdatedAt/CreatedAt will be set by DB upsert
		})
	}

	cm.logger.Info().Str("server", serverURL).Int("toolCount", len(modelTools)).Msg("Publishing ToolsUpdatedEvent")
	// Publish event instead of calling API
	cm.eventBus.Publish(events.NewToolsUpdatedEvent(serverID, serverURL, modelTools))

	// TODO: Decide when/how cm.refreshMCPServerTools() should be called now.
	// Maybe the backend service publishes another event after DB update?
	// Or maybe ConnectionManager subscribes to its own published events? Less ideal.
	// For now, let's call it directly after publishing, but this is not quite right.

	/*
		Calling refreshMCPServerTools() immediately after publishing the ToolsUpdatedEvent
		means the internal MCP server's tool list is updated before the BackendService
		has necessarily finished processing the event and updating the database.
		This could lead to inconsistent states or potentially trigger other unintended
		actions that result in repeated connection/update cycles.

		Recommendation:
		The refreshMCPServerTools() call should be decoupled and triggered only after
		the BackendService confirms the database update for the tools is complete.
		This could be done by:
		1. The BackendService.HandleToolsUpdated method publishing a new event (e.g., ToolsProcessedInDBEvent).
		2. The ConnectionManager subscribing to this new event and calling refreshMCPServerTools() in its handler.
	*/
	// cm.mu.Lock() // REMOVE Call to refreshMCPServerTools
	// cm.refreshMCPServerTools() // REMOVE Call
	// cm.mu.Unlock() // REMOVE Call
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

// --- Event Handlers ---

// handleServerAdded is called when a ServerAddedEvent is received.
// It initiates a connection attempt to the newly added server.
func (cm *ConnectionManager) handleServerAdded(event events.Event) {
	// Type assert to the specific event type
	addedEvent, ok := event.(*events.ServerAddedEvent)
	if !ok {
		cm.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in handleServerAdded")
		return
	}

	serverURL := addedEvent.Server.URL
	serverName := addedEvent.Server.Name

	cm.logger.Info().
		Str("url", serverURL).
		Str("name", serverName).
		Msg("Received ServerAddedEvent, attempting connection")

	// --- Clear removal flag if it exists ---
	cm.mu.Lock()
	if _, exists := cm.permanentlyRemoved[serverURL]; exists {
		delete(cm.permanentlyRemoved, serverURL)
		cm.logger.Info().Str("url", serverURL).Msg("Cleared permanently removed flag due to server re-addition")
	}
	cm.mu.Unlock()

	// Check if we are already trying to connect or are connected to this URL
	connectionsMutex.RLock()
	_, connExists := remoteConnections[serverURL]
	connectionsMutex.RUnlock()

	if connExists {
		cm.logger.Info().
			Str("url", serverURL).
			Msg("Connection attempt already in progress or established for this server")
		return
	}

	// Start connection attempt in a goroutine
	remote := RemoteMCPServer{
		URL:  serverURL,
		Name: serverName,
		// Description is not in the event, but not strictly needed here
	}
	go cm.connectWithRetry(remote)
}

// handleServerRemoved is called when a ServerRemovedEvent is received.
// It gracefully stops the connection to the removed server.
func (cm *ConnectionManager) handleServerRemoved(event events.Event) {
	// Type assert to the specific event type
	removedEvent, ok := event.(*events.ServerRemovedEvent)
	if !ok {
		cm.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in handleServerRemoved")
		return
	}

	cm.logger.Info().
		Str("url", removedEvent.ServerURL).
		Int64("id", removedEvent.ServerID).
		Msg("Received ServerRemovedEvent, stopping connection")

	// --- Mark as permanently removed ---
	cm.mu.Lock()
	cm.permanentlyRemoved[removedEvent.ServerURL] = true
	cm.mu.Unlock()
	cm.logger.Info().Str("url", removedEvent.ServerURL).Msg("Marked server as permanently removed")

	// --- Stop Connection ---
	connectionsMutex.Lock()
	conn, exists := remoteConnections[removedEvent.ServerURL]
	if exists {
		delete(remoteConnections, removedEvent.ServerURL)
	}
	connectionsMutex.Unlock()

	if exists && conn != nil {
		// Cancel the connection context
		if conn.cancel != nil {
			conn.cancel()
		}
		// Close the underlying client
		if conn.client != nil {
			conn.client.Close()
		}
		cm.logger.Info().Str("url", removedEvent.ServerURL).Msg("Stopped connection for removed server")

		// --- Clean Up Tool Handlers ---
		cm.mu.Lock()
		cleanedCount := 0
		for name, info := range cm.toolHandlers {
			if info.ServerURL == removedEvent.ServerURL {
				delete(cm.toolHandlers, name)
				cleanedCount++
			}
		}
		cm.logger.Info().Str("url", removedEvent.ServerURL).Int("count", cleanedCount).Msg("Cleaned up tool handlers for removed server")
		cm.mu.Unlock()

		// --- Update State and Tools ---
		// Update state (marks disconnected in DB via API) - Now handled by event publisher? No, this is reacting to remove.
		// cm.setConnectionState(removedEvent.ServerURL, StateDisconnected) // Should not publish another event here. This removal is final.

		// Update tools (removes from cm.toolsByServer and calls refreshMCPServerTools)
		cm.mu.Lock() // Lock needed for refreshMCPServerTools
		if _, exists := cm.toolsByServer[removedEvent.ServerURL]; exists {
			delete(cm.toolsByServer, removedEvent.ServerURL)
			mcpToolsTotal.WithLabelValues(removedEvent.ServerURL).Set(0)
			cm.refreshMCPServerTools() // Refresh tools in MCP server
		}
		cm.mu.Unlock()

	} else {
		cm.logger.Info().Str("url", removedEvent.ServerURL).Msg("No active connection found for removed server")
	}
}

// handleToolsProcessed is called when the BackendService confirms tools have been processed in the DB.
// This is the correct time to refresh the tools exposed by this agent's MCP server.
func (cm *ConnectionManager) handleToolsProcessed(event events.Event) {
	processedEvent, ok := event.(*events.ToolsProcessedInDBEvent)
	if !ok {
		cm.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in handleToolsProcessed")
		return
	}

	cm.logger.Info().
		Int64("serverID", processedEvent.ServerID).
		Str("url", processedEvent.ServerURL).
		Msg("Received ToolsProcessedInDBEvent, refreshing MCP server tools.")

	// Now we refresh the tools served by *our* MCP server
	cm.mu.Lock()
	cm.refreshMCPServerTools()
	cm.mu.Unlock()
}

// refreshMCPServerTools rebuilds the runtime tool state.
// IMPORTANT: This function assumes the caller holds the cm.mu lock.
func (cm *ConnectionManager) refreshMCPServerTools() {
	start := time.Now()
	defer func() {
		mcpToolSyncLatency.WithLabelValues("refresh_tools").Observe(time.Since(start).Seconds())
	}()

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
