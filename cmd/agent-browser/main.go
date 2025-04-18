// Package main is the entry point for the agent-browser application.
// It initializes and runs the application using the fx dependency injection framework.
package main

import (
	"github.com/co-browser/agent-browser/internal/app"
	"github.com/co-browser/agent-browser/internal/log"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

// --- Logger Configuration ---

// provideFxLogger creates a custom fxevent.Logger adapter using our application logger.
// This ensures fx framework logs are routed through our structured logging system.
func provideFxLogger(logger log.Logger) fxevent.Logger {
	return log.NewFxZerologAdapter(logger)
}

// --- Application Setup ---

// buildApplication constructs the fx application with all required modules and configuration.
func buildApplication() *fx.App {
	return fx.New(
		// Core application modules
		app.CoreModules,

		// Configure Fx to use our custom logger
		fx.WithLogger(provideFxLogger),
	)
}

// --- Main Entry Point ---

// main is the application entry point that builds and runs the application.
func main() {
	// Build the application with all modules and configuration
	fxApp := buildApplication()

	// Run the application (blocks until application stops)
	fxApp.Run()

	// fxApp.Err() could be checked here if needed
}
