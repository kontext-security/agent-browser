// Package app provides the core application setup using Fx.
package app

import (
	"context"
	"net/http"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/backend/database"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp"
	"github.com/co-browser/agent-browser/internal/web"
	"github.com/co-browser/agent-browser/internal/web/client"
	"github.com/co-browser/agent-browser/internal/web/handlers"

	"go.uber.org/fx"
)

// --- Core Application Modules ---

// LogModule provides common logging components.
var LogModule = fx.Module("logger",
	fx.Provide(
		log.NewLogger,
	),
)

// DatabaseModule provides the database dependency and manages its lifecycle.
var DatabaseModule = fx.Module("database",
	fx.Provide(
		func(lc fx.Lifecycle, logger log.Logger) (database.DBInterface, error) {
			// TODO: Make dbPath configurable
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
// Currently loads MCP configuration.
var ConfigModule = fx.Module("config",
	fx.Provide(
		mcp.NewMCPConfig,
	),
)

// EventsModule provides the application-wide event bus.
var EventsModule = fx.Module("events",
	fx.Provide(events.NewBus),
)

// BackendModule provides the core backend service logic, abstracting database interactions.
var BackendModule = fx.Module("backend",
	fx.Provide(
		// Provide the backend service implementation, satisfying the backend.Service interface.
		func(db database.DBInterface, bus events.Bus, logger log.Logger) backend.Service {
			return backend.NewService(db, bus, logger)
		},
	),
)

// MCPClientModule provides the components responsible for connecting *to* remote MCP servers.
// This includes the ConnectionManager and the API client used by the ConnectionManager
// to update this agent's status and sync tools via its own web API.
var MCPClientModule = fx.Module("mcp_client",
	fx.Provide(
		// Provide the web API client used by MCP components
		func(logger log.Logger) *client.Client {
			// TODO: Make API client base URL configurable
			config := client.DefaultConfig()
			// DefaultConfig likely points to localhost, which is correct for the agent
			// calling its own API.
			return client.NewClient(config, logger)
		},
		// Provide MCP components (like ConnectionManager)
		mcp.NewMCPComponents,
	),
	// Register lifecycle hooks for starting/stopping the MCP ConnectionManager
	fx.Invoke(mcp.RegisterMCPServerHooks),
)

// WebModule provides the HTTP server, API handlers, and UI handlers (if any).
// It serves the API used internally by the MCPClient and potentially by external UIs.
var WebModule = fx.Module("web",
	fx.Provide(
		// Provide UI handler (if applicable)
		handlers.NewUIHandler,
		// Provide API handlers
		func(bs backend.Service, logger log.Logger) *handlers.APIHandlers {
			return handlers.NewAPIHandlers(bs, logger)
		},
		// Provide the HTTP request router (ServeMux)
		web.NewMux,
		// Provide the HTTP server itself
		web.NewServer,
	),
	// Register API handler routes with the router
	fx.Invoke(func(router *http.ServeMux, apiHandlers *handlers.APIHandlers) {
		apiHandlers.RegisterRoutes(router)
	}),
	// Register web server lifecycle hooks for starting/stopping the server
	fx.Invoke(web.RegisterWebServerHooks),
)

// InitModule performs initial setup tasks, like seeding the database with default servers.
// It runs once during application startup if needed.
var InitModule = fx.Module("init",
	fx.Invoke(func(bs backend.Service, logger log.Logger) {
		// Check if any servers already exist in the database.
		servers, err := bs.ListMCPServers()
		if err != nil {
			logger.Error().Err(err).Msg("Failed to check existing servers during initialization")
			// Decide if this should be fatal. For now, we continue, but defaults won't be added.
			return
		}

		// Only add default servers if the database is empty.
		if len(servers) == 0 {
			logger.Info().Msg("No MCP servers found in the database. Adding default servers...")

			// Define the default servers to add.
			// TODO: Consider moving these defaults to configuration.
			defaultServers := []struct {
				name        string
				url         string
				description string
			}{
				{
					name:        "Local Test Server",
					url:         "http://0.0.0.0:8001/sse", // Assumes local test server runs on 8001
					description: "Local MCP test server",
				},
				{
					name:        "API Gateway",
					url:         "https://api-gateway.cobrowser.xyz/mcp/api/sse?api_key=REDACTED_API_KEY",
					description: "API Gateway MCP server",
				},
			}

			// Add each default server via the backend service.
			for _, server := range defaultServers {
				_, err := bs.AddMCPServer(server.name, server.url) // Description is not stored via AddMCPServer currently
				if err != nil {
					// Log error but continue trying to add others.
					logger.Error().
						Err(err).
						Str("name", server.name).
						Str("url", server.url).
						// Str("description", server.description). // Not used by AddMCPServer
						Msg("Failed to add default server")
					continue // Skip logging success for this server
				}
				logger.Info().
					Str("name", server.name).
					Str("url", server.url).
					// Str("description", server.description). // Not stored
					Msg("Added default server")
			}
		} else {
			logger.Info().Int("count", len(servers)).Msg("Servers already exist, skipping default server initialization")
		}
	}),
)

// --- Application Bootstrap ---

// CoreModules bundles the main application components for fx.
// The order generally doesn't matter for Fx, but grouping can improve readability.
var CoreModules = fx.Options(
	// Foundational Modules
	LogModule,
	ConfigModule, // Provides config values needed by others
	EventsModule,
	DatabaseModule,

	// Core Service Logic
	BackendModule, // Depends on DB, Events, Log

	// Interface Layers & Clients
	WebModule,       // Provides the API/UI server (depends on Backend)
	MCPClientModule, // Connects *out* to other MCPs (depends on Backend, WebClient, Log, Config)

	// Initialization Logic (runs after dependencies are ready)
	InitModule,
)
