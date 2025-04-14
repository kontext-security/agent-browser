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
	FetchedCount int // How many tools were in the fetched list (can be 0)
	// TODO: Optionally include added/updated counts if ProcessFetchedTools can return them
	// TODO: Optionally include list of changed tool IDs/names?
}

// NewToolsUpdatedEvent creates a new event for when tools are updated for a server
func NewToolsUpdatedEvent(serverID int64, fetchedCount int) *ToolsUpdatedEvent {
	return &ToolsUpdatedEvent{
		baseEvent:    newBaseEvent(ToolsUpdated),
		ServerID:     serverID,
		FetchedCount: fetchedCount,
	}
}

// ServerStatusChangedEvent is published when an MCP server's connection status changes.
// This is typically triggered by the ConnectionManager detecting a change and updating the backend.
type ServerStatusChangedEvent struct {
	baseEvent
	ServerID  int64
	NewState  models.ConnectionState // The new state (connected, disconnected, failed)
	LastError *string                // Optional error message if state is 'failed'
}

// NewServerStatusChangedEvent creates a new event for server status changes.
func NewServerStatusChangedEvent(serverID int64, newState models.ConnectionState, lastError *string) *ServerStatusChangedEvent {
	return &ServerStatusChangedEvent{
		baseEvent: newBaseEvent(ServerStatusChanged),
		ServerID:  serverID,
		NewState:  newState,
		LastError: lastError,
	}
}
