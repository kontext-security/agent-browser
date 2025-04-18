// Package manager provides the ConnectionManager implementation.
package manager

import (
	"context"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/co-browser/agent-browser/internal/mcp/connection"
	"github.com/co-browser/agent-browser/internal/mcp/handlers"
	"github.com/co-browser/agent-browser/internal/mcp/health"
	"github.com/co-browser/agent-browser/internal/mcp/tools"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"github.com/prometheus/client_golang/prometheus"
)

// connectionInfo holds runtime state for a managed connection
type connectionInfo struct {
	State models.ConnectionState
	ID    int64
}

// ConnectionManager handles the lifecycle of remote MCP connections.
// It maintains two types of state:
//
// 1. Runtime State (in memory):
//   - Active connections to remote servers
//   - Currently available tools and their handlers
//   - Connection health states
//
// 2. Persistent State (in database through events):
//   - Configured server list
//   - Tool registrations
//   - Server health status
type ConnectionManager struct {
	// Configuration
	config    config.ServerConfig
	logger    log.Logger
	eventBus  events.Bus
	mcpServer *server.MCPServer

	// Metrics
	connectionsTotal *prometheus.GaugeVec
	toolsTotal       *prometheus.GaugeVec
	toolSyncLatency  *prometheus.HistogramVec

	// Context management
	ctx    context.Context
	cancel context.CancelFunc

	// Thread safety
	mu sync.RWMutex

	// Runtime state
	connections        map[string]*connectionInfo       // URL -> {State, ID}
	toolsByServer      map[string][]mcp.Tool            // URL -> Tools
	toolHandlers       map[string]*tools.RemoteToolInfo // ToolName -> Info
	permanentlyRemoved map[string]bool                  // URL -> bool (Tracks servers explicitly removed)
	started            bool
}

// New creates a new ConnectionManager instance
func New(
	cfg config.ServerConfig,
	logger log.Logger,
	eventBus events.Bus,
	mcpServer *server.MCPServer,
	connectionsTotal *prometheus.GaugeVec,
	toolsTotal *prometheus.GaugeVec,
	toolSyncLatency *prometheus.HistogramVec,
) *ConnectionManager {
	ctx, cancel := context.WithCancel(context.Background())

	return &ConnectionManager{
		// Configuration
		config:    cfg,
		logger:    logger,
		eventBus:  eventBus,
		mcpServer: mcpServer,

		// Metrics
		connectionsTotal: connectionsTotal,
		toolsTotal:       toolsTotal,
		toolSyncLatency:  toolSyncLatency,

		// Context management
		ctx:    ctx,
		cancel: cancel,

		// Runtime state
		connections:        make(map[string]*connectionInfo),
		toolsByServer:      make(map[string][]mcp.Tool),
		toolHandlers:       make(map[string]*tools.RemoteToolInfo),
		permanentlyRemoved: make(map[string]bool),
	}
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

	cm.logger.Info().Msg("ConnectionManager started. Waiting for ServerAdded events to connect.")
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

	// Signal background loops to stop
	cm.cancel()

	// Clean up all connections
	connection.CleanupConnections(cm.logger)
}

// GetToolHandlers returns the tool handlers map (used by function closures)
func (cm *ConnectionManager) GetToolHandlers() map[string]*tools.RemoteToolInfo {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	return cm.toolHandlers
}

// SetConnectionState updates both runtime and persistent connection state
func (cm *ConnectionManager) SetConnectionState(url string, state models.ConnectionState) {
	// Get the server ID from our internal state
	cm.mu.RLock()
	connInfo, exists := cm.connections[url]
	cm.mu.RUnlock()

	if !exists {
		cm.logger.Warn().Str("url", url).Str("state", string(state)).Msg("Attempted to set connection state for untracked URL")
		return
	}

	serverID := connInfo.ID

	// Update runtime state
	cm.mu.Lock()
	connInfo.State = state
	cm.connectionsTotal.WithLabelValues(string(state)).Inc()
	cm.mu.Unlock()

	// Publish state change event
	handlers.PublishServerStateChange(
		url,
		serverID,
		state,
		cm.eventBus,
		cm.logger,
	)
}

// GetConnectionState gets the current state of a connection
func (cm *ConnectionManager) GetConnectionState(url string) models.ConnectionState {
	cm.mu.RLock()
	defer cm.mu.RUnlock()
	if info, exists := cm.connections[url]; exists {
		return info.State
	}
	return models.ConnectionStateDisconnected // Default to disconnected if not tracked
}

// HandleServerAdded handles the ServerAdded event
func (cm *ConnectionManager) HandleServerAdded(event events.Event) {
	// Type assert to the specific event type
	addedEvent, ok := event.(*events.ServerAddedEvent)
	if !ok {
		cm.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in HandleServerAdded")
		return
	}

	serverURL := addedEvent.Server.URL
	serverName := addedEvent.Server.Name
	serverID := addedEvent.Server.ID

	cm.logger.Info().
		Str("url", serverURL).
		Str("name", serverName).
		Int64("id", serverID).
		Msg("Received ServerAddedEvent, attempting connection")

	// --- Store connection info (including ID) and clear removal flag ---
	cm.mu.Lock()
	if _, exists := cm.permanentlyRemoved[serverURL]; exists {
		delete(cm.permanentlyRemoved, serverURL)
		cm.logger.Info().Str("url", serverURL).Msg("Cleared permanently removed flag due to server re-addition")
	}
	// Initialize connection state if not already present
	if _, exists := cm.connections[serverURL]; !exists {
		cm.connections[serverURL] = &connectionInfo{ID: serverID, State: models.ConnectionStateDisconnected}
		cm.logger.Debug().Str("url", serverURL).Int64("id", serverID).Msg("Initialized connection info map entry")
	} else {
		// Update ID just in case (should be consistent)
		cm.connections[serverURL].ID = serverID
	}
	cm.mu.Unlock()

	// Check if we are already trying to connect or are connected to this URL
	connection.ConnectionsMutex.RLock()
	_, connExists := connection.RemoteConnections[serverURL]
	connection.ConnectionsMutex.RUnlock()

	if connExists {
		cm.logger.Info().
			Str("url", serverURL).
			Msg("Connection attempt already in progress or established for this server")
		return
	}

	// Start connection attempt in a goroutine
	remote := config.RemoteMCPServer{
		URL:  serverURL,
		Name: serverName,
		ID:   serverID,
	}
	go cm.ConnectWithRetry(remote)
}

// HandleServerRemoved handles the ServerRemoved event
func (cm *ConnectionManager) HandleServerRemoved(event events.Event) {
	// Type assert to the specific event type
	removedEvent, ok := event.(*events.ServerRemovedEvent)
	if !ok {
		cm.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in HandleServerRemoved")
		return
	}

	cm.logger.Info().
		Str("url", removedEvent.ServerURL).
		Int64("id", removedEvent.ServerID).
		Msg("Received ServerRemovedEvent, stopping connection")

	// --- Mark as permanently removed and remove from connections map ---
	cm.mu.Lock()
	cm.permanentlyRemoved[removedEvent.ServerURL] = true
	delete(cm.connections, removedEvent.ServerURL) // Remove from our state map
	cm.mu.Unlock()
	cm.logger.Info().Str("url", removedEvent.ServerURL).Msg("Marked server as permanently removed and cleaned connection state")

	// --- Stop Connection ---
	connection.ConnectionsMutex.Lock()
	conn, exists := connection.RemoteConnections[removedEvent.ServerURL]
	if exists {
		delete(connection.RemoteConnections, removedEvent.ServerURL)
	}
	connection.ConnectionsMutex.Unlock()

	if exists && conn != nil {
		// Cancel the connection context
		if conn.Cancel != nil {
			conn.Cancel()
		}
		// Close the underlying client
		if conn.Client != nil {
			conn.Client.Close()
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

		// --- Update Tools (removes from cm.toolsByServer) ---
		cm.mu.Lock() // Lock needed for map access
		if _, toolsExist := cm.toolsByServer[removedEvent.ServerURL]; toolsExist {
			delete(cm.toolsByServer, removedEvent.ServerURL)
			cm.toolsTotal.WithLabelValues(removedEvent.ServerURL).Set(0)
			// Refreshing the MCP server tools MUST happen after removal
			cm.logger.Info().Msg("Triggering local MCP tool refresh after server removal.")
			cm.RefreshMCPServerTools()
			cm.mu.Unlock() // Unlock before publishing event

			// Publish event to signal local tools changed
			cm.logger.Info().Msg("Publishing LocalToolsRefreshedEvent after server removal.")
			cm.eventBus.Publish(events.NewLocalToolsRefreshedEvent())

		} else {
			cm.mu.Unlock() // Ensure unlock even if tools didn't exist
		}

	} else {
		cm.logger.Info().Str("url", removedEvent.ServerURL).Msg("No active connection found for removed server")
	}
}

// HandleToolsProcessed handles the ToolsProcessedInDB event
func (cm *ConnectionManager) HandleToolsProcessed(event events.Event) {
	processedEvent, ok := event.(*events.ToolsProcessedInDBEvent)
	if !ok {
		cm.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in HandleToolsProcessed")
		return
	}

	cm.logger.Info().
		Int64("serverID", processedEvent.ServerID).
		Str("url", processedEvent.ServerURL).
		Msg("Received ToolsProcessedInDBEvent, refreshing MCP server tools.")

	// Check if this server is currently connected before refreshing tools
	cm.mu.RLock()
	connInfo, hasConn := cm.connections[processedEvent.ServerURL]
	isConnected := hasConn && connInfo.State == models.ConnectionStateConnected
	cm.mu.RUnlock()

	if !isConnected {
		cm.logger.Debug().
			Str("url", processedEvent.ServerURL).
			Msg("Server is not connected, skipping tool refresh")

		// Even if not connected, we need to remove any remaining tools from this server
		// to ensure Cursor client updates properly
		cm.mu.Lock()
		// Clear any tools that might be left from this server
		for name, info := range cm.toolHandlers {
			if info.ServerURL == processedEvent.ServerURL {
				info.IsEnabled = false
				cm.logger.Debug().
					Str("url", processedEvent.ServerURL).
					Str("tool", name).
					Msg("Disabling tool from disconnected server")
			}
		}
		// Force a refresh of the MCP server tools to remove disabled tools
		cm.RefreshMCPServerTools()
		cm.mu.Unlock()

		// Signal that tools changed
		cm.logger.Info().Msg("Publishing LocalToolsRefreshedEvent to update Cursor after disconnection.")
		cm.eventBus.Publish(events.NewLocalToolsRefreshedEvent())
		return
	}

	// Now we refresh the tools served by *our* MCP server
	var changedTools bool
	cm.mu.Lock()
	// We need to refresh tools regardless since we can't easily check if anything changed
	cm.RefreshMCPServerTools()
	changedTools = true // Conservative approach - assume tools changed
	cm.mu.Unlock()

	// Only publish if tools changed
	if changedTools {
		// Publish event to signal that local tools might have changed
		cm.logger.Info().Msg("Publishing LocalToolsRefreshedEvent after MCP server tool refresh.")
		cm.eventBus.Publish(events.NewLocalToolsRefreshedEvent())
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
			health.SendHeartbeat(cm.config, cm.logger)
		}
	}
}

// checkConnections verifies the health of all currently managed connections
func (cm *ConnectionManager) checkConnections() {
	connection.ConnectionsMutex.RLock()
	urlsToCheck := make([]string, 0, len(connection.RemoteConnections))
	for url := range connection.RemoteConnections {
		urlsToCheck = append(urlsToCheck, url)
	}
	connection.ConnectionsMutex.RUnlock()

	cm.logger.Debug().Int("count", len(urlsToCheck)).Msg("Starting health check for managed connections")

	for _, url := range urlsToCheck {
		connection.ConnectionsMutex.RLock()
		conn, exists := connection.RemoteConnections[url]
		connection.ConnectionsMutex.RUnlock()

		if !exists {
			cm.logger.Debug().Str("url", url).Msg("Connection removed during health check loop, skipping")
			continue // Connection might have been removed by an event handler
		}

		if conn.Ctx.Err() != nil {
			cm.logger.Warn().
				Str("url", url).
				Msg("Connection context cancelled, triggering reconnect")
			go cm.ConnectWithRetry(config.RemoteMCPServer{URL: url})
			continue
		}

		if !health.IsConnectionHealthy(conn, cm.config.ConnectionTimeout, cm.logger) {
			cm.logger.Warn().
				Str("url", url).
				Msg("Connection unhealthy, triggering reconnect")
			go cm.ConnectWithRetry(config.RemoteMCPServer{URL: url})
		}
	}
	cm.logger.Debug().Msg("Health check loop finished")
}

// ConnectWithRetry attempts to connect to a remote server with exponential backoff
func (cm *ConnectionManager) ConnectWithRetry(remote config.RemoteMCPServer) {
	backoff := time.Second
	maxBackoff := time.Minute * 5
	attempts := 0
	maxAttempts := cm.config.MaxReconnectAttempts

	// Set connecting state just once at the start
	cm.SetConnectionState(remote.URL, models.ConnectionStateConnecting)
	cm.logger.Debug().Str("url", remote.URL).Msg("Starting connectWithRetry loop")

	// Track consecutive failures to avoid generating redundant events
	consecutiveFailures := 0
	maxConsecutiveFailures := 3 // Only send events for the first N failures

	for {
		// --- Check if permanently removed ---
		cm.mu.RLock()
		isRemoved := cm.permanentlyRemoved[remote.URL]
		cm.mu.RUnlock()
		if isRemoved {
			cm.logger.Info().Str("url", remote.URL).Msg("Server was permanently removed, stopping connectWithRetry loop.")
			return // Exit goroutine permanently
		}

		// Check if the manager's context is done
		select {
		case <-cm.ctx.Done():
			cm.logger.Debug().Str("url", remote.URL).Msg("ConnectionManager context done, stopping connectWithRetry loop.")
			return
		default:
			if attempts >= maxAttempts {
				cm.logger.Warn().
					Str("url", remote.URL).
					Int("attempts", attempts).
					Msg("Max reconnection attempts reached, taking longer pause")
				// Take a longer break after max attempts
				time.Sleep(maxBackoff)
				attempts = 0
				continue
			}

			// Don't repeatedly set to connecting state
			if attempts == 0 {
				cm.SetConnectionState(remote.URL, models.ConnectionStateConnecting)
			}

			conn, err := connection.ConnectToRemoteServer(cm.ctx, cm.logger, remote)
			if err != nil {
				attempts++
				consecutiveFailures++

				// Only update tools & state for first few failures to reduce event churn
				if consecutiveFailures <= maxConsecutiveFailures {
					cm.SetConnectionState(remote.URL, models.ConnectionStateFailed)
					cm.logger.Error().
						Err(err).
						Str("url", remote.URL).
						Dur("next_retry", backoff).
						Int("attempt", attempts).
						Int("max_attempts", maxAttempts).
						Msg("Connection failed")

					// Disable tools for this server on first failure
					if consecutiveFailures == 1 {
						cm.mu.Lock()
						cm.updateServerToolsInternal(remote.URL, nil)
						cm.mu.Unlock()
					}
				} else if consecutiveFailures%10 == 0 {
					// Log at debug level every 10 failures after the initial set
					cm.logger.Debug().
						Err(err).
						Str("url", remote.URL).
						Dur("next_retry", backoff).
						Int("attempt", attempts).
						Int("consecutive_failures", consecutiveFailures).
						Msg("Still trying to connect...")
				}

				select {
				case <-cm.ctx.Done():
					return
				case <-time.After(backoff):
					backoff = health.Min(backoff*2, maxBackoff)
					continue
				}
			}

			// Reset failure counters on successful connection
			attempts = 0
			consecutiveFailures = 0
			backoff = time.Second

			// Set connected state
			cm.SetConnectionState(remote.URL, models.ConnectionStateConnected)

			// Update tools for this server
			cm.mu.Lock()
			cm.updateServerToolsInternal(remote.URL, conn.GetTools())
			cm.mu.Unlock()

			// Monitor connection
			cm.logger.Debug().Str("url", remote.URL).Msg("Connection successful, monitoring context...")
			<-conn.Ctx.Done()
			// Log why the context was done
			ctxErr := conn.Ctx.Err()
			cm.logger.Warn().Err(ctxErr).Str("url", remote.URL).Msg("Connection context finished. Reason logged.")

			// --- Check again if permanently removed *after* disconnect ---
			cm.mu.RLock()
			isRemovedAfterDisconnect := cm.permanentlyRemoved[remote.URL]
			cm.mu.RUnlock()
			if isRemovedAfterDisconnect {
				cm.logger.Info().Str("url", remote.URL).Msg("Server was permanently removed while connected, stopping connectWithRetry loop after disconnect.")
				return // Exit goroutine permanently
			}

			cm.SetConnectionState(remote.URL, models.ConnectionStateDisconnected)
			cm.mu.Lock()
			cm.updateServerToolsInternal(remote.URL, nil)
			cm.mu.Unlock()
		}
	}
}

// updateServerToolsInternal updates server tools without locking - it assumes the caller holds the lock
// IMPORTANT: This function assumes the caller holds the cm.mu lock.
func (cm *ConnectionManager) updateServerToolsInternal(serverURL string, fetchedTools interface{}) {
	// Get the server ID from our internal state
	connInfo, exists := cm.connections[serverURL]
	if !exists {
		cm.logger.Warn().Str("url", serverURL).Msg("Attempted to update tools for untracked URL")
		return
	}
	serverID := connInfo.ID

	// Convert interface{} to []mcp.Tool if not nil
	var toolList []mcp.Tool
	if fetchedTools != nil {
		var ok bool
		toolList, ok = fetchedTools.([]mcp.Tool)
		if !ok {
			cm.logger.Error().Str("url", serverURL).Msg("Failed to convert fetchedTools to []mcp.Tool")
			return
		}
	}

	// Update runtime tool state
	if fetchedTools == nil {
		delete(cm.toolsByServer, serverURL)
		cm.toolsTotal.WithLabelValues(serverURL).Set(0)
	} else {
		cm.toolsByServer[serverURL] = toolList
		cm.toolsTotal.WithLabelValues(serverURL).Set(float64(len(toolList)))
	}

	// Convert mcp.Tool to models.Tool for the event
	modelTools := make([]models.Tool, 0, len(toolList))
	for _, ft := range toolList {
		modelTools = append(modelTools, models.Tool{
			ExternalID:     ft.Name,
			SourceServerID: serverID,
			Name:           ft.Name,
			Description:    ft.Description,
		})
	}

	cm.logger.Info().Str("server", serverURL).Int64("id", serverID).Int("toolCount", len(modelTools)).Msg("Publishing ToolsUpdatedEvent")
	// Publish event with the server ID
	cm.eventBus.Publish(events.NewToolsUpdatedEvent(serverID, serverURL, modelTools))
}

// UpdateServerTools synchronizes tool state between runtime and persistent storage
func (cm *ConnectionManager) UpdateServerTools(serverURL string, fetchedTools interface{}) {
	cm.mu.Lock()
	defer cm.mu.Unlock()
	cm.updateServerToolsInternal(serverURL, fetchedTools)
}

// RefreshMCPServerTools rebuilds the runtime tool state.
// IMPORTANT: This function assumes the caller holds the cm.mu lock.
func (cm *ConnectionManager) RefreshMCPServerTools() {
	start := time.Now()
	defer func() {
		cm.toolSyncLatency.WithLabelValues("refresh_tools").Observe(time.Since(start).Seconds())
	}()

	// Get the current connection states for reference
	connectionStates := make(map[string]models.ConnectionState)
	for url, info := range cm.connections {
		connectionStates[url] = info.State
	}

	// First, mark all tools as disabled to start fresh
	for _, info := range cm.toolHandlers {
		info.IsEnabled = false
	}

	// Prepare the complete set of tools from all servers
	allTools := make([]server.ServerTool, 0)
	activeToolCount := 0

	// First add our local tools (they should always be available)
	for name, info := range cm.toolHandlers {
		if info.ServerURL == "local" {
			info.IsEnabled = true
			allTools = append(allTools, server.ServerTool{
				Tool:    info.Tool,
				Handler: info.HandlerFn,
			})
			activeToolCount++
			cm.logger.Debug().
				Str("tool", name).
				Msg("Added local tool to active set")
		}
	}

	// Add tools from all connected servers - only if the server is actually connected
	for serverURL, serverTools := range cm.toolsByServer {
		// Skip tools from disconnected servers
		state, exists := connectionStates[serverURL]
		if !exists || state != models.ConnectionStateConnected {
			// This server is disconnected or failed - skip its tools
			cm.logger.Debug().
				Str("server", serverURL).
				Str("state", string(state)).
				Int("tool_count", len(serverTools)).
				Msg("Skipping tools from non-connected server")
			continue
		}

		for _, tool := range serverTools {
			info, exists := cm.toolHandlers[tool.Name]
			if !exists {
				// Create new tool handler
				handler := cm.createToolHandler(tool.Name, serverURL)
				info = &tools.RemoteToolInfo{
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
				activeToolCount++

				cm.logger.Info().
					Str("tool", tool.Name).
					Str("server", serverURL).
					Msg("Added new remote tool")
			} else if info.ServerURL == serverURL {
				// Re-enable existing tool since server is connected
				info.IsEnabled = true
				allTools = append(allTools, server.ServerTool{
					Tool:    tool,
					Handler: info.HandlerFn,
				})
				activeToolCount++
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
		Int("tool_count", activeToolCount).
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
	return tools.CreateToolHandler(
		toolName,
		serverURL,
		func(url string) models.ConnectionState { return cm.GetConnectionState(url) },
		func() map[string]*tools.RemoteToolInfo { return cm.GetToolHandlers() },
		cm.checkConnections,
	)
}
