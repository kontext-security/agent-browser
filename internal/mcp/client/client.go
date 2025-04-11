// Package client implements the MCP client logic.
package client

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/log" // Import log
)

// Client defines the interface for fetching tool metadata from an MCP server.
type Client interface {
	// FetchTools retrieves the list of tools from the given MCP server URL.
	// It should return an error if the fetch fails or the response is invalid.
	FetchTools(serverURL string) ([]models.FetchedTool, error)
}

// httpClient implements the Client interface using standard net/http.
type httpClient struct {
	client *http.Client
	logger log.Logger // Inject logger
}

// NewHTTPClient creates a new MCP client with a default HTTP timeout.
func NewHTTPClient(logger log.Logger) Client { // Accept logger
	return &httpClient{
		client: &http.Client{
			Timeout: 15 * time.Second, // Sensible default timeout
		},
		logger: logger, // Store logger
	}
}

// FetchTools implements the Client interface.
// This assumes the MCP server exposes a simple GET endpoint (e.g., /tools) returning JSON.
// This might need significant adjustments based on the actual MCP protocol.
func (c *httpClient) FetchTools(serverURL string) ([]models.FetchedTool, error) {
	// Assume a standard endpoint like /tools, trim trailing slash if present
	baseURL := serverURL
	if baseURL[len(baseURL)-1] == '/' {
		baseURL = baseURL[:len(baseURL)-1]
	}
	targetURL := baseURL + "/tools" // TODO: Make this configurable or discoverable?

	c.logger.Debug().Str("url", targetURL).Msg("Fetching tools") // Use logger
	req, err := http.NewRequest("GET", targetURL, nil)
	if err != nil {
		// Log error if desired, but return wrapped error regardless
		return nil, fmt.Errorf("failed to create request for %s: %w", targetURL, err)
	}
	// TODO: Add any necessary headers (e.g., Accept: application/json)
	req.Header.Set("Accept", "application/json")

	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch tools from %s: %w", targetURL, err)
	}
	defer func() {
		_ = resp.Body.Close() // Explicitly ignore Close error
	}()

	if resp.StatusCode != http.StatusOK {
		// TODO: Read response body for more error details?
		return nil, fmt.Errorf("failed to fetch tools from %s: received status code %d", targetURL, resp.StatusCode)
	}

	var fetchedTools []models.FetchedTool
	if err := json.NewDecoder(resp.Body).Decode(&fetchedTools); err != nil {
		return nil, fmt.Errorf("failed to decode tools response from %s: %w", targetURL, err)
	}

	c.logger.Info().Int("count", len(fetchedTools)).Str("url", targetURL).Msg("Successfully fetched tools") // Use logger
	return fetchedTools, nil
}
