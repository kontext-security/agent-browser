package cursor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"sync"
	"time"

	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
)

const (
	agentBrowserEntryName = "Agent Browser"
	agentBrowserURL       = "http://localhost:8087/sse" // Default local agent MCP URL
	cursorConfigDir       = ".cursor"
	cursorMCPFile         = "mcp.json"
	debounceDelay         = 2 * time.Second // Debounce delay for config rewrites
)

// ServerEntry defines the structure for server entries within mcp.json
type ServerEntry struct {
	URL string `json:"url"`
}

// MCPServersConfig represents the structure of the mcp.json file
type MCPServersConfig struct {
	MCPServers map[string]ServerEntry `json:"mcpServers"`
}

// CursorConfigManager handles reading and writing the Cursor mcp.json file.
type CursorConfigManager struct {
	logger        log.Logger
	filePath      string
	mu            sync.Mutex // Mutex to protect file writes
	debounceTimer *time.Timer
	pendingWrite  bool
	configHash    string // Used to detect actual changes
}

// NewCursorConfigManager creates a new manager instance.
func NewCursorConfigManager(logger log.Logger) (*CursorConfigManager, error) {
	usr, err := user.Current()
	if err != nil {
		return nil, fmt.Errorf("failed to get current user: %w", err)
	}
	homeDir := usr.HomeDir
	if homeDir == "" {
		return nil, errors.New("failed to get home directory")
	}

	filePath := filepath.Join(homeDir, cursorConfigDir, cursorMCPFile)
	logger.Info().Str("path", filePath).Msg("Cursor MCP config path determined")

	return &CursorConfigManager{
		logger:       logger,
		filePath:     filePath,
		pendingWrite: false,
	}, nil
}

// computeConfigHash generates a simple hash of the config to detect changes
func (m *CursorConfigManager) computeConfigHash(config *MCPServersConfig) string {
	data, err := json.Marshal(config)
	if err != nil {
		// If we can't hash it, return a random value to force write
		return fmt.Sprintf("error-%d", time.Now().UnixNano())
	}
	return fmt.Sprintf("%x", data)
}

// readConfig reads and parses the mcp.json file.
// Returns an empty config if the file doesn't exist.
func (m *CursorConfigManager) readConfig() (*MCPServersConfig, error) {
	config := &MCPServersConfig{
		MCPServers: make(map[string]ServerEntry),
	}

	data, err := os.ReadFile(m.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			m.logger.Info().Str("path", m.filePath).Msg("Cursor mcp.json not found, will create.")
			return config, nil // File not found is okay, return empty config
		}
		return nil, fmt.Errorf("failed to read %s: %w", m.filePath, err)
	}

	if len(data) == 0 {
		// File exists but is empty
		return config, nil
	}

	err = json.Unmarshal(data, config)
	if err != nil {
		// Log the error but return an empty config to attempt overwrite
		m.logger.Error().Err(err).Str("path", m.filePath).Msg("Failed to parse existing mcp.json, attempting to overwrite.")
		return &MCPServersConfig{MCPServers: make(map[string]ServerEntry)}, nil
	}

	// Ensure the map is initialized if JSON was null/empty map
	if config.MCPServers == nil {
		config.MCPServers = make(map[string]ServerEntry)
	}

	return config, nil
}

// scheduleConfigWrite schedules a config write with debouncing
func (m *CursorConfigManager) scheduleConfigWrite(config *MCPServersConfig, forceWrite bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	// Compute hash to check for changes
	newHash := m.computeConfigHash(config)

	// Skip if content is unchanged and not forcing write
	if !forceWrite && newHash == m.configHash && m.configHash != "" {
		m.logger.Debug().Msg("Config unchanged and no force flag set, skipping write")
		return
	}

	// Store updated hash
	m.configHash = newHash

	// If a timer is already running, stop it
	if m.debounceTimer != nil {
		m.debounceTimer.Stop()
	}

	// Store config for later write
	finalConfig := *config // Make a copy

	// Set pending flag
	if !m.pendingWrite {
		m.pendingWrite = true
		if forceWrite {
			m.logger.Debug().Dur("delay", debounceDelay).Msg("Scheduling forced config write (debounced)")
		} else {
			m.logger.Debug().Dur("delay", debounceDelay).Msg("Scheduling config write (debounced)")
		}
	}

	// Create new timer
	m.debounceTimer = time.AfterFunc(debounceDelay, func() {
		m.doConfigWrite(&finalConfig)
	})
}

// doConfigWrite performs the actual file write operation
func (m *CursorConfigManager) doConfigWrite(config *MCPServersConfig) {
	m.mu.Lock()
	m.pendingWrite = false
	m.mu.Unlock()

	m.logger.Info().Msg("Writing Cursor mcp.json after debounce delay")

	// Ensure directory exists
	dir := filepath.Dir(m.filePath)
	if err := os.MkdirAll(dir, 0750); err != nil {
		m.logger.Error().Err(err).Str("dir", dir).Msg("Failed to create directory for mcp.json")
		return
	}

	// Marshal with indentation for readability
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		m.logger.Error().Err(err).Msg("Failed to marshal mcp.json data")
		return
	}

	// Write file
	err = os.WriteFile(m.filePath, data, 0640)
	if err != nil {
		m.logger.Error().Err(err).Str("path", m.filePath).Msg("Failed to write mcp.json file")
		return
	}

	m.logger.Info().Msg("Successfully wrote Cursor mcp.json file")
}

// writeConfig writes the configuration back to mcp.json.
// It ensures the directory exists.
func (m *CursorConfigManager) writeConfig(config *MCPServersConfig) error {
	// Only used for immediate writes during startup
	m.mu.Lock()
	defer m.mu.Unlock()

	// Ensure directory exists
	dir := filepath.Dir(m.filePath)
	if err := os.MkdirAll(dir, 0750); err != nil { // Use 0750 for permissions
		return fmt.Errorf("failed to create directory %s: %w", dir, err)
	}

	// Marshal with indentation for readability
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to marshal mcp.json data: %w", err)
	}

	// Write file
	err = os.WriteFile(m.filePath, data, 0640) // Use 0640 for permissions
	if err != nil {
		return fmt.Errorf("failed to write %s: %w", m.filePath, err)
	}

	// Store hash of written config
	m.configHash = m.computeConfigHash(config)

	return nil
}

// EnsureAgentEntry checks if the Agent Browser entry exists and is correct,
// adding/updating it if necessary, and then writes the file back.
func (m *CursorConfigManager) EnsureAgentEntry() error {
	m.logger.Info().Msg("Ensuring Agent Browser entry in Cursor mcp.json...")
	config, err := m.readConfig()
	if err != nil {
		// Errors during read (other than file not found) are problematic
		return fmt.Errorf("failed to read cursor config before ensuring entry: %w", err)
	}

	needsWrite := false
	entry, exists := config.MCPServers[agentBrowserEntryName]

	if !exists {
		m.logger.Info().Str("name", agentBrowserEntryName).Msg("Agent Browser entry missing, adding.")
		config.MCPServers[agentBrowserEntryName] = ServerEntry{URL: agentBrowserURL}
		needsWrite = true
	} else if entry.URL != agentBrowserURL {
		m.logger.Info().Str("name", agentBrowserEntryName).Str("oldURL", entry.URL).Str("newURL", agentBrowserURL).Msg("Agent Browser entry has incorrect URL, updating.")
		config.MCPServers[agentBrowserEntryName] = ServerEntry{URL: agentBrowserURL}
		needsWrite = true
	} else {
		m.logger.Debug().Str("name", agentBrowserEntryName).Msg("Agent Browser entry already exists and is correct.")
		// IMPORTANT: Force rewrite on startup even if content is unchanged
		// This ensures Cursor activates the connection
		needsWrite = true
	}

	if needsWrite {
		// For initial setup, we use immediate write to ensure it's ready ASAP
		m.logger.Info().Msg("Writing Cursor mcp.json file for startup activation...")
		err = m.writeConfig(config)
		if err != nil {
			return fmt.Errorf("failed to write cursor config after ensuring entry: %w", err)
		}
		m.logger.Info().Msg("Successfully wrote Cursor mcp.json file.")
	}
	return nil
}

// HandleLocalToolsRefreshed handles the event indicating local tools may have changed.
// It triggers a debounced rewrite of the mcp.json file.
func (m *CursorConfigManager) HandleLocalToolsRefreshed(event events.Event) {
	_, ok := event.(*events.LocalToolsRefreshedEvent)
	if !ok {
		m.logger.Error().Str("eventType", string(event.Type())).Msg("Received event of unexpected type in HandleLocalToolsRefreshed")
		return
	}

	m.logger.Info().Msg("Local tools refreshed event received, scheduling Cursor mcp.json rewrite.")

	// Read current config
	config, err := m.readConfig()
	if err != nil {
		m.logger.Error().Err(err).Msg("Failed to read mcp.json during tools refresh")
		return
	}

	// Ensure Agent Browser entry is present
	entry, exists := config.MCPServers[agentBrowserEntryName]
	if !exists || entry.URL != agentBrowserURL {
		m.logger.Info().Msg("Ensuring Agent Browser entry during tools refresh")
		config.MCPServers[agentBrowserEntryName] = ServerEntry{URL: agentBrowserURL}
	}

	// Schedule debounced write with force flag because tools have changed
	// This ensures Cursor picks up tool changes even if mcp.json content hasn't changed
	m.scheduleConfigWrite(config, true)
}

// RegisterEventHandlers subscribes the manager to relevant events.
func RegisterEventHandlers(bus events.Bus, manager *CursorConfigManager) {
	if manager == nil {
		// Log or handle error: manager should not be nil
		return
	}
	bus.Subscribe(events.LocalToolsRefreshed, manager.HandleLocalToolsRefreshed)
	manager.logger.Info().Msg("CursorConfigManager subscribed to LocalToolsRefreshed event.")
}
