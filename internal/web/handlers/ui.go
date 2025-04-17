// Package handlers provides HTTP request handlers for the web interface.
package handlers

import (
	"net/http"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/templates"
)

// UIHandler holds dependencies for UI handlers.
type UIHandler struct {
	backendService backend.Service
	log            log.Logger
}

// NewUIHandler creates a UIHandler with the necessary dependencies.
func NewUIHandler(bs backend.Service, logger log.Logger) *UIHandler {
	return &UIHandler{
		backendService: bs,
		log:            logger,
	}
}

// ServeIndex handles requests for the main UI page.
func (h *UIHandler) ServeIndex(w http.ResponseWriter, r *http.Request) {
	servers, err := h.backendService.ListMCPServers()
	if err != nil {
		h.log.Error().Err(err).Msg("Failed to fetch MCP server list")
		http.Error(w, "Failed to load server list", http.StatusInternalServerError)
		return
	}

	err = templates.IndexPage(templates.IndexPageProps{
		Servers: servers,
	}).Render(r.Context(), w)

	if err != nil {
		h.log.Error().Err(err).Msg("Failed to render index page template")
		http.Error(w, "Failed to render page", http.StatusInternalServerError)
	}
}

/* // Remove Add Page Handler
// Renamed to ServeAddPage to be exported
func (h *UIHandler) ServeAddPage(w http.ResponseWriter, r *http.Request) { // Exported
	err := templates.AddPage(templates.AddPageProps{}).Render(r.Context(), w)

	if err != nil {
		h.log.Error().Err(err).Msg("failed to render add page template")
		http.Error(w, "failed to render page", http.StatusInternalServerError)
	}
}
*/

/* // Remove Success Page Handler
// Renamed to ServeSuccessPage to be exported
func (h *UIHandler) ServeSuccessPage(w http.ResponseWriter, r *http.Request) { // Exported
	name := r.URL.Query().Get("name")
	ip := r.URL.Query().Get("ip")

	var text string

	if name != "" && ip != "" {
		text = fmt.Sprintf("Successfully added server '%s' with IP %s.", name, ip)
	}

	err := templates.SuccessPage(templates.SuccessPageProps{Text: text}).Render(r.Context(), w)

	if err != nil {
		h.log.Error().Err(err).Msg("failed to render success page template")
		http.Error(w, "failed to render page", http.StatusInternalServerError)
	}
}
*/

/* // Remove Error Page Handler
// Renamed to ServeErrorPage to be exported
func (h *UIHandler) ServeErrorPage(w http.ResponseWriter, r *http.Request) { // Exported
	errorText := r.URL.Query().Get("error")

	var text string

	if errorText != "" {
		text = fmt.Sprintf("Operation failed. Reason: '%s'", errorText)
	}

	err := templates.ErrorPage(templates.ErrorPageProps{Text: text}).Render(r.Context(), w)

	if err != nil {
		h.log.Error().Err(err).Msg("failed to render error page template")
		http.Error(w, "failed to render page", http.StatusInternalServerError)
	}
}
*/
