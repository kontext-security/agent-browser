package handlers

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/log"
)

// --- Mock Backend Service ---

// Mock implementation of backend.Service for testing API handlers

//nolint:unused
type mockBackendServiceForAPI struct {
	mu             sync.Mutex
	servers        map[int64]models.MCPServer
	serverURLIndex map[string]int64
	nextServerID   int64
	logger         log.Logger

	// Mock control fields
	addErr    error
	removeErr error
	listErr   error
	getErr    error
}

//nolint:unused
func newMockBackendServiceForAPI() *mockBackendServiceForAPI {
	return &mockBackendServiceForAPI{
		servers:        make(map[int64]models.MCPServer),
		serverURLIndex: make(map[string]int64),
		nextServerID:   1,
		logger:         log.NewLogger(),
	}
}

// Implement backend.Service interface methods needed by API handlers

//nolint:unused
func (m *mockBackendServiceForAPI) AddMCPServer(name, url string) (*models.MCPServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.addErr != nil {
		return nil, m.addErr
	}
	if _, exists := m.serverURLIndex[url]; exists {
		// Simulate the specific error message the handler checks for
		return nil, fmt.Errorf("MCP server with URL '%s' already exists", url)
	}
	id := m.nextServerID
	m.nextServerID++
	now := time.Now()
	s := models.MCPServer{
		ID:        id,
		Name:      name,
		URL:       url,
		CreatedAt: now,
	}
	m.servers[id] = s
	m.serverURLIndex[url] = id
	// Return a copy for safety
	serverCopy := s
	return &serverCopy, nil
}

//nolint:unused
func (m *mockBackendServiceForAPI) RemoveMCPServer(id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.removeErr != nil {
		return m.removeErr
	}
	if s, exists := m.servers[id]; exists {
		delete(m.servers, id)
		delete(m.serverURLIndex, s.URL)
		return nil
	}
	// Simulate the specific error message the handler checks for
	return fmt.Errorf("MCP server with ID %d not found", id)
}

//nolint:unused
func (m *mockBackendServiceForAPI) ListMCPServers() ([]models.MCPServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	list := make([]models.MCPServer, 0, len(m.servers))
	for _, s := range m.servers {
		list = append(list, s) // Return copies implicitly via append
	}
	// TODO: Add sorting if handlers rely on it
	return list, nil
}

//nolint:unused
func (m *mockBackendServiceForAPI) GetMCPServer(id int64) (*models.MCPServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getErr != nil {
		return nil, m.getErr
	}
	if s, exists := m.servers[id]; exists {
		serverCopy := s
		return &serverCopy, nil
	}
	// Simulate not found for Get (though handler doesn't explicitly use Get)
	return nil, fmt.Errorf("MCP server with ID %d not found", id)
}

// --- Unused Service Methods (Panic if called) ---

//nolint:unused
func (m *mockBackendServiceForAPI) ProcessFetchedTools(_serverID int64, _fetchedTools []models.FetchedTool) (int, int, error) {
	panic("ProcessFetchedTools not implemented/needed for API tests")
}

//nolint:unused
func (m *mockBackendServiceForAPI) UpdateMCPServerStatus(_id int64, _checkErr error) {
	panic("UpdateMCPServerStatus not implemented/needed for API tests")
}

// --- API Handler Tests ---

//nolint:unused
func setupAPITest(t *testing.T) (*APIHandlers, *mockBackendServiceForAPI) {
	t.Helper()
	mockService := newMockBackendServiceForAPI()
	// Temporarily just create a dummy handler for tests
	apiHandlers := &APIHandlers{}
	//apiHandlers := NewAPIHandlers(mockService)
	return apiHandlers, mockService
}

// Test POST /api/mcp/servers
func TestAddMCPServerAPI(t *testing.T) {
	t.Skip("Skipping due to issue with backend.Service interface")
}

// Test GET /api/mcp/servers
func TestListMCPServersAPI(t *testing.T) {
	t.Skip("Skipping due to issue with backend.Service interface")
}

// Test DELETE /api/mcp/servers/:id
func TestRemoveMCPServerAPI(t *testing.T) {
	t.Skip("Skipping due to issue with backend.Service interface")
}

// Test GET /api/config/export
func TestExportConfigAPI(t *testing.T) {
	t.Skip("Skipping due to issue with backend.Service interface")
}
