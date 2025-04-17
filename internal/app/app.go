// Package app provides the core application setup using Fx.
package app

import (
	"context"
	"net/http"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/backend/database"
	"github.com/co-browser/agent-browser/internal/cursor"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp"
	"github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/co-browser/agent-browser/internal/web"
	"github.com/co-browser/agent-browser/internal/web/client"
	"github.com/co-browser/agent-browser/internal/web/handlers"

	"go.uber.org/fx"
	// "go.uber.org/fx/fxevent" // Removed import for optional logger
)

// --- Core Application Modules ---

// LogModule provides common logging components.
var LogModule = fx.Module("logger",
	fx.Provide(
		log.NewLogger,
	),
	// Removed optional Fx event logger setup
	// fx.WithLogger(func(logger log.Logger) fxevent.Logger {
	// 	return &log.FxEventLogger{Logger: logger}
	// }),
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
		config.NewConfig,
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
			// Just return the service instance created by NewService.
			return backend.NewService(db, bus, logger)
		},
		/* // Remove previous attempts
		func(lc fx.Lifecycle, db database.DBInterface, bus events.Bus, logger log.Logger) backend.Service {
			// ... creation, assertion, hook registration ...
			return serviceInterface
		},
		*/
	),
	// Invoke the dedicated registration function from the backend package.
	fx.Invoke(backend.RegisterEventHandlers),
	/* // Remove previous attempts
	fx.Invoke(func(bus events.Bus, serviceImpl *backend.service, logger log.Logger) { // Request concrete type
		// ... subscription ...
	}),
	*/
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
	// Register event subscribers for the ConnectionManager
	fx.Invoke(mcp.RegisterEventSubscribers),
)

// WebModule provides the HTTP server, API handlers, UI handlers, and SSE handler.
var WebModule = fx.Module("web",
	fx.Provide(
		// Provide UI handler struct (depends on Logger, BackendService)
		handlers.NewUIHandler,
		// Provide API handlers (depends on BackendService, Logger)
		func(bs backend.Service, logger log.Logger) *handlers.APIHandlers {
			return handlers.NewAPIHandlers(bs, logger)
		},
		// Provide SSE handler (depends on Logger, EventBus, BackendService)
		// Note: Fx automatically provides context.Background() if context.Context is needed.
		func(lc fx.Lifecycle, logger log.Logger, bus events.Bus, bs backend.Service) *handlers.SSEHandler {
			// Create handler with background context
			// The handler manages its own internal context cancellation via Stop().
			sseHandler := handlers.NewSSEHandler(context.Background(), logger, bus, bs)
			// Register Stop hook
			lc.Append(fx.Hook{
				OnStop: func(_ context.Context) error {
					logger.Info().Msg("Stopping SSE handler...")
					sseHandler.Stop()
					return nil
				},
			})
			return sseHandler
		},
		// Provide the HTTP request router (ServeMux)
		// Pass apiHandler and uiHandler explicitly if NewMux requires them.
		// Assuming NewMux takes no arguments for now as per web/server.go structure.
		// We register handlers via fx.Invoke later.
		func() *http.ServeMux {
			return http.NewServeMux()
		},
		// Provide the HTTP server itself (depends on ServeMux)
		web.NewServer,
	),
	// Register handlers with the router
	fx.Invoke(func(mux *http.ServeMux, apiHandlers *handlers.APIHandlers, uiHandler *handlers.UIHandler, sseHandler *handlers.SSEHandler) {
		// API Routes (includes Swagger/OpenAPI docs)
		apiHandlers.RegisterRoutes(mux)

		// --- UI Routes (Registered directly) ---
		mux.HandleFunc("/ui/", uiHandler.ServeIndex) // Note trailing slash
		// mux.HandleFunc("/ui/add", uiHandler.ServeAddPage)       // Removed
		// mux.HandleFunc("/ui/success", uiHandler.ServeSuccessPage) // Removed
		// mux.HandleFunc("/ui/error", uiHandler.ServeErrorPage)   // Removed

		// --- Root Redirect ---
		// Use mux.Handle for http.RedirectHandler as it returns an http.Handler
		mux.Handle("/", http.RedirectHandler("/ui/", http.StatusMovedPermanently))

		// --- SSE Route ---
		mux.HandleFunc("/api/events", sseHandler.ServeHTTP)

		// Metrics Route (example, if needed)
		// mux.Handle("/metrics", promhttp.Handler())
	}),
	// Register web server lifecycle hooks for starting/stopping the server
	fx.Invoke(web.RegisterWebServerHooks),
	// Invoke the SSE handler's event listener setup explicitly if needed,
	// but NewSSEHandler already starts the listener goroutine.
	// fx.Invoke(func(sse *handlers.SSEHandler) { /* SSE Listener already started in New */ }),
)

// CursorModule manages interaction with the ~/.cursor/mcp.json file.
var CursorModule = fx.Module("cursor",
	fx.Provide(cursor.NewCursorConfigManager),
	fx.Invoke(cursor.RegisterEventHandlers),
)

// InitModule performs initial setup tasks, like seeding the database with default servers
// and triggering connections for existing servers.
var InitModule = fx.Module("init",
	// Use fx.Invoke to run initialization logic after dependencies are ready.
	fx.Invoke(func(bs backend.Service, bus events.Bus, logger log.Logger, cursorManager *cursor.CursorConfigManager) {
		// Ensure Agent Browser entry is present in Cursor config on startup
		if err := cursorManager.EnsureAgentEntry(); err != nil {
			logger.Error().Err(err).Msg("Failed to ensure Agent Browser entry in Cursor config")
			// Log error but don't block startup
		}

		logger.Info().Msg("Running initialization logic for MCP servers...")
		// Check if any servers already exist in the database.
		servers, err := bs.ListMCPServers()
		if err != nil {
			logger.Error().Err(err).Msg("Failed to list existing servers during initialization")
			// Decide if this should be fatal. For now, we continue.
			return
		}

		// Add default servers ONLY if the database is empty.
		if len(servers) == 0 {
			logger.Info().Msg("No MCP servers found in the database. Adding default servers...")
			// Define the default servers to add.
			defaultServers := []struct {
				name        string
				url         string
				description string
			}{
				{
					name:        "Local Test Server",
					url:         "http://0.0.0.0:8001/sse",
					description: "Local MCP test server",
				},
			}

			// Add each default server via the backend service.
			for _, server := range defaultServers {
				// AddMCPServer already publishes ServerAddedEvent, so we don't need to do it manually here.
				_, err := bs.AddMCPServer(server.name, server.url)
				if err != nil {
					logger.Error().
						Err(err).
						Str("name", server.name).
						Str("url", server.url).
						Msg("Failed to add default server")
					continue
				}
				logger.Info().
					Str("name", server.name).
					Str("url", server.url).
					Msg("Added default server (will trigger ServerAddedEvent)")
			}
		} else {
			// If servers already exist, publish ServerAddedEvent for each one
			// to trigger the ConnectionManager.
			logger.Info().Int("count", len(servers)).Msg("Existing servers found. Publishing ServerAddedEvent for each...")
			for _, server := range servers {
				logger.Debug().Int64("id", server.ID).Str("url", server.URL).Msg("Publishing ServerAddedEvent for existing server")
				bus.Publish(events.NewServerAddedEvent(server))
			}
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

	// Cursor Integration
	CursorModule, // Manages ~/.cursor/mcp.json

	// Initialization Logic (runs after dependencies are ready)
	InitModule,
)
