// Package database provides types and functions for database interactions.
package database

import (
	"database/sql"
	"errors"
	"time"

	_ "github.com/mattn/go-sqlite3" // SQLite driver

	"github.com/co-browser/agent-browser/internal/backend/models"
)

// DBInterface defines the methods the backend service needs from the database.
// This allows for mocking in tests.
type DBInterface interface {
	AddServer(name, url string) (int64, error)
	RemoveServer(id int64) error
	GetServerByID(id int64) (*models.MCPServer, error)
	GetServerByURL(url string) (*models.MCPServer, error)
	ListServers() ([]models.MCPServer, error)
	UpdateServerStatus(id int64, lastError *string, lastCheckedAt time.Time) error
	UpsertTool(tool models.Tool) error
	ListToolsByServerID(serverID int64) ([]models.Tool, error)
	// Add other methods here if the service starts using them (e.g., ListTools)
}

// Ensure DB implements DBInterface (compile-time check)
var _ DBInterface = (*DB)(nil)

const schema = `
CREATE TABLE IF NOT EXISTS mcp_servers (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    url TEXT NOT NULL UNIQUE,
    last_error TEXT,
    last_checked_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS tools (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    external_id TEXT NOT NULL,
    source_server_id INTEGER NOT NULL,
    name TEXT NOT NULL,
    description TEXT,
    last_updated_at DATETIME NOT NULL,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    FOREIGN KEY (source_server_id) REFERENCES mcp_servers(id) ON DELETE CASCADE,
    UNIQUE (source_server_id, external_id)
);

CREATE INDEX IF NOT EXISTS idx_tools_server_id ON tools(source_server_id);
`

// DB is the database implementation of the DBInterface.
// It handles SQL operations for the agent-browser data persistence.
type DB struct {
	*sql.DB
	// logger log.Logger // Optional: Inject logger if DB methods need logging
}

// New initializes and returns a new database connection.
func New(dataSourceName string) (*DB, error) {
	db, err := sql.Open("sqlite3", dataSourceName+"?_foreign_keys=on")
	if err != nil {
		return nil, err
	}

	if _, err := db.Exec(schema); err != nil {
		_ = db.Close() // Explicitly ignore the error from Close
		return nil, err
	}

	// Logging removed, should be handled by caller (e.g., fx provider)
	// log.Println("Database initialized and schema applied.")
	return &DB{DB: db}, nil
}

// --- MCP Server CRUD ---

// AddServer inserts a new MCP server and returns its ID.
func (db *DB) AddServer(name, url string) (int64, error) {
	stmt, err := db.Prepare(`INSERT INTO mcp_servers (name, url, created_at) VALUES (?, ?, ?)`) // Use Prepare for repeated calls
	if err != nil {
		return 0, err
	}
	defer func() {
		_ = stmt.Close() // Explicitly ignore Close error
	}()

	result, err := stmt.Exec(name, url, time.Now().UTC())
	if err != nil {
		return 0, err // Consider specific error handling for UNIQUE constraint violation
	}

	return result.LastInsertId()
}

// RemoveServer deletes an MCP server and its associated tools (due to CASCADE).
func (db *DB) RemoveServer(id int64) error {
	_, err := db.Exec(`DELETE FROM mcp_servers WHERE id = ?`, id)
	return err
}

// scanServer scans a single server row into an MCPServer struct.
func scanServer(scanner interface{ Scan(...interface{}) error }) (*models.MCPServer, error) {
	var s models.MCPServer
	var lastCheckedAt sql.NullTime // Use sql.NullTime for nullable DATETIME
	var lastError sql.NullString   // Use sql.NullString for nullable TEXT
	var createdAt time.Time        // Not nullable

	err := scanner.Scan(
		&s.ID,
		&s.Name,
		&s.URL,
		&lastError,
		&lastCheckedAt,
		&createdAt,
	)
	if err != nil {
		return nil, err
	}

	s.CreatedAt = createdAt // Assign directly
	if lastCheckedAt.Valid {
		s.LastCheckedAt = &lastCheckedAt.Time
	}
	if lastError.Valid {
		s.LastError = &lastError.String
	}
	return &s, nil
}

// GetServerByID retrieves a server by its ID.
func (db *DB) GetServerByID(id int64) (*models.MCPServer, error) {
	row := db.QueryRow(`SELECT id, name, url, last_error, last_checked_at, created_at FROM mcp_servers WHERE id = ?`, id)
	s, err := scanServer(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // Return nil, nil if not found
		}
		return nil, err
	}
	return s, nil
}

// GetServerByURL retrieves a server by its URL.
func (db *DB) GetServerByURL(url string) (*models.MCPServer, error) {
	row := db.QueryRow(`SELECT id, name, url, last_error, last_checked_at, created_at FROM mcp_servers WHERE url = ?`, url)
	s, err := scanServer(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil // Return nil, nil if not found
		}
		return nil, err
	}
	return s, nil
}

// ListServers retrieves all MCP servers.
func (db *DB) ListServers() ([]models.MCPServer, error) {
	rows, err := db.Query(`SELECT id, name, url, last_error, last_checked_at, created_at FROM mcp_servers ORDER BY name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close() // Explicitly ignore Close error
	}()

	servers := []models.MCPServer{}
	for rows.Next() {
		s, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		servers = append(servers, *s)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return servers, nil
}

// UpdateServerStatus updates the error message and last checked timestamp for a server.
func (db *DB) UpdateServerStatus(id int64, lastError *string, lastCheckedAt time.Time) error {
	_, err := db.Exec(`UPDATE mcp_servers SET last_error = ?, last_checked_at = ? WHERE id = ?`,
		lastError, lastCheckedAt.UTC(), id)
	return err
}

// --- Tool CRUD ---

// UpsertTool inserts a new tool or updates an existing one based on source_server_id and external_id.
func (db *DB) UpsertTool(tool models.Tool) error {
	stmt, err := db.Prepare(`
		INSERT INTO tools (external_id, source_server_id, name, description, last_updated_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(source_server_id, external_id) DO UPDATE SET
			name = excluded.name,
			description = excluded.description,
			last_updated_at = excluded.last_updated_at
	`)
	if err != nil {
		return err
	}
	defer func() {
		_ = stmt.Close() // Explicitly ignore Close error
	}()

	now := time.Now().UTC()
	_, err = stmt.Exec(
		tool.ExternalID,
		tool.SourceServerID,
		tool.Name,
		tool.Description,
		now, // last_updated_at is set to now on upsert
		now, // created_at (only used on initial insert)
	)
	return err
}

// scanTool scans a single tool row into a Tool struct.
func scanTool(scanner interface{ Scan(...interface{}) error }) (*models.Tool, error) {
	var t models.Tool
	err := scanner.Scan(
		&t.ID,
		&t.ExternalID,
		&t.SourceServerID,
		&t.Name,
		&t.Description,
		&t.LastUpdatedAt,
		&t.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// ListTools retrieves all tools from the database.
func (db *DB) ListTools() ([]models.Tool, error) {
	rows, err := db.Query(`SELECT id, external_id, source_server_id, name, description, last_updated_at, created_at FROM tools ORDER BY source_server_id, name ASC`)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close() // Explicitly ignore Close error
	}()

	tools := []models.Tool{}
	for rows.Next() {
		t, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		tools = append(tools, *t)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return tools, nil
}

// ListToolsByServerID retrieves all tools associated with a specific server ID.
func (db *DB) ListToolsByServerID(serverID int64) ([]models.Tool, error) {
	rows, err := db.Query(`SELECT id, external_id, source_server_id, name, description, last_updated_at, created_at FROM tools WHERE source_server_id = ? ORDER BY name ASC`, serverID)
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rows.Close() // Explicitly ignore Close error
	}()

	tools := []models.Tool{}
	for rows.Next() {
		t, err := scanTool(rows)
		if err != nil {
			return nil, err
		}
		tools = append(tools, *t)
	}

	if err = rows.Err(); err != nil {
		return nil, err
	}

	return tools, nil
}

// RemoveToolsByServerID deletes all tools associated with a specific server ID.
func (db *DB) RemoveToolsByServerID(serverID int64) error {
	_, err := db.Exec(`DELETE FROM tools WHERE source_server_id = ?`, serverID)
	return err
}

// --- TODO: Add other necessary query methods ---
