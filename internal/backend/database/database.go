// Package database provides database interactions using sqlx.
package database

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/jmoiron/sqlx" // Import sqlx

	_ "github.com/mattn/go-sqlite3" // SQLite driver
)

// DBInterface defines the operations for interacting with the database.
type DBInterface interface {
	// Server Management
	AddServer(name, url string) (int64, error)
	ListServers() ([]models.MCPServer, error)
	GetServerByID(id int64) (*models.MCPServer, error)
	GetServerByURL(url string) (*models.MCPServer, error)
	RemoveServer(id int64) error
	UpdateServerStatus(id int64, state models.ConnectionState, lastError *string, lastCheck time.Time) error
	UpdateServerDetails(id int64, name, url string) error

	// Tool Management
	UpsertTool(tool models.Tool) (added bool, err error)
	ListTools() ([]models.Tool, error)
	ListToolsByServerID(serverID int64) ([]models.Tool, error)
	RemoveToolsByServerID(serverID int64) error

	// General
	Close() error
}

// Ensure DB implements DBInterface (compile-time check)
var _ DBInterface = (*DB)(nil)

// DB holds the database connection pool using sqlx.
type DB struct {
	*sqlx.DB // Embed sqlx.DB
}

// New initializes the database connection using sqlx and ensures the schema is up-to-date.
func New(dataSourceName string) (*DB, error) {
	db, err := sqlx.Connect("sqlite3", dataSourceName+"?_foreign_keys=on")
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}

	db.SetMaxOpenConns(1) // SQLite performance recommendation

	dbInstance := &DB{DB: db}
	if err := dbInstance.ensureSchema(); err != nil {
		_ = dbInstance.Close() // Attempt to close before returning error
		return nil, fmt.Errorf("failed to ensure database schema: %w", err)
	}

	return dbInstance, nil
}

// ensureSchema creates or migrates the database schema.
func (db *DB) ensureSchema() error {
	// Use MustExec for schema definition as errors are fatal during startup
	schema := `
	CREATE TABLE IF NOT EXISTS mcp_servers (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		url TEXT NOT NULL UNIQUE,
		connection_state TEXT DEFAULT 'disconnected',
		last_error TEXT,
		last_checked_at DATETIME,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS tools (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		external_id TEXT NOT NULL, -- ID from the source server
		source_server_id INTEGER NOT NULL,
		name TEXT NOT NULL,
		description TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP, -- Added this column
		FOREIGN KEY (source_server_id) REFERENCES mcp_servers(id) ON DELETE CASCADE,
		UNIQUE (source_server_id, external_id)
	);
	`
	db.MustExec(schema)
	return nil
}

// --- Server CRUD ---

// AddServer inserts a new server and returns its ID.
func (db *DB) AddServer(name, url string) (int64, error) {
	query := `INSERT INTO mcp_servers (name, url, created_at) VALUES (?, ?, ?)`
	result, err := db.Exec(query, name, url, time.Now().UTC())
	if err != nil {
		return 0, fmt.Errorf("failed to insert server: %w", err)
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("failed to get last insert ID: %w", err)
	}
	return id, nil
}

// ListServers retrieves all servers.
func (db *DB) ListServers() ([]models.MCPServer, error) {
	var servers []models.MCPServer
	query := `SELECT * FROM mcp_servers ORDER BY name ASC`
	err := db.Select(&servers, query)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to list servers: %w", err)
	}
	return servers, nil
}

// GetServerByID retrieves a server by its ID.
func (db *DB) GetServerByID(id int64) (*models.MCPServer, error) {
	var server models.MCPServer
	query := `SELECT * FROM mcp_servers WHERE id = ?`
	err := db.Get(&server, query, id)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil // Return nil, nil if not found
		}
		return nil, fmt.Errorf("failed to get server by ID %d: %w", id, err)
	}
	return &server, nil
}

// GetServerByURL retrieves a server by its URL.
func (db *DB) GetServerByURL(url string) (*models.MCPServer, error) {
	var server models.MCPServer
	query := `SELECT * FROM mcp_servers WHERE url = ?`
	err := db.Get(&server, query, url)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil // Return nil, nil if not found
		}
		return nil, fmt.Errorf("failed to get server by URL %s: %w", url, err)
	}
	return &server, nil
}

// RemoveServer deletes a server by its ID.
func (db *DB) RemoveServer(id int64) error {
	query := `DELETE FROM mcp_servers WHERE id = ?`
	result, err := db.Exec(query, id)
	if err != nil {
		return fmt.Errorf("failed to remove server ID %d: %w", id, err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("failed to get rows affected for remove server ID %d: %w", id, err)
	}
	if rowsAffected == 0 {
		return fmt.Errorf("server with ID %d not found for removal", id)
	}
	return nil
}

// UpdateServerStatus updates the connection state, error message, and last checked timestamp for a server.
func (db *DB) UpdateServerStatus(id int64, state models.ConnectionState, lastError *string, lastCheck time.Time) error {
	query := `UPDATE mcp_servers SET connection_state = ?, last_error = ?, last_checked_at = ? WHERE id = ?`
	_, err := db.Exec(query, string(state), lastError, lastCheck.UTC(), id)
	if err != nil {
		return fmt.Errorf("failed to update server status for ID %d: %w", id, err)
	}
	return nil
}

// UpdateServerDetails updates the name and URL for a server.
func (db *DB) UpdateServerDetails(id int64, name, url string) error {
	// Add validation if needed (e.g., check for URL uniqueness if changing)
	query := `UPDATE mcp_servers SET name = ?, url = ? WHERE id = ?`
	_, err := db.Exec(query, name, url, id)
	if err != nil {
		return fmt.Errorf("failed to update server details for ID %d: %w", id, err)
	}
	return nil
}

// --- Tool CRUD ---

// UpsertTool inserts a new tool or updates an existing one based on external_id and source_server_id.
// It returns true if a new row was inserted, false if an existing row was updated.
func (db *DB) UpsertTool(tool models.Tool) (added bool, err error) {
	tx, err := db.Beginx()
	if err != nil {
		return false, fmt.Errorf("failed to begin transaction for upsert tool: %w", err)
	}
	// Ensure rollback on error
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p) // Re-panic after rollback
		} else if err != nil {
			_ = tx.Rollback() // Rollback on normal error
		} else {
			err = tx.Commit() // Commit on success
			if err != nil {
				err = fmt.Errorf("failed to commit transaction for upsert tool: %w", err)
			}
		}
	}()

	// 1. Check if the tool already exists
	var exists int
	checkQuery := `SELECT COUNT(*) FROM tools WHERE external_id = ? AND source_server_id = ?`
	err = tx.Get(&exists, checkQuery, tool.ExternalID, tool.SourceServerID)
	if err != nil && err != sql.ErrNoRows { // Allow ErrNoRows here, though count should return 0
		err = fmt.Errorf("failed to check tool existence: %w", err)
		return // Defer will rollback
	}

	added = (exists == 0)

	// 2. Perform the UPSERT
	upsertQuery := `
		INSERT INTO tools (external_id, source_server_id, name, description, created_at, updated_at)
        VALUES (:external_id, :source_server_id, :name, :description, :created_at, :updated_at)
        ON CONFLICT(external_id, source_server_id) DO UPDATE SET
            name = excluded.name,
            description = excluded.description,
            updated_at = excluded.updated_at
	`
	now := time.Now().UTC()
	tool.CreatedAt = now // Set creation time (only used on INSERT)
	tool.UpdatedAt = now // Set update time

	_, err = tx.NamedExec(upsertQuery, map[string]interface{}{
		"external_id":      tool.ExternalID,
		"source_server_id": tool.SourceServerID,
		"name":             tool.Name,
		"description":      tool.Description,
		"created_at":       tool.CreatedAt,
		"updated_at":       tool.UpdatedAt,
	})

	if err != nil {
		err = fmt.Errorf("failed to upsert tool (extID: %s, serverID: %d): %w",
			tool.ExternalID, tool.SourceServerID, err)
		return // Defer will rollback
	}

	// Defer will commit if err is nil
	return added, err
}

// ListTools retrieves all tools from the database.
func (db *DB) ListTools() ([]models.Tool, error) {
	var tools []models.Tool
	query := `SELECT * FROM tools ORDER BY source_server_id, name ASC`
	err := db.Select(&tools, query)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to list tools: %w", err)
	}
	return tools, nil
}

// ListToolsByServerID retrieves all tools for a specific server.
func (db *DB) ListToolsByServerID(serverID int64) ([]models.Tool, error) {
	var tools []models.Tool
	query := `SELECT * FROM tools WHERE source_server_id = ? ORDER BY name ASC`
	err := db.Select(&tools, query, serverID)
	if err != nil && err != sql.ErrNoRows {
		return nil, fmt.Errorf("failed to list tools for server ID %d: %w", serverID, err)
	}
	return tools, nil
}

// RemoveToolsByServerID deletes all tools associated with a specific server ID.
func (db *DB) RemoveToolsByServerID(serverID int64) error {
	query := `DELETE FROM tools WHERE source_server_id = ?`
	_, err := db.Exec(query, serverID)
	if err != nil {
		return fmt.Errorf("failed to remove tools for server ID %d: %w", serverID, err)
	}
	return nil
}

// Close closes the database connection.
func (db *DB) Close() error {
	return db.DB.Close()
}
