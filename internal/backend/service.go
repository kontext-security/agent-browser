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

// Service provides backend operations for managing MCP servers and tools.
type Service struct {
	db     database.DBInterface
	bus    events.Bus
	logger log.Logger // Inject logger
}

// NewService creates a new backend service instance.
func NewService(db database.DBInterface, bus events.Bus, logger log.Logger) Service { // Accept logger
	return Service{
		db:     db,
		bus:    bus,
		logger: logger, // Store logger
	}
}

// AddMCPServer adds a new MCP server with the given name and URL.
// Returns the newly created server or an error if the operation fails.
func (s *Service) AddMCPServer(name, url string) (*models.MCPServer, error) {
	if name == "" || url == "" {
		return nil, fmt.Errorf("server name and URL cannot be empty")
	}
	existing, err := s.db.GetServerByURL(url)
	if err != nil {
		s.logger.Error().Err(err).Str("url", url).Msg("Error checking for existing server URL")
		return nil, fmt.Errorf("failed to check for existing server: %w", err)
	}
	if existing != nil {
		return nil, fmt.Errorf("MCP server with URL '%s' already exists", url)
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
	return newServer, nil
}

// RemoveMCPServer removes an MCP server with the specified ID.
// Returns an error if the server doesn't exist or if the operation fails.
func (s *Service) RemoveMCPServer(id int64) error {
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
	return nil
}

// ListMCPServers returns a list of all MCP servers.
// Returns an error if the operation fails.
func (s *Service) ListMCPServers() ([]models.MCPServer, error) {
	servers, err := s.db.ListServers()
	if err != nil {
		s.logger.Error().Err(err).Msg("Error listing servers from DB")
		return nil, fmt.Errorf("failed to list servers: %w", err)
	}
	return servers, nil
}

// GetMCPServer retrieves an MCP server by its ID.
// Returns the server or an error if it doesn't exist or if the operation fails.
func (s *Service) GetMCPServer(id int64) (*models.MCPServer, error) {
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

// ProcessFetchedTools processes the tools fetched from an MCP server.
// Returns the number of added and updated tools, or an error if the operation fails.
func (s *Service) ProcessFetchedTools(serverID int64, fetchedTools []models.FetchedTool) (added, updated int, err error) {
	hadError := false
	for _, ft := range fetchedTools {
		tool := models.Tool{ExternalID: ft.ID, SourceServerID: serverID, Name: ft.Name, Description: ft.Description}
		err := s.db.UpsertTool(tool)
		if err != nil {
			s.logger.Error().Err(err).Str("externalID", ft.ID).Int64("serverID", serverID).Msg("Error upserting tool")
			hadError = true
			continue
		}
	}
	if hadError {
		return 0, 0, fmt.Errorf("encountered errors while processing fetched tools for server ID %d", serverID)
	}
	s.logger.Info().Int("count", len(fetchedTools)).Int64("serverID", serverID).Msg("Processed fetched tools")
	s.bus.Publish(events.NewToolsUpdatedEvent(serverID, len(fetchedTools)))
	return 0, 0, nil
}

// UpdateMCPServerStatus updates the status of an MCP server with the given error (if any).
func (s *Service) UpdateMCPServerStatus(id int64, checkErr error) {
	var errStr *string
	if checkErr != nil {
		str := checkErr.Error()
		errStr = &str
	}
	now := time.Now()
	err := s.db.UpdateServerStatus(id, errStr, now)
	if err != nil {
		s.logger.Error().Err(err).Int64("id", id).Msg("Error updating status for server")
	}
}
