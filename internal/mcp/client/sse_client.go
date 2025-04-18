// Package client implements the MCP client logic.
package client

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/log"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

// ConnectionError represents a specific type of error related to SSE connections
type ConnectionError struct {
	Err       error
	Temporary bool
}

func (e *ConnectionError) Error() string {
	return fmt.Sprintf("sse connection error: %v (temporary: %v)", e.Err, e.Temporary)
}

func (e *ConnectionError) Unwrap() error {
	return e.Err
}

// SSEMCPClientWrapper enhances the SSE MCP client with better error handling and connection monitoring
type SSEMCPClientWrapper struct {
	*client.SSEMCPClient
	URL                 string
	Logger              log.Logger
	OnErrorCallback     func(error)
	OnCloseCallback     func()
	ErrorChannelDone    bool
	healthCheckInterval time.Duration
	lastActivity        time.Time
	mu                  sync.Mutex
	errorMonitorOnce    sync.Once
}

// ErrConnectionLost indicates the SSE connection was dropped unexpectedly
var ErrConnectionLost = errors.New("sse connection lost")

// NewEnhancedSSEClient creates a new enhanced SSE client that monitors for errors
func NewEnhancedSSEClient(url string, logger log.Logger, onError func(error), onClose func()) (*SSEMCPClientWrapper, error) {
	baseClient, err := client.NewSSEMCPClient(url)
	if err != nil {
		return nil, fmt.Errorf("failed to create base SSE client: %w", err)
	}

	wrapper := &SSEMCPClientWrapper{
		SSEMCPClient:        baseClient,
		URL:                 url,
		Logger:              logger,
		OnErrorCallback:     onError,
		OnCloseCallback:     onClose,
		ErrorChannelDone:    false,
		healthCheckInterval: 1 * time.Second, // Start with 1 second, will adapt based on connection stability
		lastActivity:        time.Now(),
	}

	return wrapper, nil
}

// Start overrides the base client's Start method to enable error monitoring
func (w *SSEMCPClientWrapper) Start(ctx context.Context) error {
	w.mu.Lock()
	w.lastActivity = time.Now()
	w.mu.Unlock()

	err := w.SSEMCPClient.Start(ctx)
	if err != nil {
		return err
	}

	// Start monitoring for errors only once
	w.errorMonitorOnce.Do(func() {
		go w.monitorErrors(ctx)
	})

	return nil
}

// monitorErrors watches for errors from the underlying client
func (w *SSEMCPClientWrapper) monitorErrors(ctx context.Context) {
	w.Logger.Debug().Str("url", w.URL).Msg("Starting SSE error monitor")

	// Check if the context is already done before starting monitoring
	select {
	case <-ctx.Done():
		w.Logger.Debug().Str("url", w.URL).Msg("Context already done, not starting error monitor")
		return
	default:
		// Continue with monitoring
	}

	// Use adaptive health check interval
	ticker := time.NewTicker(w.healthCheckInterval)
	defer ticker.Stop()

	// Keep track of successful checks to adjust interval adaptively
	successfulChecks := 0

	for {
		select {
		case <-ctx.Done():
			w.Logger.Debug().Str("url", w.URL).Msg("Context cancelled, stopping error monitor")
			w.markErrorChannelDone()
			w.invokeOnClose()
			return
		case <-ticker.C:
			// Adaptive health check interval - increase it up to 5 seconds after consistent successful checks
			if successfulChecks > 5 && w.healthCheckInterval < 5*time.Second {
				w.healthCheckInterval = time.Duration(float64(w.healthCheckInterval) * 1.5)
				if w.healthCheckInterval > 5*time.Second {
					w.healthCheckInterval = 5 * time.Second
				}
				ticker.Reset(w.healthCheckInterval)
				w.Logger.Debug().Str("url", w.URL).Dur("interval", w.healthCheckInterval).Msg("Increased health check interval")
			}

			// Check time since last activity - if we haven't seen activity in 2x the health check interval, consider the connection dead
			w.mu.Lock()
			timeSinceActivity := time.Since(w.lastActivity)
			w.mu.Unlock()

			if timeSinceActivity > 2*w.healthCheckInterval {
				// Connection might be stalled - perform a quick ping
				w.Logger.Debug().
					Str("url", w.URL).
					Dur("time_since_activity", timeSinceActivity).
					Msg("No recent activity detected, checking connection")

				if !w.checkConnection(ctx) {
					// Connection is confirmed dead
					err := &ConnectionError{Err: ErrConnectionLost, Temporary: false}
					w.Logger.Warn().Err(err).Str("url", w.URL).Msg("Connection stalled - no recent activity")
					w.invokeOnError(err)
					return
				}
			}

			// Light touch health check
			if w.checkConnection(ctx) {
				successfulChecks++
			} else {
				successfulChecks = 0
				// Reset to faster health check interval on failure
				w.healthCheckInterval = 1 * time.Second
				ticker.Reset(w.healthCheckInterval)

				err := &ConnectionError{Err: ErrConnectionLost, Temporary: false}
				w.Logger.Warn().Err(err).Str("url", w.URL).Msg("Connection check failed")
				w.invokeOnError(err)
				return
			}
		}
	}
}

// checkConnection performs a lightweight connection check
func (w *SSEMCPClientWrapper) checkConnection(ctx context.Context) bool {
	// Quick check with short timeout
	pingCtx, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()

	_, err := w.SSEMCPClient.ListTools(pingCtx, mcp.ListToolsRequest{})

	if err == nil {
		// Connection is healthy
		w.mu.Lock()
		w.lastActivity = time.Now()
		w.mu.Unlock()
		return true
	}

	// Check if it's a context cancellation
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		// This just means our check timed out, not necessarily a connection error
		return true
	}

	// Check for specific network errors that suggest a broken connection
	if isConnectionBroken(err) {
		return false
	}

	// If we're not sure, default to assuming it's still connected
	return true
}

// isConnectionBroken checks if an error indicates a broken connection
func isConnectionBroken(err error) bool {
	if err == nil {
		return false
	}

	// Check for EOF which indicates connection closed unexpectedly
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}

	// Check for network errors
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}

	// Check error string for common connection failure messages
	errStr := err.Error()
	connectionErrorPatterns := []string{
		"connection refused",
		"connection reset",
		"broken pipe",
		"no such host",
		"i/o timeout",
		"unexpected EOF",
		"connection closed",
	}

	for _, pattern := range connectionErrorPatterns {
		if errStrContainsCaseInsensitive(errStr, pattern) {
			return true
		}
	}

	return false
}

// errStrContainsCaseInsensitive is a helper to check for case-insensitive substrings
func errStrContainsCaseInsensitive(s, substr string) bool {
	// Simple case-insensitive contains check
	if len(s) < len(substr) {
		return false
	}

	for i := 0; i <= len(s)-len(substr); i++ {
		if equalCaseInsensitive(s[i:i+len(substr)], substr) {
			return true
		}
	}

	return false
}

// equalCaseInsensitive checks if two strings are equal ignoring case
func equalCaseInsensitive(a, b string) bool {
	if len(a) != len(b) {
		return false
	}

	for i := 0; i < len(a); i++ {
		if lowerChar(a[i]) != lowerChar(b[i]) {
			return false
		}
	}

	return true
}

// lowerChar converts a byte to lowercase if it's an ASCII letter
func lowerChar(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		return c + ('a' - 'A')
	}
	return c
}

// markErrorChannelDone marks the error channel as done
func (w *SSEMCPClientWrapper) markErrorChannelDone() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ErrorChannelDone = true
}

// invokeOnError safely calls the error callback if it exists
func (w *SSEMCPClientWrapper) invokeOnError(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ErrorChannelDone {
		return
	}
	w.ErrorChannelDone = true
	if w.OnErrorCallback != nil {
		w.OnErrorCallback(err)
	}
}

// invokeOnClose safely calls the close callback if it exists
func (w *SSEMCPClientWrapper) invokeOnClose() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.OnCloseCallback != nil {
		w.OnCloseCallback()
	}
}

// updateLastActivity updates the timestamp of the last activity
func (w *SSEMCPClientWrapper) updateLastActivity() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.lastActivity = time.Now()
}

// ListTools overrides the base client's ListTools to add error detection
func (w *SSEMCPClientWrapper) ListTools(ctx context.Context, request mcp.ListToolsRequest) (*mcp.ListToolsResult, error) {
	result, err := w.SSEMCPClient.ListTools(ctx, request)

	if err == nil {
		w.updateLastActivity()
		return result, nil
	}

	// If not a context cancellation/timeout and connection is broken
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && isConnectionBroken(err) {
		connectionErr := &ConnectionError{Err: err, Temporary: false}
		w.Logger.Debug().Err(connectionErr).Str("url", w.URL).Msg("Connection error detected in ListTools")
		w.invokeOnError(connectionErr)
	} else {
		w.updateLastActivity() // Still record activity if it's just a timeout
	}

	return result, err
}

// CallTool overrides the base client's CallTool to add error detection
func (w *SSEMCPClientWrapper) CallTool(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	result, err := w.SSEMCPClient.CallTool(ctx, request)

	if err == nil {
		w.updateLastActivity()
		return result, nil
	}

	// If not a context cancellation/timeout and connection is broken
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && isConnectionBroken(err) {
		connectionErr := &ConnectionError{Err: err, Temporary: false}
		w.Logger.Debug().Err(connectionErr).Str("url", w.URL).Msg("Connection error detected in CallTool")
		w.invokeOnError(connectionErr)
	} else {
		w.updateLastActivity() // Still record activity if it's just a timeout
	}

	return result, err
}

// Close overrides the base client's Close to ensure proper cleanup
func (w *SSEMCPClientWrapper) Close() {
	w.markErrorChannelDone()
	w.invokeOnClose()
	w.SSEMCPClient.Close()
	w.Logger.Debug().Str("url", w.URL).Msg("SSE client closed")
}
