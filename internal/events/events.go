// Package events provides an event bus implementation for internal application events.
// It defines event types and structures for communication between components.
package events

import (
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
)

// EventType identifies the type of an event.
type EventType string

const (
	// ServerAdded is the event type for when a new server is added
	ServerAdded EventType = "server.added"
	// ServerRemoved is the event type for when a server is removed
	ServerRemoved EventType = "server.removed"
	// ToolsUpdated indicates tools for a specific server were updated
	ToolsUpdated EventType = "tools.updated"
	// ServerStatusChanged indicates the connection status of a server has changed
	ServerStatusChanged EventType = "server.status.changed"
	// ToolsProcessedInDB indicates that the backend service has finished processing tools from an update event.
	ToolsProcessedInDB EventType = "tools.processed.db"
	// LocalToolsRefreshed indicates the agent's own exposed toolset was potentially updated.
	LocalToolsRefreshed EventType = "local.tools.refreshed"
	// ServerDataUpdated signals that backend data relevant to the UI has changed.
	ServerDataUpdated EventType = "server.data.updated"
	// Add more event types as needed
)

// Event is the interface that all event types must implement.
type Event interface {
	Type() EventType
	Timestamp() time.Time
}

// baseEvent provides common fields for all events.
type baseEvent struct {
	eventType EventType
	timestamp time.Time
}

func newBaseEvent(eventType EventType) baseEvent {
	return baseEvent{
		eventType: eventType,
		timestamp: time.Now(),
	}
}

func (e baseEvent) Type() EventType      { return e.eventType }
func (e baseEvent) Timestamp() time.Time { return e.timestamp }

// --- Specific Event Structs ---

// ServerAddedEvent is published when a new MCP server is added.
type ServerAddedEvent struct {
	baseEvent
	Server models.MCPServer
}

// NewServerAddedEvent creates a new event for when a server is added
func NewServerAddedEvent(server models.MCPServer) *ServerAddedEvent {
	return &ServerAddedEvent{
		baseEvent: newBaseEvent(ServerAdded),
		Server:    server,
	}
}

// ServerRemovedEvent is published when an MCP server is removed.
type ServerRemovedEvent struct {
	baseEvent
	ServerID  int64
	ServerURL string // Include URL for potential listeners that don't have the ID cached
}

// NewServerRemovedEvent creates a new event for when a server is removed
func NewServerRemovedEvent(serverID int64, serverURL string) *ServerRemovedEvent {
	return &ServerRemovedEvent{
		baseEvent: newBaseEvent(ServerRemoved),
		ServerID:  serverID,
		ServerURL: serverURL,
	}
}

// ToolsUpdatedEvent is published when the updater successfully fetches and processes tools for a server.
type ToolsUpdatedEvent struct {
	baseEvent
	ServerID     int64
	ServerURL    string
	FetchedCount int
	Tools        []models.Tool
}

// NewToolsUpdatedEvent creates a new event for when tools are updated for a server
func NewToolsUpdatedEvent(serverID int64, serverURL string, tools []models.Tool) *ToolsUpdatedEvent {
	return &ToolsUpdatedEvent{
		baseEvent:    newBaseEvent(ToolsUpdated),
		ServerID:     serverID,
		ServerURL:    serverURL,
		FetchedCount: len(tools),
		Tools:        tools,
	}
}

// ServerStatusChangedEvent is published when an MCP server's connection status changes.
// This is typically triggered by the ConnectionManager detecting a change and updating the backend.
type ServerStatusChangedEvent struct {
	baseEvent
	ServerID  int64
	ServerURL string
	NewState  models.ConnectionState
	LastError *string
}

// NewServerStatusChangedEvent creates a new event for server status changes.
func NewServerStatusChangedEvent(serverID int64, serverURL string, newState models.ConnectionState, lastError *string) *ServerStatusChangedEvent {
	return &ServerStatusChangedEvent{
		baseEvent: newBaseEvent(ServerStatusChanged),
		ServerID:  serverID,
		ServerURL: serverURL,
		NewState:  newState,
		LastError: lastError,
	}
}

// --- NEW Event ---

// ToolsProcessedInDBEvent is published by the BackendService after it finishes processing tools from a ToolsUpdatedEvent.
// This signals the ConnectionManager that it's safe to update the internal MCP server's tool list.
type ToolsProcessedInDBEvent struct {
	baseEvent
	ServerID  int64
	ServerURL string // Include URL as ID might not be known to all potential future listeners
}

// NewToolsProcessedInDBEvent creates a new ToolsProcessedInDBEvent.
func NewToolsProcessedInDBEvent(serverID int64, serverURL string) *ToolsProcessedInDBEvent {
	return &ToolsProcessedInDBEvent{
		baseEvent: newBaseEvent(ToolsProcessedInDB),
		ServerID:  serverID,
		ServerURL: serverURL,
	}
}

// --- NEW Event for UI Updates ---

// ServerDataUpdatedEvent is published by the BackendService after any operation
// that changes data relevant to the UI (add, remove, status update, etc.).
type ServerDataUpdatedEvent struct {
	baseEvent
	// Add specific change details if needed later (e.g., ServerID, ChangeType)
}

// NewServerDataUpdatedEvent creates a new ServerDataUpdatedEvent.
func NewServerDataUpdatedEvent() *ServerDataUpdatedEvent {
	return &ServerDataUpdatedEvent{
		baseEvent: newBaseEvent(ServerDataUpdated),
	}
}

// LocalToolsRefreshedEvent is published by the ConnectionManager after refreshMCPServerTools completes.
// It signals that the list of tools exposed by this agent's MCP server may have changed.
type LocalToolsRefreshedEvent struct {
	baseEvent
	// Add fields if needed later, e.g., count of tools.
}

// NewLocalToolsRefreshedEvent creates a new LocalToolsRefreshedEvent.
func NewLocalToolsRefreshedEvent() *LocalToolsRefreshedEvent {
	return &LocalToolsRefreshedEvent{
		baseEvent: newBaseEvent(LocalToolsRefreshed),
	}
}
