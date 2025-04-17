// Package middleware provides HTTP middleware components for the web server.
package middleware

import (
	"net/http"
	"time"

	"github.com/co-browser/agent-browser/internal/log"
)

// RequestLogger creates middleware that logs HTTP requests
func RequestLogger(logger log.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()

			// Create a wrapped response writer to capture status code
			rw := newResponseWriter(w)

			// Process the request
			next.ServeHTTP(rw, r)

			// Log the request details
			logger.Info().
				Str("method", r.Method).
				Str("path", r.URL.Path).
				Str("remote_addr", r.RemoteAddr).
				Int("status", rw.statusCode).
				Dur("duration", time.Since(start)).
				Msg("HTTP request")
		})
	}
}

// responseWriter is a minimal wrapper around http.ResponseWriter that allows
// capturing the status code
type responseWriter struct {
	http.ResponseWriter
	statusCode int
}

func newResponseWriter(w http.ResponseWriter) *responseWriter {
	return &responseWriter{w, http.StatusOK}
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.statusCode = code
	rw.ResponseWriter.WriteHeader(code)
}
