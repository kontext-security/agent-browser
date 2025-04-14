// Package handlers provides HTTP request handlers for the web interface.
package handlers

import (
	"fmt"
	"net/http"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/templates"
)

// UIHandler holds dependencies for UI handlers.
type UIHandler struct {
	log log.Logger
}

// NewUIHandler creates a handler for serving the main UI page.
// It now requires a logger.
func NewUIHandler(logger log.Logger) http.Handler {
	h := &UIHandler{log: logger}
	mux := http.NewServeMux()

	mux.HandleFunc("/", h.serveIndex)
	mux.HandleFunc("/add", h.serveAddPage)
	mux.HandleFunc("/success", h.serveSuccessPage)
	mux.HandleFunc("/error", h.serveErrorPage)

	return mux
}

// serveIndex handles requests for the main UI page.
func (h *UIHandler) serveIndex(w http.ResponseWriter, r *http.Request) {
	err := templates.IndexPage(templates.IndexPageProps{
		Servers: []domain.ServerItem{
			{
				ID:   "1",
				Name: "Server Alpha",
				IP:   "192.168.1.10",
			},
			{
				ID:   "2",
				Name: "Server Beta",
				IP:   "192.168.1.11",
			},
			{
				ID:   "3",
				Name: "Server Charlie",
				IP:   "192.168.1.12",
			},
		},
	}).Render(r.Context(), w)

	if err != nil {
		// Use the injected logger
		h.log.Error().Err(err).Msg("failed to render index page template")
		http.Error(w, "failed to render page", http.StatusInternalServerError)
		// Removed old comment: // Consider logging the error as well: log.Printf(\"Error rendering template: %v\", err)
	}
}

func (h *UIHandler) serveAddPage(w http.ResponseWriter, r *http.Request) {
	err := templates.AddPage(templates.AddPageProps{}).Render(r.Context(), w)

	if err != nil {
		h.log.Error().Err(err).Msg("failed to render add page template")
		http.Error(w, "failed to render page", http.StatusInternalServerError)
	}
}

func (h *UIHandler) serveSuccessPage(w http.ResponseWriter, r *http.Request) {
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

func (h *UIHandler) serveErrorPage(w http.ResponseWriter, r *http.Request) {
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
