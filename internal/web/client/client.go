package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/log"
)

// Config holds configuration for the API client
type Config struct {
	BaseURL    string
	Timeout    time.Duration
	MaxRetries int
	RetryDelay time.Duration
}

// DefaultConfig returns a default configuration
func DefaultConfig() Config {
	return Config{
		BaseURL:    "http://localhost:8080",
		Timeout:    10 * time.Second,
		MaxRetries: 3,
		RetryDelay: time.Second,
	}
}

// Client provides methods to interact with the agent-browser API
type Client struct {
	config Config
	http   *http.Client
	logger log.Logger
}

// NewClient creates a new API client instance
func NewClient(config Config, logger log.Logger) *Client {
	return &Client{
		config: config,
		http: &http.Client{
			Timeout: config.Timeout,
		},
		logger: logger,
	}
}

// ListMCPServers retrieves all registered MCP servers
func (c *Client) ListMCPServers(ctx context.Context) ([]models.MCPServer, error) {
	var servers []models.MCPServer
	err := c.get(ctx, "/api/mcp/servers", &servers)
	return servers, err
}

// UpdateServerStatus updates the status of an MCP server
func (c *Client) UpdateServerStatus(ctx context.Context, id int64, state models.ConnectionState, lastError error) error {
	var errStr *string
	if lastError != nil {
		s := lastError.Error()
		errStr = &s
	}

	payload := struct {
		State     models.ConnectionState `json:"state"`
		LastError *string                `json:"last_error,omitempty"`
	}{
		State:     state,
		LastError: errStr,
	}

	return c.put(ctx, fmt.Sprintf("/api/mcp/servers/%d/status", id), payload, nil)
}

// ProcessFetchedTools updates the tools for a server
func (c *Client) ProcessFetchedTools(ctx context.Context, serverID int64, tools []models.FetchedTool) error {
	return c.post(ctx, fmt.Sprintf("/api/mcp/servers/%d/tools", serverID), tools, nil)
}

// Helper methods for HTTP operations
func (c *Client) get(ctx context.Context, path string, response interface{}) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.config.BaseURL+path, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	return c.do(req, response)
}

func (c *Client) post(ctx context.Context, path string, body interface{}, response interface{}) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", c.config.BaseURL+path, bytes.NewBuffer(jsonBody))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	return c.do(req, response)
}

func (c *Client) put(ctx context.Context, path string, body interface{}, response interface{}) error {
	jsonBody, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("failed to marshal request body: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "PUT", c.config.BaseURL+path, bytes.NewBuffer(jsonBody))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	return c.do(req, response)
}

func (c *Client) do(req *http.Request, response interface{}) error {
	var lastErr error
	for attempt := 1; attempt <= c.config.MaxRetries; attempt++ {
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
			c.logger.Warn().Err(err).Int("attempt", attempt).Msg("Request failed, retrying...")
			time.Sleep(c.config.RetryDelay)
			continue
		}
		defer resp.Body.Close()

		if resp.StatusCode >= 400 {
			lastErr = fmt.Errorf("request failed with status %d", resp.StatusCode)
			c.logger.Warn().Int("statusCode", resp.StatusCode).Int("attempt", attempt).Msg("Request failed, retrying...")
			time.Sleep(c.config.RetryDelay)
			continue
		}

		if response != nil {
			if err := json.NewDecoder(resp.Body).Decode(response); err != nil {
				return fmt.Errorf("failed to decode response: %w", err)
			}
		}
		return nil
	}

	return fmt.Errorf("request failed after %d attempts: %w", c.config.MaxRetries, lastErr)
}
