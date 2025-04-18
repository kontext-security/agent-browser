// Package handlers provides event handler functionality for MCP.
package handlers

import (
	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp/config"
)

// ConnectionStateManager defines the interface for connection state management
type ConnectionStateManager interface {
	SetConnectionState(url string, state models.ConnectionState)
	GetConnectionState(url string) models.ConnectionState
	ConnectWithRetry(remote config.RemoteMCPServer)
	UpdateServerTools(serverURL string, fetchedTools interface{})
	RefreshMCPServerTools()
}

// HandleServerAdded handles a ServerAddedEvent
func HandleServerAdded(event events.Event, manager ConnectionStateManager, logger log.Logger) {
	// Type assert to the specific event type
	addedEvent, ok := event.(*events.ServerAddedEvent)
	if !ok {
		logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in handleServerAdded")
		return
	}

	serverURL := addedEvent.Server.URL
	serverName := addedEvent.Server.Name
	serverID := addedEvent.Server.ID

	logger.Info().
		Str("url", serverURL).
		Str("name", serverName).
		Int64("id", serverID).
		Msg("Received ServerAddedEvent, attempting connection")

	// Start connection attempt
	remote := config.RemoteMCPServer{
		URL:  serverURL,
		Name: serverName,
		ID:   serverID,
	}

	go manager.ConnectWithRetry(remote)
}

// HandleServerRemoved handles a ServerRemovedEvent
func HandleServerRemoved(event events.Event, manager ConnectionStateManager, logger log.Logger, eventBus events.Bus) {
	// Type assert to the specific event type
	removedEvent, ok := event.(*events.ServerRemovedEvent)
	if !ok {
		logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in handleServerRemoved")
		return
	}

	logger.Info().
		Str("url", removedEvent.ServerURL).
		Int64("id", removedEvent.ServerID).
		Msg("Received ServerRemovedEvent, stopping connection")

	// Update server tools to remove the tools from this server
	manager.UpdateServerTools(removedEvent.ServerURL, nil)

	// Refresh server tools to update available tools
	manager.RefreshMCPServerTools()

	// Publish event to signal local tools changed
	logger.Info().Msg("Publishing LocalToolsRefreshedEvent after server removal.")
	eventBus.Publish(events.NewLocalToolsRefreshedEvent())
}

// HandleToolsProcessed handles a ToolsProcessedInDBEvent
func HandleToolsProcessed(event events.Event, manager ConnectionStateManager, logger log.Logger, eventBus events.Bus) {
	processedEvent, ok := event.(*events.ToolsProcessedInDBEvent)
	if !ok {
		logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in handleToolsProcessed")
		return
	}

	logger.Info().
		Int64("serverID", processedEvent.ServerID).
		Str("url", processedEvent.ServerURL).
		Msg("Received ToolsProcessedInDBEvent, refreshing MCP server tools.")

	// Refresh the tools served by the MCP server
	manager.RefreshMCPServerTools()

	// Publish event to signal that local tools might have changed
	logger.Info().Msg("Publishing LocalToolsRefreshedEvent after MCP server tool refresh.")
	eventBus.Publish(events.NewLocalToolsRefreshedEvent())
}

// PublishServerStateChange publishes a ServerStatusChangedEvent
func PublishServerStateChange(
	serverURL string,
	serverID int64,
	state models.ConnectionState,
	eventBus events.Bus,
	logger log.Logger,
) {
	// Determine error string for event
	var errStr *string
	if state == models.ConnectionStateFailed {
		errMsg := "connection failed"
		errStr = &errMsg
	}

	logger.Info().
		Str("url", serverURL).
		Int64("id", serverID).
		Str("state", string(state)).
		Msg("Publishing ServerStatusChangedEvent")

	// Publish event with the server ID
	eventBus.Publish(events.NewServerStatusChangedEvent(
		serverID,
		serverURL,
		state,
		errStr,
	))
}
