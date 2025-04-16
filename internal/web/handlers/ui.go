// Package handlers provides HTTP request handlers for the web interface.
package handlers

import (
	"net/http"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/templates"
)

// UIHandler holds dependencies for UI handlers.
type UIHandler struct {
	log log.Logger
	bs  backend.Service // Add backend service dependency
}

// NewUIHandler creates a handler for serving the main UI page.
// It now requires a logger and the backend service.
func NewUIHandler(logger log.Logger, bs backend.Service) http.Handler {
	h := &UIHandler{
		log: logger,
		bs:  bs, // Store backend service
	}
	return http.HandlerFunc(h.serveIndex)
}

// serveIndex handles requests for the main UI page.
// It fetches the initial server list from the backend service.
func (h *UIHandler) serveIndex(w http.ResponseWriter, r *http.Request) {
	// Fetch initial list of servers
	servers, err := h.bs.ListMCPServers()
	if err != nil {
		h.log.Error().Err(err).Msg("failed to fetch initial server list for UI")
		// Proceed with rendering an empty list or show an error message
		servers = []models.MCPServer{} // Initialize empty slice to prevent nil panic in template
		// Optionally: render an error message instead of the list
		// http.Error(w, "failed to load server list", http.StatusInternalServerError)
		// return
	}

	// Render the main page template, passing the servers
	err = templates.IndexPage(servers).Render(r.Context(), w)
	if err != nil {
		// Use the injected logger
		h.log.Error().Err(err).Msg("failed to render index page template")
		http.Error(w, "failed to render page", http.StatusInternalServerError)
		// Removed old comment: // Consider logging the error as well: log.Printf(\"Error rendering template: %v\", err)
	}
}
