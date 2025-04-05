package main

import (
	"github.com/co-browser/agent-browser/internal/app"
	"go.uber.org/fx"
	// No longer need context, errors, net/http, or log imports directly here
)

func main() {
	// Create the fx application using the core modules.
	// Lifecycle management is handled within the invoked functions in the modules.
	fxApp := fx.New(
		app.CoreModules,
		// Add fx.NopLogger() here for quiet startup, or fx.WithLogger(...) for custom fx logging
	)

	// Run the application.
	// This blocks until the application stops.
	fxApp.Run()

	// fxApp.Err() could be checked here if needed
}
