// Package middleware provides HTTP middleware components for the web server.
package middleware

import (
	"net/http"

	"github.com/co-browser/agent-browser/internal/log"
)

// Chain combines multiple middleware functions into a single middleware
func Chain(middlewares ...func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		for i := len(middlewares) - 1; i >= 0; i-- {
			next = middlewares[i](next)
		}
		return next
	}
}

// NewMiddleware creates standard middleware for the web server
func NewMiddleware(logger log.Logger) func(http.Handler) http.Handler {
	return Chain(
		RequestLogger(logger),
		// Add more standard middleware here as needed
	)
}
