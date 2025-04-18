// Package web provides web server setup and HTTP utilities.
package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web/server"
	"go.uber.org/fx"
)

// RouteParams aliases server.RouteParams for backward compatibility
type RouteParams = server.RouteParams

// NewMux creates the main HTTP ServeMux.
func NewMux(UIHandler http.Handler, APIHandlers http.Handler) *http.ServeMux {
	return server.NewMux(RouteParams{
		UIHandler:  UIHandler,
		APIHandler: APIHandlers,
	})
}

// NewServer creates the main HTTP server instance.
func NewServer(mux *http.ServeMux) *http.Server {
	return &http.Server{
		Addr:    ":8080",
		Handler: mux,
	}
}

// RegisterWebServerHooks registers the OnStart and OnStop hooks for the HTTP server.
func RegisterWebServerHooks(lifecycle fx.Lifecycle, httpServer *http.Server, logger log.Logger) {
	lifecycle.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			go func() {
				logger.Info().Str("addr", httpServer.Addr).Msg("Starting HTTP server")
				if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
					logger.Fatal().Err(err).Msg("HTTP server ListenAndServe() failed")
				}
			}()
			return nil
		},
		OnStop: func(_ context.Context) error {
			logger.Info().Msg("Shutting down HTTP server...")
			return httpServer.Shutdown(context.Background())
		},
	})
}
