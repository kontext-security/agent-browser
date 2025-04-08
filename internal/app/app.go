// Package app provides the core application setup using Fx.
package app

import (
	"context"
	"net/http"
	"time"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/backend/database"
	"github.com/co-browser/agent-browser/internal/config"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp"
	"github.com/co-browser/agent-browser/internal/web"
	"github.com/co-browser/agent-browser/internal/web/handlers"

	"go.uber.org/fx"
)

// CoreModules bundles the main application components for fx.
var CoreModules = fx.Options(
	LogModule,
	DatabaseModule,
	ConfigModule,
	EventsModule,
	BackendModule,
	MCPClientModule,
	UpdaterModule,
	WebModule,
	// TODO: Add MCP Server Frontend module
	// TODO: Add Sync Daemon module
)

// LogModule provides common dependencies like logging.
var LogModule = fx.Module("logger",
	fx.Provide(
		log.NewLogger,
	),
)

// DatabaseModule provides the database dependency.
var DatabaseModule = fx.Module("database",
	fx.Provide(
		func(lc fx.Lifecycle, logger log.Logger) (database.DBInterface, error) {
			dbPath := "agent-browser.db"
			db, err := database.New(dbPath)
			if err != nil {
				logger.Error().Err(err).Str("dbPath", dbPath).Msg("Failed to initialize database")
				return nil, err
			}

			lc.Append(fx.Hook{
				OnStop: func(ctx context.Context) error {
					logger.Info().Msg("Closing database connection...")
					return db.Close()
				},
			})
			logger.Info().Str("dbPath", dbPath).Msg("Database initialized")
			return db, nil
		},
	),
)

// ConfigModule provides configuration loading services.
var ConfigModule = fx.Module("config",
	fx.Provide(
		config.NewExporter,
	),
)

// EventsModule provides the event bus.
var EventsModule = fx.Module("events",
	fx.Provide(events.NewBus),
)

// BackendModule provides the backend service.
var BackendModule = fx.Module("backend",
	fx.Provide(
		func(db database.DBInterface, bus events.Bus, logger log.Logger) backend.Service {
			return backend.NewService(db, bus, logger)
		},
	),
)

// MCPClientModule provides the MCP client (distinct from server frontend).
var MCPClientModule = fx.Module("mcp_client",
	fx.Provide(
		mcp.NewServer,
	),
	fx.Invoke(func(server *mcp.Server, lc fx.Lifecycle) error {
		return server.Start(lc)
	}),
)

// UpdaterModule provides the tool and server updater service.
var UpdaterModule = fx.Module("updater",
	fx.Provide(
		func(bs backend.Service, mc client.Client, bus events.Bus, logger log.Logger) updater.Service {
			pollInterval := 5 * time.Minute
			logger.Info().Dur("pollInterval", pollInterval).Msg("Creating Updater Service")
			return updater.NewService(bs, mc, bus, logger, pollInterval)
		},
	),
	fx.Invoke(func(lc fx.Lifecycle, us updater.Service, logger log.Logger) {
		lc.Append(fx.Hook{
			OnStart: func(_ctx context.Context) error {
				logger.Info().Msg("Registering Updater Service start hook")
				us.Start(_ctx)
				return nil
			},
			OnStop: func(_ctx context.Context) error {
				logger.Info().Msg("Registering Updater Service stop hook")
				us.Stop()
				return nil
			},
		})
	}),
)

// WebModule provides the web server components
var WebModule = fx.Module("web",
	fx.Provide(
		// Provide UI handler
		handlers.NewUIHandler,
		// Provide API handlers
		func(bs backend.Service, us updater.Service, ce *config.Exporter, logger log.Logger) *handlers.APIHandlers {
			return handlers.NewAPIHandlers(bs, us, ce, logger)
		},
		// Provide HTTP mux using web package
		web.NewMux,
		// Provide HTTP server using web package
		web.NewServer,
	),
	// Register API handlers with the router
	fx.Invoke(func(router *http.ServeMux, apiHandlers *handlers.APIHandlers) {
		apiHandlers.RegisterRoutes(router)
	}),
	// Register web server lifecycle hooks
	fx.Invoke(web.RegisterWebServerHooks),
)
