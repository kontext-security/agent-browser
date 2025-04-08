// Package app provides the core application setup using Fx.
package app

import (
	"github.com/co-browser/agent-browser/internal/log"
	"github.com/co-browser/agent-browser/internal/web"
	"github.com/co-browser/agent-browser/internal/web/handlers"
	"go.uber.org/fx"
)

// CoreModules bundles the main application components for fx.
var CoreModules = fx.Options(
	CommonModule,
	ConfigModule,
	BackendModule,
	MCPModule,
	UpdaterModule,
	WebModule,
	// Add other core modules like SyncModule if needed
)

// CommonModule provides common dependencies like logging.
var CommonModule = fx.Module("common",
	fx.Provide(
		log.NewLogger,
	),
)

// ConfigModule provides configuration loading services.
var ConfigModule = fx.Module("config",
	fx.Provide(
	// config.NewConfigLoader, // Example placeholder
	),
)

// BackendModule provides the backend service and its dependencies (like DB).
var BackendModule = fx.Module("backend",
	fx.Provide(
	// backend.NewDB,          // Example placeholder
	// backend.NewService,     // Example placeholder
	),
)

// MCPModule provides the MCP server frontend and its dependencies.
var MCPModule = fx.Module("mcp",
	fx.Provide(
	// mcp.NewClient,    // Example placeholder
	// mcp.NewServer,    // Example placeholder
	),
)

// UpdaterModule provides the tool and server updater service.
var UpdaterModule = fx.Module("updater",
	fx.Provide(
	// updater.NewService, // Example placeholder
	),
)

// WebModule provides the web server, UI handlers, and API handlers.
var WebModule = fx.Module("web",
	fx.Provide(
		handlers.NewUIHandler,
		// handlers.NewAPIHandler,
		web.NewMux,
		web.NewServer,
	),
	fx.Invoke(web.RegisterWebServerHooks),
)

// --- Placeholders for other modules like Sync ---
// var SyncModule = fx.Module("sync", ...)
