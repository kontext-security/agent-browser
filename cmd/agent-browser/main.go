package main

import (
	"github.com/co-browser/agent-browser/internal/app"
	"github.com/co-browser/agent-browser/internal/log"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
)

func main() {
	// Create the fx application using the core modules.
	// Lifecycle management is handled within the invoked functions in the modules.
	fxApp := fx.New(
		app.CoreModules,

		// Configure Fx to use our custom log.Logger via the adapter
		fx.WithLogger(func(logger log.Logger) fxevent.Logger {
			// Use the adapter we created
			return log.NewFxZerologAdapter(logger)
		}),
	)

	// Run the application.
	// This blocks until the application stops.
	fxApp.Run()

	// fxApp.Err() could be checked here if needed
}
