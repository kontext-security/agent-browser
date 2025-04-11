// Package models defines the data structures used by the agent-browser application.
// It includes entity definitions for MCP servers, tools, and related data types.
package models

import "time"

// MCPServer represents a registered MCP server in the database.
type MCPServer struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	URL           string     `json:"url"`
	LastError     *string    `json:"last_error,omitempty"`      // Use pointer for nullability
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"` // Use pointer for nullability
	CreatedAt     time.Time  `json:"created_at"`
}

// Tool represents tool metadata fetched from an MCP server.
type Tool struct {
	ID             int64     `json:"id"`
	ExternalID     string    `json:"external_id"`      // ID from the source MCP server
	SourceServerID int64     `json:"source_server_id"` // FK to MCPServer.ID
	Name           string    `json:"name"`
	Description    string    `json:"description,omitempty"`
	LastUpdatedAt  time.Time `json:"last_updated_at"` // When the tool metadata was last updated/fetched
	CreatedAt      time.Time `json:"created_at"`
}

// FetchedTool represents the structure of tool data as fetched from an external MCP server.
// This might need adjustments based on the actual MCP protocol response.
type FetchedTool struct {
	ID          string `json:"id"` // External ID
	Name        string `json:"name"`
	Description string `json:"description"`
	// Add other relevant fields from the MCP protocol response (e.g., version, icon URL)
}
