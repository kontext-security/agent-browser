// Package handlers provides API endpoints and HTTP request handlers.
package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/templates"
	"github.com/co-browser/agent-browser/internal/web/templates/components"
	// "github.com/gorilla/mux" // Example: Assuming a router like gorilla/mux for path params
)

// APIHandlers holds dependencies for API endpoints.
type APIHandlers struct {
	backendService backend.Service
	logger         log.Logger
}

// NewAPIHandlers creates a new instance of APIHandlers.
func NewAPIHandlers(bs backend.Service, logger log.Logger) *APIHandlers {
	return &APIHandlers{
		backendService: bs,
		logger:         logger,
	}
}

// RegisterRoutes sets up the API routes on the given router.
// The actual router type might differ (e.g., chi, http.ServeMux).
// This function might live in an fx module instead.
func (h *APIHandlers) RegisterRoutes(mux *http.ServeMux /* or other router type */) {
	// Note: Basic ServeMux doesn't support path parameters like /:id easily.
	// A more capable router (chi, gorilla/mux) is recommended for cleaner path param handling.

	// Health check endpoint
	mux.HandleFunc("GET /api/health", h.HealthCheck)

	// MCP server endpoints
	mux.HandleFunc("POST /api/mcp/servers", h.AddMCPServer)
	mux.HandleFunc("GET /api/mcp/servers", h.ListMCPServers)

	// Add route for the list body fragment
	mux.HandleFunc("GET /api/mcp/servers/list-fragment", h.ListMCPServersFragment)

	// Server-specific endpoints (using path parameters)
	// For GET requests on server details, tools
	mux.HandleFunc("GET /api/mcp/servers/", h.routeServerGetRequests)

	// For update requests (update server)
	mux.HandleFunc("POST /api/mcp/servers/update/", h.routeServerUpdateRequests)

	// For delete requests (remove server)
	mux.HandleFunc("DELETE /api/mcp/servers/", h.routeServerDeleteRequests)

	// For POST requests (rediscover tools)
	mux.HandleFunc("POST /api/mcp/servers/", h.routeServerPostRequests)

	// Tool management endpoints
	mux.HandleFunc("GET /api/mcp/tools", h.ListAllTools)
	mux.HandleFunc("POST /api/mcp/rediscover-tools", h.RediscoverAllTools)

	// API documentation endpoints
	mux.HandleFunc("GET /api/docs/openapi.yaml", h.ServeOpenAPISpec)
	mux.HandleFunc("GET /api/docs", h.ServeSwaggerUI)
	mux.HandleFunc("GET /api/docs/", h.ServeSwaggerUI)
}

// HealthCheck handles GET /api/health
func (h *APIHandlers) HealthCheck(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}

// routeServerGetRequests handles GET requests for server-specific paths and routes to appropriate handlers
func (h *APIHandlers) routeServerGetRequests(w http.ResponseWriter, r *http.Request) {
	// Extract server ID and subpath
	serverID, subpath, err := parseServerPath(r.URL.Path, "/api/mcp/servers/")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Route based on subpath
	switch subpath {
	case "":
		// GET /api/mcp/servers/:id - Get server details
		h.GetMCPServer(w, r)
	case "tools":
		// GET /api/mcp/servers/:id/tools - List server tools
		h.ListServerTools(w, r, serverID)
	default:
		http.NotFound(w, r)
	}
}

// routeServerPostRequests handles POST requests for server-specific paths and routes to appropriate handlers
func (h *APIHandlers) routeServerPostRequests(w http.ResponseWriter, r *http.Request) {
	// Extract server ID and subpath
	serverID, subpath, err := parseServerPath(r.URL.Path, "/api/mcp/servers/")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Route based on subpath
	switch subpath {
	case "tools":
		// POST /api/mcp/servers/:id/tools - Update server tools
		h.UpdateServerTools(w, r, serverID)
	case "rediscover-tools":
		// POST /api/mcp/servers/:id/rediscover-tools
		h.RediscoverServerTools(w, r, serverID)
	default:
		http.NotFound(w, r)
	}
}

// routeServerUpdateRequests handles PUT requests for server-specific paths
func (h *APIHandlers) routeServerUpdateRequests(w http.ResponseWriter, r *http.Request) {
	serverID, subpath, err := parseServerPath(r.URL.Path, "/api/mcp/servers/update/")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	switch subpath {
	case "":
		// POST /api/mcp/servers/update/:id - Update server name/url
		h.UpdateMCPServer(w, r, serverID)
	case "status":
		// POST /api/mcp/servers/update/:id/status - Update server connection status
		h.UpdateMCPServerStatus(w, r, serverID)
	default:
		http.NotFound(w, r)
	}
}

// routeServerDeleteRequests handles DELETE requests for server-specific paths (Recommended structure)
func (h *APIHandlers) routeServerDeleteRequests(w http.ResponseWriter, r *http.Request) {
	// Update prefix to match the new route pattern
	serverID, subpath, err := parseServerPath(r.URL.Path, "/api/mcp/servers/")
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	switch subpath {
	case "":
		// DELETE /api/mcp/servers/:id - Remove server
		h.RemoveMCPServer(w, r, serverID)
	default:
		http.NotFound(w, r)
	}
}

// parseServerPath extracts the server ID and subpath from a URL path
// Returns serverID, subpath, error
func parseServerPath(path string, prefix string) (int64, string, error) {
	// Extract path after prefix
	path = path[len(prefix):]

	// Split the remaining path
	parts := splitPath(path)
	if len(parts) == 0 {
		return 0, "", fmt.Errorf("missing server ID in path")
	}

	// Parse server ID
	serverID, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, "", fmt.Errorf("invalid server ID format: %s", parts[0])
	}

	// Extract subpath if available
	subpath := ""
	if len(parts) > 1 {
		subpath = parts[1]
	}

	return serverID, subpath, nil
}

// --- MCP Server Handlers ---

// AddMCPServer handles POST /api/mcp/servers
func (h *APIHandlers) AddMCPServer(w http.ResponseWriter, r *http.Request) {
	// Parse form data
	if err := r.ParseForm(); err != nil {
		h.logger.Error().Err(err).Msg("Failed to parse form data")
		w.WriteHeader(http.StatusBadRequest)
		// Use components package directly
		if renderErr := components.AddServerErrorFeedback("Form parse error").Render(r.Context(), w); renderErr != nil {
			h.logger.Error().Err(renderErr).Msg("Failed to render error feedback component")
		}
		return
	}

	name := r.FormValue("name")
	url := r.FormValue("url")

	if name == "" || url == "" {
		w.WriteHeader(http.StatusBadRequest)
		// Use components package directly
		if renderErr := components.AddServerErrorFeedback("Missing name or url").Render(r.Context(), w); renderErr != nil {
			h.logger.Error().Err(renderErr).Msg("Failed to render error feedback component")
		}
		return
	}

	server, err := h.backendService.AddMCPServer(name, url)
	if err != nil {
		h.logger.Error().Err(err).Msg("Error adding MCP server via API")
		errorMsg := "Internal server error adding server"
		statusCode := http.StatusInternalServerError
		if strings.Contains(err.Error(), "already exists") {
			statusCode = http.StatusBadRequest
			errorMsg = fmt.Sprintf("Server with URL '%s' already exists", url)
		}
		w.WriteHeader(statusCode)
		// Use components package directly
		if renderErr := components.AddServerErrorFeedback(errorMsg).Render(r.Context(), w); renderErr != nil {
			h.logger.Error().Err(renderErr).Msg("Failed to render error feedback component")
		}
		return
	}

	// Success: Return success alert fragment for the feedback div
	w.WriteHeader(http.StatusOK)
	// Send HX-Trigger to reset form after successful request (Optional - requires JS listener)
	// w.Header().Set("HX-Trigger", "resetAddForm")
	// Use components package directly
	// Also check error on success feedback rendering
	if renderErr := components.AddServerSuccessFeedback(server.Name).Render(r.Context(), w); renderErr != nil {
		h.logger.Error().Err(renderErr).Msg("Failed to render success feedback component")
	}
	// SSE refresh will handle list update separately
}

// ListMCPServers handles GET /api/mcp/servers - Returns full JSON
func (h *APIHandlers) ListMCPServers(w http.ResponseWriter, _ *http.Request) {
	servers, err := h.backendService.ListMCPServers()
	if err != nil {
		h.logger.Error().Err(err).Msg("Error listing MCP servers via API")
		http.Error(w, "Failed to retrieve server list", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(servers); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding server list response")
	}
}

// ListMCPServersFragment handles GET /api/mcp/servers/list-fragment - Returns HTML fragment
func (h *APIHandlers) ListMCPServersFragment(w http.ResponseWriter, r *http.Request) {
	servers, err := h.backendService.ListMCPServers()
	if err != nil {
		h.logger.Error().Err(err).Msg("Error listing MCP servers for fragment")
		w.WriteHeader(http.StatusInternalServerError)
		// Use components package directly for error feedback, and check error
		if renderErr := components.AddServerErrorFeedback("Failed to load server list").Render(r.Context(), w); renderErr != nil {
			h.logger.Error().Err(renderErr).Msg("Failed to render error feedback in list fragment")
		}
		return
	}

	// Set content type to HTML
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Render the list body component directly using parent templates package, and check error
	if renderErr := templates.ServerListBodyComponent(servers).Render(r.Context(), w); renderErr != nil {
		h.logger.Error().Err(renderErr).Msg("Failed to render server list body component")
	}
}

// GetMCPServer handles GET /api/mcp/servers/:id
func (h *APIHandlers) GetMCPServer(w http.ResponseWriter, r *http.Request) {
	// Extract server ID from the path
	path := r.URL.Path[len("/api/mcp/servers/"):]
	parts := splitPath(path)
	if len(parts) == 0 {
		http.Error(w, "Missing server ID in path", http.StatusBadRequest)
		return
	}

	idStr := parts[0]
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
// It updates the name and URL of the specified server.
func (h *APIHandlers) UpdateMCPServer(w http.ResponseWriter, r *http.Request, serverID int64) {
	var req updateServerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request body: %v", err), http.StatusBadRequest)
		return
	}

	if req.Name == "" || req.URL == "" {
		http.Error(w, "Server name and URL are required for update", http.StatusBadRequest)
		return
	}

	// Call the backend service to perform the update
	updatedServer, err := h.backendService.UpdateMCPServer(serverID, req.Name, req.URL)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverID", serverID).Msg("Error updating MCP server via API")
		// Check for specific backend errors
		if strings.Contains(err.Error(), "not found") { // Basic check
			http.Error(w, fmt.Sprintf("MCP server with ID %d not found", serverID), http.StatusNotFound)
		} else if strings.Contains(err.Error(), "already exists") { // Basic check for duplicate URL
			http.Error(w, err.Error(), http.StatusConflict)
		} else {
			http.Error(w, fmt.Sprintf("Failed to update server: %v", err), http.StatusInternalServerError)
		}
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(updatedServer); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding updated server response")
	}
}

// RemoveMCPServer handles DELETE /api/mcp/servers/:id
func (h *APIHandlers) RemoveMCPServer(w http.ResponseWriter, r *http.Request, serverID int64) {
	err := h.backendService.RemoveMCPServer(serverID)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverID", serverID).Msg("Error removing MCP server via API")
		// Return error response for HTMX
		if strings.Contains(err.Error(), "not found") {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(fmt.Sprintf("Server with ID %d not found", serverID)))
		} else {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("Internal server error removing server"))
		}
		return
	}

	// Success: Return 200 OK. List update will happen via SSE.
	w.WriteHeader(http.StatusOK)
	// No body needed
}

// --- Tool Management Handlers ---

// ListAllTools handles GET /api/mcp/tools
func (h *APIHandlers) ListAllTools(w http.ResponseWriter, r *http.Request) {
	// Get all tools - not implemented yet
	h.logger.Info().Msg("Listing all tools is not yet implemented")
	http.Error(w, "Listing all tools is not implemented yet", http.StatusNotImplemented)
}

// ListServerTools handles GET /api/mcp/servers/:id/tools
func (h *APIHandlers) ListServerTools(w http.ResponseWriter, r *http.Request, serverID int64) {
	// Check if server exists
	server, err := h.backendService.GetMCPServer(serverID)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverId", serverID).Msg("Error checking server for tools list")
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
}

// RediscoverAllTools handles POST /api/mcp/rediscover-tools
func (h *APIHandlers) RediscoverAllTools(w http.ResponseWriter, r *http.Request) {
	// Since tool discovery is now handled by the MCP server automatically,
	// we just return a success message
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(map[string]string{
		"status": "tools_are_automatically_discovered_by_mcp_server",
	}); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding rediscovery response")
	}
}

// RediscoverServerTools handles POST /api/mcp/servers/:id/rediscover-tools
func (h *APIHandlers) RediscoverServerTools(w http.ResponseWriter, r *http.Request, serverID int64) {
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

	// Since tool discovery is now handled by the MCP server automatically,
	// we just return a success message
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"status":    "tools_are_automatically_discovered_by_mcp_server",
		"server_id": serverID,
	}); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding rediscovery response")
	}
}

// UpdateServerTools handles POST /api/mcp/servers/:id/tools
func (h *APIHandlers) UpdateServerTools(w http.ResponseWriter, r *http.Request, serverID int64) {
	var tools []models.FetchedTool
	if err := json.NewDecoder(r.Body).Decode(&tools); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request body: %v", err), http.StatusBadRequest)
		return
	}

	added, updated, err := h.backendService.ProcessFetchedTools(serverID, tools)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverID", serverID).Msg("Error processing fetched tools")
		http.Error(w, fmt.Sprintf("Failed to process tools: %v", err), http.StatusInternalServerError)
		return
	}

	// Return success with counts
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"added":   added,
		"updated": updated,
	}); err != nil {
		h.logger.Error().Err(err).Msg("Error encoding response")
	}
}

// splitPath splits a URL path into parts, removing empty strings
func splitPath(path string) []string {
	parts := []string{}
	for _, part := range strings.Split(path, "/") {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return parts
}

// ServeOpenAPISpec serves the OpenAPI specification file
func (h *APIHandlers) ServeOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	// This assumes the openapi.yaml file is in a location accessible to the server
	// In a real production environment, you would want to configure this path
	http.ServeFile(w, r, "openapi.yaml")
}

// ServeSwaggerUI serves the Swagger UI HTML
func (h *APIHandlers) ServeSwaggerUI(w http.ResponseWriter, r *http.Request) {
	html := `
<!DOCTYPE html>
<html lang="en">
<head>
    <meta charset="UTF-8">
    <title>Agent Browser API Documentation</title>
    <link rel="stylesheet" type="text/css" href="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.1.0/swagger-ui.css">
    <style>
        html { box-sizing: border-box; overflow: -moz-scrollbars-vertical; overflow-y: scroll; }
        *, *:before, *:after { box-sizing: inherit; }
        body { margin: 0; background: #fafafa; }
    </style>
</head>
<body>
    <div id="swagger-ui"></div>
    <script src="https://cdn.jsdelivr.net/npm/swagger-ui-dist@5.1.0/swagger-ui-bundle.js"></script>
    <script>
        window.onload = function() {
            window.ui = SwaggerUIBundle({
                url: "/api/docs/openapi.yaml",
                dom_id: '#swagger-ui',
                deepLinking: true,
                presets: [
                    SwaggerUIBundle.presets.apis,
                    SwaggerUIBundle.SwaggerUIStandalonePreset
                ],
                layout: "BaseLayout",
                supportedSubmitMethods: ["get", "put", "post", "delete", "options", "head", "patch", "trace"]
            });
        };
    </script>
</body>
</html>`

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, err := w.Write([]byte(html))
	if err != nil {
		h.logger.Error().Err(err).Msg("Error writing Swagger UI HTML response")
	}
}

// --- NEW ---
type updateServerStatusRequest struct {
	State     models.ConnectionState `json:"state"`
	LastError *string                `json:"last_error"` // Pointer to handle null
}

// UpdateMCPServerStatus handles PUT /api/mcp/servers/:id/status
func (h *APIHandlers) UpdateMCPServerStatus(w http.ResponseWriter, r *http.Request, serverID int64) {
	var req updateServerStatusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid request body: %v", err), http.StatusBadRequest)
		return
	}

	// Basic validation (optional, could add more specific state checks)
	if req.State == "" {
		http.Error(w, "State field is required", http.StatusBadRequest)
		return
	}

	err := h.backendService.UpdateMCPServerStatus(serverID, req.State, req.LastError)
	if err != nil {
		h.logger.Error().Err(err).Int64("serverID", serverID).Str("state", string(req.State)).Msg("Error updating server status via API")
		// Check if error is "not found" vs other internal errors
		if strings.Contains(err.Error(), "not found") { // Basic check
			http.Error(w, err.Error(), http.StatusNotFound)
		} else {
			http.Error(w, "Failed to update server status", http.StatusInternalServerError)
		}
		return
	}

	w.WriteHeader(http.StatusOK) // Or StatusNoContent if no body is returned
	// Optionally return the updated server status or just success
	// json.NewEncoder(w).Encode(map[string]string{"status": "updated"})
}
