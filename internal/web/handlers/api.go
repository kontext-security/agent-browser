// Package handlers provides API endpoints and HTTP request handlers.
package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/updater"
	// "github.com/gorilla/mux" // Example: Assuming a router like gorilla/mux for path params
)

// APIHandlers holds dependencies for API endpoints.
type APIHandlers struct {
	backendService backend.Service
	updaterService updater.Service
	logger         log.Logger
	configExporter interface {
		GenerateConfigJSON() ([]byte, error)
	}
	// TODO: Add other dependencies like config service if needed
}

// NewAPIHandlers creates a new instance of APIHandlers.
func NewAPIHandlers(bs backend.Service, us updater.Service, ce interface {
	GenerateConfigJSON() ([]byte, error)
}, logger log.Logger) *APIHandlers {
	return &APIHandlers{
		backendService: bs,
		updaterService: us,
		configExporter: ce,
		logger:         logger,
	}
}

// RegisterRoutes sets up the API routes on the given router.
// The actual router type might differ (e.g., chi, http.ServeMux).
// This function might live in an fx module instead.
func (h *APIHandlers) RegisterRoutes(mux *http.ServeMux /* or other router type */) {
	// Note: Basic ServeMux doesn't support path parameters like /:id easily.
	// A more capable router (chi, gorilla/mux) is recommended for cleaner path param handling.
	// For now, demonstrating basic registration.

	// Health check endpoint
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})

	// MCP server endpoints
	mux.HandleFunc("POST /api/mcp/servers", h.AddMCPServer)
	mux.HandleFunc("GET /api/mcp/servers", h.ListMCPServers)
	mux.HandleFunc("GET /api/mcp/servers/", h.GetMCPServer)
	mux.HandleFunc("PUT /api/mcp/servers/", h.UpdateMCPServer)
	mux.HandleFunc("DELETE /api/mcp/servers/", h.RemoveMCPServer)

	// Tool management endpoints
	mux.HandleFunc("GET /api/mcp/tools", h.ListTools)
	mux.HandleFunc("POST /api/mcp/rediscover-tools", h.RediscoverTools)

	// Config export endpoint
	mux.HandleFunc("GET /api/config/export", h.HandleConfigExport)

	// Root handler
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("Agent Browser Backend Running\n"))
	})
}

// --- MCP Server Handlers ---

type addServerRequest struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// AddMCPServer handles POST /api/mcp/servers
func (h *APIHandlers) AddMCPServer(w http.ResponseWriter, r *http.Request) {
	var req addServerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request body: %v", err), http.StatusBadRequest)
		return
	}

	if req.Name == "" || req.URL == "" {
		http.Error(w, "Server name and URL are required", http.StatusBadRequest)
		return
	}

	newServer, err := h.backendService.AddMCPServer(req.Name, req.URL)
	if err != nil {
		h.logger.Error().Err(err).Msg("Error adding MCP server via API")
		// TODO: Check error type for user-friendly messages (e.g., duplicate URL)
		if err.Error() == fmt.Sprintf("MCP server with URL '%s' already exists", req.URL) {
			http.Error(w, err.Error(), http.StatusConflict) // 409 Conflict
			return
		}
		http.Error(w, fmt.Sprintf("Failed to add server: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated) // 201 Created
	if err := json.NewEncoder(w).Encode(newServer); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding added server response")
		// Header already sent, can't change status code
	}
}

// ListMCPServers handles GET /api/mcp/servers
func (h *APIHandlers) ListMCPServers(w http.ResponseWriter, r *http.Request) {
	servers, err := h.backendService.ListMCPServers()
	if err != nil {
		h.logger.Error().Err(err).Msg("Error listing MCP servers via API")
		http.Error(w, "Failed to retrieve server list", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(servers); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding server list response")
		// Header already sent
	}
}

// GetMCPServer handles GET /api/mcp/servers/:id
func (h *APIHandlers) GetMCPServer(w http.ResponseWriter, r *http.Request) {
	// Basic path parsing - use a better router in production
	idStr := r.URL.Path[len("/api/mcp/servers/"):]
	if idStr == "" {
		http.Error(w, "Missing server ID in path", http.StatusBadRequest)
		return
	}

	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.Error(w, fmt.Sprintf("Invalid server ID format: %s", idStr), http.StatusBadRequest)
		return
	}

	server, err := h.backendService.GetMCPServer(id)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverId", id).Msg("Error getting MCP server via API")
		http.Error(w, fmt.Sprintf("Failed to retrieve server: %v", err), http.StatusInternalServerError)
		return
	}

	if server == nil {
		http.Error(w, fmt.Sprintf("MCP server with ID %d not found", id), http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(server); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding server details response")
		// Header already sent
	}
}

// updateServerRequest defines the request format for updating a server
type updateServerRequest struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// UpdateMCPServer handles PUT /api/mcp/servers/:id
func (h *APIHandlers) UpdateMCPServer(w http.ResponseWriter, r *http.Request) {
	// Basic path parsing
	idStr := r.URL.Path[len("/api/mcp/servers/"):]
	if idStr == "" {
		http.Error(w, "Missing server ID in path", http.StatusBadRequest)
		return
	}

	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.Error(w, fmt.Sprintf("Invalid server ID format: %s", idStr), http.StatusBadRequest)
		return
	}

	var req updateServerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request body: %v", err), http.StatusBadRequest)
		return
	}

	// Verify server exists
	existingServer, err := h.backendService.GetMCPServer(id)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverId", id).Msg("Error checking server existence for update")
		http.Error(w, fmt.Sprintf("Failed to check server existence: %v", err), http.StatusInternalServerError)
		return
	}

	if existingServer == nil {
		http.Error(w, fmt.Sprintf("MCP server with ID %d not found", id), http.StatusNotFound)
		return
	}

	// For now, since we don't have an update method, we'll remove and add
	// Note: In a real implementation, you would create a proper update method in the backend service
	// This is a temporary approach and has race conditions and other issues
	if err := h.backendService.RemoveMCPServer(id); err != nil {
		h.logger.Error().Err(err).Int64("serverId", id).Msg("Error removing server during update")
		http.Error(w, fmt.Sprintf("Failed to update server: %v", err), http.StatusInternalServerError)
		return
	}

	updatedServer, err := h.backendService.AddMCPServer(req.Name, req.URL)
	if err != nil {
		h.logger.Error().Err(err).Msg("Error adding updated server")
		// Try to restore the original server if update fails
		_, restoreErr := h.backendService.AddMCPServer(existingServer.Name, existingServer.URL)
		if restoreErr != nil {
			h.logger.Error().Err(restoreErr).Msg("Failed to restore original server after update failure")
		}
		http.Error(w, fmt.Sprintf("Failed to update server: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(updatedServer); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding updated server response")
	}
}

// RemoveMCPServer handles DELETE /api/mcp/servers/:id
// NOTE: This implementation assumes a path like /api/mcp/servers/123
// and uses basic path parsing. A proper router is recommended.
func (h *APIHandlers) RemoveMCPServer(w http.ResponseWriter, r *http.Request) {
	// Basic path parsing - highly fragile, use a router library!
	idStr := r.URL.Path[len("/api/mcp/servers/"):]
	if idStr == "" {
		http.Error(w, "Missing server ID in path", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		http.Error(w, fmt.Sprintf("Invalid server ID format: %s", idStr), http.StatusBadRequest)
		return
	}

	err = h.backendService.RemoveMCPServer(id)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverId", id).Msg("Error removing MCP server via API")
		// TODO: Check error type for specific responses (e.g., Not Found)
		if err.Error() == fmt.Sprintf("MCP server with ID %d not found", id) {
			http.Error(w, err.Error(), http.StatusNotFound) // 404 Not Found
			return
		}
		http.Error(w, fmt.Sprintf("Failed to remove server: %v", err), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent) // 204 No Content
}

// --- Tool Management Handlers ---

// ListTools handles GET /api/mcp/tools
func (h *APIHandlers) ListTools(w http.ResponseWriter, r *http.Request) {
	// Get server ID from query parameter if provided
	serverIDStr := r.URL.Query().Get("server_id")

	if serverIDStr != "" {
		// If server ID is provided, get tools for that server
		serverID, parseErr := strconv.ParseInt(serverIDStr, 10, 64)
		if parseErr != nil {
			http.Error(w, "Invalid server_id parameter", http.StatusBadRequest)
			return
		}

		// Check if server exists
		server, serveErr := h.backendService.GetMCPServer(serverID)
		if serveErr != nil {
			h.logger.Error().Err(serveErr).Int64("serverId", serverID).Msg("Error checking server for tools listing")
			http.Error(w, "Failed to check server existence", http.StatusInternalServerError)
			return
		}

		if server == nil {
			http.Error(w, fmt.Sprintf("Server with ID %d not found", serverID), http.StatusNotFound)
			return
		}

		// Since ListToolsByServerID exists in the DB interface but not in Service, we'll need to adapt
		h.logger.Info().Int64("serverId", serverID).Msg("Listing tools for server is not yet implemented")
		http.Error(w, "Listing tools by server is not implemented yet", http.StatusNotImplemented)
		return
	} else {
		// Get all tools - not implemented yet
		h.logger.Info().Msg("Listing all tools is not yet implemented")
		http.Error(w, "Listing all tools is not implemented yet", http.StatusNotImplemented)
		return
	}
}

// RediscoverTools handles POST /api/mcp/rediscover-tools
func (h *APIHandlers) RediscoverTools(w http.ResponseWriter, r *http.Request) {
	// Parse server ID from query parameter if provided
	serverIDStr := r.URL.Query().Get("server_id")

	if serverIDStr != "" {
		// Rediscover tools for a specific server
		serverID, err := strconv.ParseInt(serverIDStr, 10, 64)
		if err != nil {
			http.Error(w, "Invalid server_id parameter", http.StatusBadRequest)
			return
		}

		// Check if server exists
		server, err := h.backendService.GetMCPServer(serverID)
		if err != nil {
			h.logger.Error().Err(err).Int64("serverId", serverID).Msg("Error checking server for rediscovery")
			http.Error(w, "Failed to check server existence", http.StatusInternalServerError)
			return
		}

		if server == nil {
			http.Error(w, fmt.Sprintf("Server with ID %d not found", serverID), http.StatusNotFound)
			return
		}

		// The updater service doesn't currently support triggering polls for specific servers
		// Just trigger a poll for all servers
		h.updaterService.TriggerPoll()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted) // 202 Accepted
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"status":    "rediscovery_initiated",
			"server_id": serverID,
		}); err != nil {
			h.logger.Error().Err(err).Msg("Error encoding rediscovery response")
			// Headers already sent, can't change status code
		}
	} else {
		// Rediscover tools for all servers
		h.updaterService.TriggerPoll()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted) // 202 Accepted
		if err := json.NewEncoder(w).Encode(map[string]string{
			"status": "rediscovery_initiated_for_all_servers",
		}); err != nil {
			h.logger.Error().Err(err).Msg("Error encoding rediscovery response")
			// Headers already sent, can't change status code
		}
	}
}

// HandleConfigExport handles the config export API endpoint
func (h *APIHandlers) HandleConfigExport(w http.ResponseWriter, r *http.Request) {
	jsonData, err := h.configExporter.GenerateConfigJSON()
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to generate config JSON")
		http.Error(w, "Error generating configuration", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=agent-browser-config.json")
	_, _ = w.Write(jsonData)
}
