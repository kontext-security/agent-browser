// Package backend provides backend service implementations.
package backend

import (
	"fmt"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/database"
	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log" // Import log
)

// Service defines the interface for backend operations.
// This interface abstracts the data storage and business logic.
type Service interface {
	// MCP Server Management
	AddMCPServer(name, url string) (*models.MCPServer, error)
	ListMCPServers() ([]models.MCPServer, error)
	GetMCPServer(id int64) (*models.MCPServer, error)
	RemoveMCPServer(id int64) error
	UpdateMCPServerStatus(id int64, state models.ConnectionState, errStr *string) error
	UpdateMCPServer(id int64, name, url string) (*models.MCPServer, error)

	// Tool Management
	ProcessFetchedTools(serverID int64, fetchedTools []models.FetchedTool) (added int, updated int, err error)

	// Other potential methods:
	// GetTool(id int64) (*models.Tool, error)
	// ListToolsByServer(serverID int64) ([]models.Tool, error)
	// UpdateMCPServer(id int64, name, url string) (*models.MCPServer, error) // Recommended for PUT /servers/:id
}

// Service provides backend operations for managing MCP servers and tools.
type service struct {
	db     database.DBInterface
	bus    events.Bus
	logger log.Logger // Inject logger
}

// NewService creates a new backend service instance.
func NewService(db database.DBInterface, bus events.Bus, logger log.Logger) Service { // Accept logger
	return &service{ // Return pointer
		db:     db,
		bus:    bus,
		logger: logger, // Store logger
	}
}

// AddMCPServer adds a new MCP server with the given name and URL.
// Returns the newly created server or an error if the operation fails.
func (s *service) AddMCPServer(name, url string) (*models.MCPServer, error) {
	if name == "" || url == "" {
		return nil, fmt.Errorf("server name and URL cannot be empty")
	}

	// Check if server with the same URL already exists
	existingByURL, err := s.db.GetServerByURL(url)
	if err != nil {
		s.logger.Error().Err(err).Str("url", url).Msg("Error checking for existing server URL")
		return nil, fmt.Errorf("failed to check for existing server URL: %w", err)
	}
	if existingByURL != nil {
		// Make error message match the test expectation
		return nil, fmt.Errorf("another MCP server with URL '%s' already exists (ID: %d)", url, existingByURL.ID)
	}

	id, err := s.db.AddServer(name, url)
	if err != nil {
		s.logger.Error().Err(err).Str("name", name).Str("url", url).Msg("Error adding server to DB")
		return nil, fmt.Errorf("failed to add server: %w", err)
	}
	s.logger.Info().Str("name", name).Str("url", url).Int64("id", id).Msg("Added MCP Server")
	newServer, err := s.db.GetServerByID(id)
	if err != nil || newServer == nil {
		s.logger.Error().Err(err).Int64("id", id).Msg("Error fetching newly added server")
		if newServer == nil {
			newServer = &models.MCPServer{ID: id, Name: name, URL: url}
		}
	} else {
		s.logger.Debug().Interface("server", newServer).Msg("Fetched new server for event")
	}
	s.bus.Publish(events.NewServerAddedEvent(*newServer))
	// Publish data update event for UI
	s.bus.Publish(events.NewServerDataUpdatedEvent())
	return newServer, nil
}

// RemoveMCPServer removes an MCP server with the specified ID.
// Returns an error if the server doesn't exist or if the operation fails.
func (s *service) RemoveMCPServer(id int64) error {
	server, err := s.db.GetServerByID(id)
	if err != nil {
		s.logger.Error().Err(err).Int64("id", id).Msg("Error fetching server for removal check")
		return fmt.Errorf("failed to check server existence: %w", err)
	}
	if server == nil {
		return fmt.Errorf("MCP server with ID %d not found", id)
	}
	serverURL := server.URL
	err = s.db.RemoveServer(id)
	if err != nil {
		s.logger.Error().Err(err).Int64("id", id).Msg("Error removing server from DB")
		return fmt.Errorf("failed to remove server: %w", err)
	}
	s.logger.Info().Str("name", server.Name).Str("url", serverURL).Int64("id", id).Msg("Removed MCP Server")
	s.bus.Publish(events.NewServerRemovedEvent(id, serverURL))
	// Publish data update event for UI
	s.bus.Publish(events.NewServerDataUpdatedEvent())
	return nil
}

// ListMCPServers returns a list of all MCP servers.
// Returns an error if the operation fails.
func (s *service) ListMCPServers() ([]models.MCPServer, error) {
	servers, err := s.db.ListServers()
	if err != nil {
		s.logger.Error().Err(err).Msg("Error listing servers from DB")
		return nil, fmt.Errorf("failed to list servers: %w", err)
	}
	return servers, nil
}

// GetMCPServer retrieves an MCP server by its ID.
// Returns the server or an error if it doesn't exist or if the operation fails.
func (s *service) GetMCPServer(id int64) (*models.MCPServer, error) {
	server, err := s.db.GetServerByID(id)
	if err != nil {
		s.logger.Error().Err(err).Int64("id", id).Msg("Error getting server from DB")
		return nil, fmt.Errorf("failed to get server: %w", err)
	}
	if server == nil {
		return nil, fmt.Errorf("MCP server with ID %d not found", id)
	}
	return server, nil
}

// ProcessFetchedTools takes a list of tools fetched from a remote server,
// upserts them into the database, and returns the count of added vs updated tools.
func (s *service) ProcessFetchedTools(serverID int64, fetchedTools []models.FetchedTool) (addedCount int, updatedCount int, err error) {
	hadError := false
	for _, ft := range fetchedTools {
		// Map FetchedTool to the database Tool model
		tool := models.Tool{
			ExternalID:     ft.ID,
			SourceServerID: serverID,
			Name:           ft.Name,
			Description:    ft.Description,
		}

		// Upsert the tool and check if it was added or updated
		wasAdded, upsertErr := s.db.UpsertTool(tool) // Correctly capture both return values
		if upsertErr != nil {
			s.logger.Error().Err(upsertErr).Str("externalID", ft.ID).Int64("serverID", serverID).Msg("Error upserting tool")
			hadError = true
			continue // Continue processing other tools
		}

		// Increment counts based on the result
		if wasAdded {
			addedCount++
		} else {
			updatedCount++
		}
	}

	if hadError {
		// Return counts calculated so far, but also signal an error occurred.
		err = fmt.Errorf("encountered errors while processing fetched tools for server ID %d", serverID)
		return addedCount, updatedCount, err
	}

	s.logger.Info().Int("fetched", len(fetchedTools)).Int("added", addedCount).Int("updated", updatedCount).Int64("serverID", serverID).Msg("Processed fetched tools")
	return addedCount, updatedCount, nil
}

// UpdateMCPServerStatus updates the status of an MCP server.
func (s *service) UpdateMCPServerStatus(id int64, state models.ConnectionState, errStr *string) error {
	now := time.Now()
	err := s.db.UpdateServerStatus(id, state, errStr, now) // Call DB method with state
	if err != nil {
		s.logger.Error().Err(err).Int64("id", id).Msg("Error updating status for server in DB")
		return fmt.Errorf("failed to update server status: %w", err)
	}

	// Publish the status change event - REMOVED - ConnectionManager publishes this now.
	// s.bus.Publish(events.NewServerStatusChangedEvent(id, state, errStr))
	s.logger.Debug().Int64("id", id).Str("state", string(state)).Msg("Updated server status in DB (event published by ConnectionManager)")

	// Publish data update event for UI AFTER DB update
	s.bus.Publish(events.NewServerDataUpdatedEvent())

	// Fetching the updated server is no longer strictly necessary just for publishing the event
	// updatedServer, getErr := s.db.GetServerByID(id)
	// if getErr != nil || updatedServer == nil {
	// 	s.logger.Warn().Err(getErr).Int64("id", id).Msg("Failed to fetch server after status update for event publishing")
	// } else {
	// 	s.logger.Debug().Int64("id", id).Str("state", string(state)).Msg("Updated server status")
	// }

	return nil
}

// UpdateMCPServer updates the name and URL of an existing MCP server.
func (s *service) UpdateMCPServer(id int64, name, url string) (*models.MCPServer, error) {
	if name == "" || url == "" {
		return nil, fmt.Errorf("server name and URL cannot be empty for update")
	}

	// Optional: Check if the new URL conflicts with another existing server
	existingByURL, err := s.db.GetServerByURL(url)
	if err != nil {
		s.logger.Error().Err(err).Str("url", url).Msg("Error checking for existing server URL during update")
		return nil, fmt.Errorf("failed to check for existing server URL during update: %w", err)
	}
	if existingByURL != nil && existingByURL.ID != id {
		return nil, fmt.Errorf("another MCP server with URL '%s' already exists (ID: %d)", url, existingByURL.ID)
	}

	err = s.db.UpdateServerDetails(id, name, url)
	if err != nil {
		s.logger.Error().Err(err).Int64("id", id).Str("name", name).Str("url", url).Msg("Error updating server details in DB")
		return nil, fmt.Errorf("failed to update server details: %w", err)
	}

	// Fetch the updated server details to return and publish
	updatedServer, err := s.db.GetServerByID(id)
	if err != nil || updatedServer == nil {
		s.logger.Error().Err(err).Int64("id", id).Msg("Error fetching updated server details after update")
		// Return the data we tried to set, even if fetching failed
		return &models.MCPServer{ID: id, Name: name, URL: url}, fmt.Errorf("server details updated, but failed to fetch confirmation: %w", err)
	}

	s.logger.Info().Int64("id", id).Str("newName", name).Str("newURL", url).Msg("Updated MCP Server Details")
	// s.bus.Publish(events.NewServerUpdatedEvent(*updatedServer)) // TODO: Define and use a ServerUpdatedEvent

	// Publish data update event for UI
	s.bus.Publish(events.NewServerDataUpdatedEvent())

	return updatedServer, nil
}

// --- Event Handlers ---

// HandleServerStatusChanged processes ServerStatusChangedEvent received from the event bus.
func (s *service) HandleServerStatusChanged(event events.Event) {
	statusEvent, ok := event.(*events.ServerStatusChangedEvent)
	if !ok {
		s.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in HandleServerStatusChanged")
		return
	}

	// Need to find the server ID from the URL if ID is 0 (publisher might not know it)
	serverID := statusEvent.ServerID
	if serverID == 0 {
		server, err := s.db.GetServerByURL(statusEvent.ServerURL)
		if err != nil {
			s.logger.Error().Err(err).Str("url", statusEvent.ServerURL).Msg("Error finding server by URL for status update event")
			return
		}
		if server == nil {
			s.logger.Warn().Str("url", statusEvent.ServerURL).Msg("Received status update event for unknown server URL")
			return
		}
		serverID = server.ID
		s.logger.Debug().Int64("serverID", serverID).Str("url", statusEvent.ServerURL).Msg("Mapped server URL to ID for status update event")
	}

	s.logger.Info().
		Int64("serverID", serverID).
		Str("url", statusEvent.ServerURL).
		Str("newState", string(statusEvent.NewState)).
		Msg("Handling ServerStatusChanged event")

	// Call the existing DB update method
	err := s.db.UpdateServerStatus(serverID, statusEvent.NewState, statusEvent.LastError, time.Now())
	if err != nil {
		s.logger.Error().Err(err).Int64("serverID", serverID).Msg("Failed to update DB from ServerStatusChangedEvent")
		// Note: We don't re-publish the event here to avoid loops.
	}
}

// HandleToolsUpdated processes ToolsUpdatedEvent received from the event bus.
func (s *service) HandleToolsUpdated(event events.Event) {
	toolsEvent, ok := event.(*events.ToolsUpdatedEvent)
	if !ok {
		s.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in HandleToolsUpdated")
		return
	}

	// Need to find the server ID from the URL if ID is 0
	serverID := toolsEvent.ServerID
	if serverID == 0 {
		server, err := s.db.GetServerByURL(toolsEvent.ServerURL)
		if err != nil {
			s.logger.Error().Err(err).Str("url", toolsEvent.ServerURL).Msg("Error finding server by URL for tools update event")
			return
		}
		if server == nil {
			s.logger.Warn().Str("url", toolsEvent.ServerURL).Msg("Received tools update event for unknown server URL")
			return
		}
		serverID = server.ID
		s.logger.Debug().Int64("serverID", serverID).Str("url", toolsEvent.ServerURL).Msg("Mapped server URL to ID for tools update event")
	}

	s.logger.Info().
		Int64("serverID", serverID).
		Str("url", toolsEvent.ServerURL).
		Int("toolCount", len(toolsEvent.Tools)).
		Msg("Handling ToolsUpdated event")

	// Process each tool using the DB upsert method
	addedCount := 0
	updatedCount := 0
	hadError := false
	for _, tool := range toolsEvent.Tools {
		// Ensure the SourceServerID is set correctly, as the event might have had 0
		tool.SourceServerID = serverID

		wasAdded, upsertErr := s.db.UpsertTool(tool)
		if upsertErr != nil {
			s.logger.Error().Err(upsertErr).Str("externalID", tool.ExternalID).Int64("serverID", serverID).Msg("Error upserting tool from ToolsUpdatedEvent")
			hadError = true
			continue // Continue processing other tools
		}
		if wasAdded {
			addedCount++
		} else {
			updatedCount++
		}
	}

	if hadError {
		s.logger.Warn().Int64("serverID", serverID).Msg("Encountered errors while processing tools from ToolsUpdatedEvent")
	}

	s.logger.Info().
		Int64("serverID", serverID).
		Int("added", addedCount).
		Int("updated", updatedCount).
		Msg("Finished processing ToolsUpdatedEvent")

	// Publish event to signal completion of DB processing for this server's tools
	if !hadError {
		s.logger.Info().Int64("serverID", serverID).Str("url", toolsEvent.ServerURL).Msg("Publishing ToolsProcessedInDBEvent")
		s.bus.Publish(events.NewToolsProcessedInDBEvent(serverID, toolsEvent.ServerURL))
	} else {
		s.logger.Warn().Int64("serverID", serverID).Msg("Skipping ToolsProcessedInDBEvent due to errors during tool upsert")
	}

	// Publish data update event for UI as tool list might have changed
	s.bus.Publish(events.NewServerDataUpdatedEvent())
}

// RegisterEventHandlers registers the necessary event handlers for the backend service.
// It performs a type assertion to access the unexported handler methods.
func RegisterEventHandlers(bus events.Bus, serviceInterface Service, logger log.Logger) {
	serviceImpl, ok := serviceInterface.(*service) // Type assertion to concrete *service
	if !ok {
		logger.Fatal().Msg("Backend service provided to RegisterEventHandlers is not of expected type *service")
		return // Or panic
	}

	logger.Info().Msg("Registering backend service event handlers...")
	bus.Subscribe(events.ServerStatusChanged, serviceImpl.HandleServerStatusChanged)
	bus.Subscribe(events.ToolsUpdated, serviceImpl.HandleToolsUpdated)
}
