// Package web provides web server setup and HTTP utilities.
package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
)

// NewMux creates the main HTTP ServeMux.
func NewMux(uiHandler http.Handler /* add apiHandler http.Handler later */) *http.ServeMux {
	mux := http.NewServeMux()
	// Define routes here
	mux.Handle("/ui", uiHandler)
	// Add metrics endpoint
	mux.Handle("/metrics", promhttp.Handler())
	// TODO: Add routes for API handlers
	// mux.Handle("/api/", apiHandler)
	return mux
}


// NewServer creates the main HTTP server instance.
func NewServer(mux *http.ServeMux) *http.Server {
	// TODO: Make address configurable
	return &http.Server{
		Addr:    ":8080",
		Handler: middleware.StripTrailingSlash(mux),
	}
}

// RegisterWebServerHooks registers the OnStart and OnStop hooks for the HTTP server.
// Renamed to be exported.
func RegisterWebServerHooks(lifecycle fx.Lifecycle, server *http.Server, logger log.Logger) {
	lifecycle.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			go func() {
				logger.Info().Str("addr", server.Addr).Msg("Starting HTTP server")
				if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					logger.Fatal().Err(err).Msg("HTTP server ListenAndServe() failed")
				}
			}()
			return nil
		},
		OnStop: func(_ context.Context) error {
			logger.Info().Msg("Shutting down HTTP server...")
			return server.Shutdown(context.Background())
		},
	})
}
