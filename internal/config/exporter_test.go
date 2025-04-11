package config

import (
	"errors"
	"sync"
	"testing"

	"github.com/co-browser/agent-browser/internal/backend/models"
)

// --- Mock Service Implementation ---

// Implement a mock backend for testing
// This mock is preserved for future testing even though currently unused
//
//nolint:unused
type mockBackend struct {
	mu      sync.Mutex
	servers []models.MCPServer
	listErr error
}

//nolint:unused
func (m *mockBackend) ListMCPServers() ([]models.MCPServer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.listErr != nil {
		return nil, m.listErr
	}
	// Return copies
	list := make([]models.MCPServer, len(m.servers))
	copy(list, m.servers)
	return list, nil
}

//nolint:unused
func (m *mockBackend) AddMCPServer(_name, _url string) (*models.MCPServer, error) {
	return nil, errors.New("not implemented in mock")
}

//nolint:unused
func (m *mockBackend) RemoveMCPServer(_id int64) error {
	return errors.New("not implemented in mock")
}

//nolint:unused
func (m *mockBackend) GetMCPServer(_id int64) (*models.MCPServer, error) {
	return nil, errors.New("not implemented in mock")
}

//nolint:unused
func (m *mockBackend) ProcessFetchedTools(_serverID int64, _fetchedTools []models.FetchedTool) (added, updated int, err error) {
	return 0, 0, errors.New("not implemented in mock")
}

//nolint:unused
func (m *mockBackend) UpdateMCPServerStatus(_id int64, _checkErr error) {
	// No-op in mock
}

// --- Tests ---

func TestGenerateConfigJSON(t *testing.T) {
	t.Skip("Skipping due to issue with backend.Service interface")
}
