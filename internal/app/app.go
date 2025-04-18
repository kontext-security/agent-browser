// Package app provides the core application setup using Fx.
package app

import (
	"context"
	"net/http"
	"os"
	"path/filepath"

	"github.com/co-browser/agent-browser/internal/backend"
	"github.com/co-browser/agent-browser/internal/backend/database"
	"github.com/co-browser/agent-browser/internal/cursor"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/mcp"
	mcpConfig "github.com/co-browser/agent-browser/internal/mcp/config"
	"github.com/co-browser/agent-browser/internal/web"
	"github.com/co-browser/agent-browser/internal/web/client"
	webConfig "github.com/co-browser/agent-browser/internal/web/config"
	"github.com/co-browser/agent-browser/internal/web/handlers"

	"go.uber.org/fx"
)

// DefaultServer represents a default MCP server configuration.
type DefaultServer struct {
	Name string
	URL  string
}

// defaultServers defines the initial MCP servers to add if none exist.
var defaultServers = []DefaultServer{
	{
		Name: "Local Test Server",
		URL:  "http://0.0.0.0:8001/sse",
	},
}

// --- Provider Functions ---

// provideDBConfig returns the database configuration.
func provideDBConfig() database.Config {
	// Get the platform-specific user config directory
	userConfigDir, err := os.UserConfigDir()
	if err != nil {
		// Fallback to current directory if we can't get the config dir
		return database.Config{
			Path: "agent-browser.db",
		}
	}

	// Create application-specific directory within the config dir
	appDataDir := filepath.Join(userConfigDir, "agent-browser")

	// Create directory if it doesn't exist
	if err := os.MkdirAll(appDataDir, 0750); err != nil {
		// Fallback to current directory if we can't create the app data dir
		return database.Config{
			Path: "agent-browser.db",
		}
	}

	// Use platform-specific path for the database
	dbPath := filepath.Join(appDataDir, "agent-browser.db")

	return database.Config{
		Path: dbPath,
	}
}

// provideDatabase creates and manages the database connection lifecycle.
func provideDatabase(lc fx.Lifecycle, logger log.Logger, config database.Config) (database.DBInterface, error) {
	db, err := database.New(config.Path)
	if err != nil {
		logger.Error().Err(err).Str("dbPath", config.Path).Msg("Failed to initialize database")
		return nil, err
	}

	lc.Append(fx.Hook{
		OnStop: func(ctx context.Context) error {
			logger.Info().Msg("Closing database connection...")
			return db.Close()
		},
	})

	logger.Info().Str("dbPath", config.Path).Msg("Database initialized")
	return db, nil
}

// provideBackendService creates the core application service.
func provideBackendService(db database.DBInterface, bus events.Bus, logger log.Logger) backend.Service {
	return backend.NewService(db, bus, logger)
}

// provideAPIClient creates the HTTP client for API interactions.
func provideAPIClient(logger log.Logger, clientConfig webConfig.ClientConfig) *client.Client {
	return client.NewClient(clientConfig, logger)
}

// provideAPIHandlers creates the HTTP API handlers.
func provideAPIHandlers(bs backend.Service, logger log.Logger) *handlers.APIHandlers {
	return handlers.NewAPIHandlers(bs, logger)
}

// provideHTTPRouter creates the HTTP router.
func provideHTTPRouter() *http.ServeMux {
	return http.NewServeMux()
}

// provideSSEHandler creates and manages the SSE handler lifecycle.
func provideSSEHandler(lc fx.Lifecycle, logger log.Logger, bus events.Bus, bs backend.Service) *handlers.SSEHandler {
	sseHandler := handlers.NewSSEHandler(context.Background(), logger, bus, bs)
	lc.Append(fx.Hook{
		OnStop: func(_ context.Context) error {
			logger.Info().Msg("Stopping SSE handler...")
			sseHandler.Stop()
			return nil
		},
	})
	return sseHandler
}

// --- Invoke Functions ---

// registerHTTPRoutes configures all HTTP routes.
func registerHTTPRoutes(mux *http.ServeMux, apiHandlers *handlers.APIHandlers, uiHandler *handlers.UIHandler, sseHandler *handlers.SSEHandler) {
	// API Routes
	apiHandlers.RegisterRoutes(mux)

	// UI Routes
	mux.HandleFunc("/ui/", uiHandler.ServeIndex)

	// Root Redirect
	mux.Handle("/", http.RedirectHandler("/ui/", http.StatusMovedPermanently))

	// SSE Route
	mux.HandleFunc("/api/events", sseHandler.ServeHTTP)
}

// initializeApplication performs startup tasks.
func initializeApplication(bs backend.Service, bus events.Bus, logger log.Logger, cursorManager *cursor.CursorConfigManager) {
	// Ensure Agent Browser entry in Cursor config
	if err := cursorManager.EnsureAgentEntry(); err != nil {
		logger.Error().Err(err).Msg("Failed to ensure Agent Browser entry in Cursor config")
	}

	// Initialize MCP server connections
	initializeServers(bs, bus, logger)
}

// initializeServers connects to existing servers or adds default ones.
func initializeServers(bs backend.Service, bus events.Bus, logger log.Logger) {
	logger.Info().Msg("Initializing MCP server connections...")

	// Get existing servers
	servers, err := bs.ListMCPServers()
	if err != nil {
		logger.Error().Err(err).Msg("Failed to list servers during initialization")
		return
	}

	// Add default servers if none exist
	if len(servers) == 0 {
		logger.Info().Msg("No MCP servers found. Adding default servers...")

		for _, server := range defaultServers {
			_, err := bs.AddMCPServer(server.Name, server.URL)
			if err != nil {
				logger.Error().
					Err(err).
					Str("name", server.Name).
					Str("url", server.URL).
					Msg("Failed to add default server")
				continue
			}
			logger.Info().
				Str("name", server.Name).
				Str("url", server.URL).
				Msg("Added default server")
		}
	} else {
		// Trigger connection for existing servers
		logger.Info().Int("count", len(servers)).Msg("Publishing events for existing servers...")
		for _, server := range servers {
			logger.Debug().Int64("id", server.ID).Str("url", server.URL).Msg("Publishing ServerAddedEvent")
			bus.Publish(events.NewServerAddedEvent(server))
		}
	}
}

// --- Core Application Modules ---

// LogModule provides common logging components for the entire application.
var LogModule = fx.Module("logger",
	fx.Provide(
		log.NewLogger,
	),
)

// DatabaseModule provides database connectivity and lifecycle management.
var DatabaseModule = fx.Module("database",
	fx.Provide(
		provideDBConfig,
		provideDatabase,
	),
)

// ConfigModule provides configuration values for different application components.
var ConfigModule = fx.Module("config",
	fx.Provide(
		mcpConfig.NewConfig,
		webConfig.NewConfig,
	),
)

// EventsModule provides the application-wide event bus for component communication.
var EventsModule = fx.Module("events",
	fx.Provide(
		events.NewBus,
	),
)

// BackendModule provides core business logic and access to persistent data.
var BackendModule = fx.Module("backend",
	fx.Provide(
		provideBackendService,
	),
	fx.Invoke(backend.RegisterEventHandlers),
)

// MCPClientModule provides connectivity to remote MCP servers.
var MCPClientModule = fx.Module("mcp_client",
	fx.Provide(
		provideAPIClient,
		mcp.NewMCPComponents,
	),
	fx.Invoke(
		mcp.RegisterMCPServerHooks,
		mcp.RegisterEventSubscribers,
	),
)

// WebModule provides HTTP API, UI, and Server-Sent Events.
var WebModule = fx.Module("web",
	fx.Provide(
		handlers.NewUIHandler,
		provideAPIHandlers,
		provideSSEHandler,
		provideHTTPRouter,
		web.NewServer,
	),
	fx.Invoke(
		registerHTTPRoutes,
		web.RegisterWebServerHooks,
	),
)

// CursorModule manages Cursor MCP configuration file (.cursor/mcp.json).
var CursorModule = fx.Module("cursor",
	fx.Provide(
		cursor.NewCursorConfigManager,
	),
	fx.Invoke(
		cursor.RegisterEventHandlers,
	),
)

// InitModule handles application startup tasks and initial data seeding.
var InitModule = fx.Module("init",
	fx.Invoke(
		initializeApplication,
	),
)

// --- Application Bootstrap ---

// CoreModules bundles all application components for Fx dependency injection.
var CoreModules = fx.Options(
	// Foundational Modules
	LogModule,
	ConfigModule,
	EventsModule,
	DatabaseModule,

	// Core Service Logic
	BackendModule,

	// Interface Layers & Clients
	WebModule,
	MCPClientModule,

	// Cursor Integration
	CursorModule,

	// Initialization Logic
	InitModule,
)
