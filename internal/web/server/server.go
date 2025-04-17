// Package server provides HTTP server setup and lifecycle management.
package server

import (
	"context"
	"errors"
	"net/http"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/config"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.uber.org/fx"
)

// RouteParams defines the handlers needed to set up routes
type RouteParams struct {
	UIHandler  http.Handler
	APIHandler http.Handler
}

// NewMux creates the main HTTP ServeMux with all routes configured
func NewMux(params RouteParams) *http.ServeMux {
	mux := http.NewServeMux()

	// Add metrics endpoint
	mux.Handle("/metrics", promhttp.Handler())

	// Add UI routes
	mux.Handle("/", params.UIHandler)

	// Add API routes
	mux.Handle("/api/", params.APIHandler)

	return mux
}

// NewServer creates the main HTTP server instance
func NewServer(mux *http.ServeMux, config config.ServerConfig) *http.Server {
	return &http.Server{
		Addr:    config.Address,
		Handler: mux,
	}
}

// RegisterHooks registers the OnStart and OnStop hooks for the HTTP server
func RegisterHooks(lc fx.Lifecycle, server *http.Server, logger log.Logger) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			go func() {
				logger.Info().Str("addr", server.Addr).Msg("Starting HTTP server")
				if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					logger.Fatal().Err(err).Msg("HTTP server ListenAndServe() failed")
				}
			}()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			logger.Info().Msg("Shutting down HTTP server...")
			return server.Shutdown(ctx)
		},
	})
}
