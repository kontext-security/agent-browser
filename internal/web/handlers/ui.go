package handlers

import (
	"net/http"

	"github.com/co-browser/agent-browser/internal/web/templates"
)

// NewUIHandler creates a handler for serving the main UI page.
func NewUIHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		err := templates.IndexPage().Render(r.Context(), w)
		if err != nil {
			// Handle the error appropriately, e.g., log it and return an error response
			http.Error(w, "failed to render page", http.StatusInternalServerError)
			// Consider logging the error as well: log.Printf("Error rendering template: %v", err)
		}
	})
}
