package handlers

import (
	"net/http"

	"github.com/co-browser/agent-browser/internal/web/templates"
)

// NewUIHandler creates a handler for serving the main UI page.
func NewUIHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		templates.IndexPage().Render(r.Context(), w)
	})
}
