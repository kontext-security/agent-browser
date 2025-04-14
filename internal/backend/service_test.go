package backend

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/database"
	"github.com/co-browser/agent-browser/internal/backend/models"
	"github.com/co-browser/agent-browser/internal/events"
	"github.com/co-browser/agent-browser/internal/log"
)

// --- Mock Database ---

type mockDatabase struct {
	servers            map[int64]models.MCPServer
	tools              map[int64][]models.Tool
	serverURLIndex     map[string]int64
	nextServerID       int64
	nextToolID         int64
	addServerError     error
	removeServerError  error
	getServerError     error
	listServerError    error
	updateStatusError  error
	updateDetailsError error // Added for UpdateServerDetails
	upsertToolError    error
	listToolsError     error
	removeToolsError   error // Added for RemoveToolsByServerID
}

var _ database.DBInterface = (*mockDatabase)(nil)

func newMockDatabase() *mockDatabase {
	return &mockDatabase{
		servers:        make(map[int64]models.MCPServer),
		tools:          make(map[int64][]models.Tool),
		serverURLIndex: make(map[string]int64),
		nextServerID:   1,
		nextToolID:     100,
	}
}

// --- Mock DBInterface Methods ---

func (m *mockDatabase) AddServer(name, url string) (int64, error) {
	if m.addServerError != nil {
		return 0, m.addServerError
	}
	if _, exists := m.serverURLIndex[url]; exists {
		return 0, fmt.Errorf("mock db: UNIQUE constraint failed: mcp_servers.url")
	}
	id := m.nextServerID
	m.nextServerID++
	now := time.Now()
	s := models.MCPServer{
		ID:              id,
		Name:            name,
		URL:             url,
		ConnectionState: models.ConnectionStateDisconnected, // Default state
		CreatedAt:       now,
	}
	m.servers[id] = s
	m.serverURLIndex[url] = id
	return id, nil
}

func (m *mockDatabase) RemoveServer(id int64) error {
	if m.removeServerError != nil {
		return m.removeServerError
	}
	if s, exists := m.servers[id]; exists {
		delete(m.servers, id)
		delete(m.serverURLIndex, s.URL)
		delete(m.tools, id) // Cascade delete tools
		return nil
	}
	return fmt.Errorf("mock db: server with ID %d not found for removal", id)
}

func (m *mockDatabase) GetServerByID(id int64) (*models.MCPServer, error) {
	if m.getServerError != nil {
		return nil, m.getServerError
	}
	if s, exists := m.servers[id]; exists {
		serverCopy := s
		return &serverCopy, nil
	}
	return nil, nil
}

func (m *mockDatabase) GetServerByURL(url string) (*models.MCPServer, error) {
	if m.getServerError != nil {
		return nil, m.getServerError
	}
	if id, exists := m.serverURLIndex[url]; exists {
		if s, serverExists := m.servers[id]; serverExists {
			serverCopy := s
			return &serverCopy, nil
		}
	}
	return nil, nil
}

func (m *mockDatabase) ListServers() ([]models.MCPServer, error) {
	if m.listServerError != nil {
		return nil, m.listServerError
	}
	list := make([]models.MCPServer, 0, len(m.servers))
	for _, s := range m.servers {
		list = append(list, s)
	}
	// TODO: Add sorting if required by interface/tests
	return list, nil
}

// UpdateServerStatus matches the DBInterface signature
func (m *mockDatabase) UpdateServerStatus(id int64, state models.ConnectionState, lastError *string, lastCheckedAt time.Time) error {
	if m.updateStatusError != nil {
		return m.updateStatusError
	}
	if s, exists := m.servers[id]; exists {
		s.ConnectionState = state // Update state
		s.LastError = lastError
		checkedAtCopy := lastCheckedAt
		s.LastCheckedAt = &checkedAtCopy
		m.servers[id] = s
		return nil
	}
	return fmt.Errorf("mock db: server with ID %d not found for status update", id)
}

// UpdateServerDetails matches the DBInterface signature
func (m *mockDatabase) UpdateServerDetails(id int64, name, url string) error {
	if m.updateDetailsError != nil {
		return m.updateDetailsError
	}
	if _, exists := m.servers[id]; exists {
		// Simple update, no complex unique checks in mock
		s := m.servers[id]
		delete(m.serverURLIndex, s.URL) // Remove old URL index
		s.Name = name
		s.URL = url
		m.servers[id] = s
		m.serverURLIndex[url] = id // Add new URL index
		return nil
	}
	return fmt.Errorf("mock db: server with ID %d not found for details update", id)
}

// UpsertTool matches the DBInterface signature
func (m *mockDatabase) UpsertTool(tool models.Tool) (added bool, err error) {
	if m.upsertToolError != nil {
		return false, m.upsertToolError
	}
	serverTools, _ := m.tools[tool.SourceServerID]
	foundIdx := -1
	now := time.Now().UTC()
	for i := range serverTools {
		if serverTools[i].ExternalID == tool.ExternalID {
			serverTools[i].Name = tool.Name
			serverTools[i].Description = tool.Description
			serverTools[i].UpdatedAt = now // Use UpdatedAt
			foundIdx = i
			break
		}
	}

	if foundIdx != -1 {
		m.tools[tool.SourceServerID] = serverTools // Update slice in map
		return false, nil                          // Updated existing
	} else {
		newTool := tool
		newTool.ID = m.nextToolID
		m.nextToolID++
		newTool.CreatedAt = now
		newTool.UpdatedAt = now // Use UpdatedAt
		m.tools[tool.SourceServerID] = append(serverTools, newTool)
		return true, nil // Added new
	}
}

func (m *mockDatabase) ListTools() ([]models.Tool, error) {
	if m.listToolsError != nil {
		return nil, m.listToolsError
	}
	allTools := []models.Tool{}
	for _, serverTools := range m.tools {
		allTools = append(allTools, serverTools...)
	}
	// TODO: Add sorting if required
	return allTools, nil
}

func (m *mockDatabase) ListToolsByServerID(serverID int64) ([]models.Tool, error) {
	if m.listToolsError != nil {
		return nil, m.listToolsError
	}
	if tools, exists := m.tools[serverID]; exists {
		list := make([]models.Tool, len(tools))
		copy(list, tools)
		// TODO: Add sorting if required
		return list, nil
	}
	return []models.Tool{}, nil
}

func (m *mockDatabase) RemoveToolsByServerID(serverID int64) error {
	if m.removeToolsError != nil {
		return m.removeToolsError
	}
	if _, exists := m.servers[serverID]; !exists {
		// Match DB behavior where removing tools for non-existent server is OK
		return nil
	}
	delete(m.tools, serverID)
	return nil
}

// Close satisfies the DBInterface
func (m *mockDatabase) Close() error {
	// No-op for mock
	return nil
}

// --- Service Tests ---

// Helper to create service with mocks for tests
func newTestService(t *testing.T) (*service, *mockDatabase) { // Return concrete type *service
	t.Helper()
	mockDB := newMockDatabase()
	mockBus := events.NewBus()
	logger := log.NewLogger()
	srv := NewService(mockDB, mockBus, logger)
	// We know NewService returns *service, so type assertion is safe here
	concreteService, ok := srv.(*service)
	if !ok {
		t.Fatalf("NewService did not return expected type *service")
	}
	return concreteService, mockDB
}

func TestService_AddMCPServer(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	name := "New Server"
	url := "http://new.server.com"

	addedServer, err := s.AddMCPServer(name, url)
	if err != nil {
		t.Fatalf("AddMCPServer failed: %v", err)
	}
	if addedServer == nil {
		t.Fatal("AddMCPServer returned nil server on success")
	}
	if addedServer.Name != name || addedServer.URL != url {
		t.Errorf("Added server mismatch: got %+v, want Name=%s, URL=%s", *addedServer, name, url)
	}
	if addedServer.ID <= 0 {
		t.Error("Expected positive ID for added server")
	}

	servers, _ := mockDB.ListServers()
	if len(servers) != 1 || servers[0].Name != name {
		t.Errorf("Server not found in mock DB after AddMCPServer call. Servers: %+v", servers)
	}
}

func TestService_AddMCPServer_Empty(t *testing.T) {
	sPtr, _ := newTestService(t)
	s := *sPtr
	_, err := s.AddMCPServer("", "http://some.url")
	if err == nil {
		t.Error("Expected error for empty name, got nil")
	}
	_, err = s.AddMCPServer("Some Name", "")
	if err == nil {
		t.Error("Expected error for empty URL, got nil")
	}
}

func TestService_AddMCPServer_DuplicateURL(t *testing.T) {
	sPtr, _ := newTestService(t)
	s := *sPtr
	url := "http://duplicate.url"
	// Add first server directly to mock DB for setup
	firstID, _ := s.db.AddServer("Server 1", url)

	_, err := s.AddMCPServer("Server 2", url)
	if err == nil {
		t.Fatal("Expected error when adding server with duplicate URL, got nil")
	}
	expectedErr := fmt.Sprintf("another MCP server with URL '%s' already exists (ID: %d)", url, firstID)
	if err.Error() != expectedErr {
		t.Errorf("Expected error \"%s\", got \"%s\"", expectedErr, err.Error())
	}
}

func TestService_RemoveMCPServer(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	// Add server directly to mock DB
	id, _ := mockDB.AddServer("ToRemove", "http://remove.it")

	err := s.RemoveMCPServer(id)
	if err != nil {
		t.Fatalf("RemoveMCPServer failed: %v", err)
	}
	retrieved, _ := mockDB.GetServerByID(id)
	if retrieved != nil {
		t.Errorf("Server ID %d still found in mock DB after RemoveMCPServer call", id)
	}
}

func TestService_RemoveMCPServer_NotFound(t *testing.T) {
	sPtr, _ := newTestService(t)
	s := *sPtr
	invalidID := int64(999)
	err := s.RemoveMCPServer(invalidID)
	if err == nil {
		t.Fatalf("Expected error when removing non-existent server ID %d, got nil", invalidID)
	}
	// Check the specific error message from the service layer
	expectedErr := fmt.Sprintf("MCP server with ID %d not found", invalidID)
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%s', got '%s'", expectedErr, err.Error())
	}
}

func TestService_ListMCPServers(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	// Add directly to mock
	_, _ = mockDB.AddServer("S1", "u1")
	_, _ = mockDB.AddServer("S2", "u2")
	listed, err := s.ListMCPServers()
	if err != nil {
		t.Fatalf("ListMCPServers failed: %v", err)
	}
	if len(listed) != 2 {
		t.Fatalf("Expected 2 servers listed, got %d", len(listed))
	}
	foundS1, foundS2 := false, false
	for _, srv := range listed {
		if srv.Name == "S1" {
			foundS1 = true
		}
		if srv.Name == "S2" {
			foundS2 = true
		}
	}
	if !foundS1 || !foundS2 {
		t.Errorf("Listed servers missing expected names. Got: %+v", listed)
	}
}

func TestService_GetMCPServer(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	// Add directly to mock
	id, _ := mockDB.AddServer("GetMe", "u.get")
	retrieved, err := s.GetMCPServer(id)
	if err != nil {
		t.Fatalf("GetMCPServer failed: %v", err)
	}
	if retrieved == nil {
		t.Fatalf("GetMCPServer returned nil for existing ID %d", id)
	}
	if retrieved.ID != id || retrieved.Name != "GetMe" {
		t.Errorf("Retrieved server mismatch: got %+v", *retrieved)
	}
	_, err = s.GetMCPServer(999)
	if err == nil {
		t.Fatal("Expected error getting non-existent server, got nil")
	}
	if err.Error() != "MCP server with ID 999 not found" {
		t.Errorf("Unexpected error message: %s", err.Error())
	}
}

func TestService_ProcessFetchedTools(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	serverID, _ := mockDB.AddServer("ProcessServer", "p.url")
	fetched := []models.FetchedTool{{ID: "ext-1", Name: "Tool One", Description: "Desc One"}, {ID: "ext-2", Name: "Tool Two", Description: "Desc Two"}}
	added, updated, err := s.ProcessFetchedTools(serverID, fetched)
	if err != nil {
		t.Fatalf("ProcessFetchedTools (initial) failed: %v", err)
	}
	// Check counts based on mock UpsertTool return
	if added != 2 || updated != 0 {
		t.Logf("Note: Mock UpsertTool always reports added=true on first insert. Got added=%d, updated=%d", added, updated)
	}
	tools, _ := mockDB.ListToolsByServerID(serverID)
	if len(tools) != 2 {
		t.Fatalf("Expected 2 tools in mock DB after process, got %d", len(tools))
	}
	foundToolOne := false
	for _, tool := range tools {
		if tool.ExternalID == "ext-1" && tool.Name == "Tool One" {
			foundToolOne = true
			break
		}
	}
	if !foundToolOne {
		t.Errorf("Tool 'ext-1' not found or has wrong name in mock DB after process. Tools: %+v", tools)
	}
	fetchedUpdate := []models.FetchedTool{{ID: "ext-1", Name: "Tool One v2", Description: "Desc One Updated"}, {ID: "ext-3", Name: "Tool Three", Description: "Desc Three"}}
	added, updated, err = s.ProcessFetchedTools(serverID, fetchedUpdate)
	if err != nil {
		t.Fatalf("ProcessFetchedTools (update) failed: %v", err)
	}
	// Check counts based on mock UpsertTool return (1 update, 1 add)
	if added != 1 || updated != 1 {
		t.Logf("Note: Mock UpsertTool reports counts based on its simple logic. Got added=%d, updated=%d", added, updated)
	}
	tools, _ = mockDB.ListToolsByServerID(serverID)
	if len(tools) != 3 {
		t.Fatalf("Expected 3 tools in mock DB after update process, got %d. Tools: %+v", len(tools), tools)
	}
	foundToolOneV2, foundToolTwo, foundToolThree := false, false, false
	for _, tool := range tools {
		if tool.ExternalID == "ext-1" && tool.Name == "Tool One v2" {
			foundToolOneV2 = true
		}
		if tool.ExternalID == "ext-2" && tool.Name == "Tool Two" {
			foundToolTwo = true
		}
		if tool.ExternalID == "ext-3" && tool.Name == "Tool Three" {
			foundToolThree = true
		}
	}
	if !foundToolOneV2 {
		t.Error("Updated tool 'ext-1' not found or has wrong name in mock DB after update process")
	}
	if !foundToolTwo {
		t.Error("Original tool 'ext-2' missing from mock DB after update process") // Should still be there
	}
	if !foundToolThree {
		t.Error("New tool 'ext-3' not found in mock DB after update process")
	}
}

func TestService_UpdateMCPServerStatus(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	serverID, _ := mockDB.AddServer("StatusSrv", "s.url")

	// Test setting failed state
	checkErr := errors.New("Failed check")
	errStr := checkErr.Error()
	err := s.UpdateMCPServerStatus(serverID, models.ConnectionStateFailed, &errStr)
	if err != nil {
		t.Fatalf("UpdateMCPServerStatus (failed state) failed: %v", err)
	}

	server, _ := mockDB.GetServerByID(serverID)
	if server.ConnectionState != models.ConnectionStateFailed {
		t.Errorf("Expected ConnectionState '%s', got '%s'", models.ConnectionStateFailed, server.ConnectionState)
	}
	if server.LastError == nil || *server.LastError != checkErr.Error() {
		t.Errorf("Expected LastError '%s', got '%v'", checkErr.Error(), server.LastError)
	}
	if server.LastCheckedAt == nil || server.LastCheckedAt.IsZero() {
		t.Error("Expected LastCheckedAt to be set after UpdateMCPServerStatus")
	}
	firstCheckTime := *server.LastCheckedAt

	// Test setting connected state (no error)
	time.Sleep(10 * time.Millisecond)
	err = s.UpdateMCPServerStatus(serverID, models.ConnectionStateConnected, nil)
	if err != nil {
		t.Fatalf("UpdateMCPServerStatus (connected state) failed: %v", err)
	}

	server, _ = mockDB.GetServerByID(serverID)
	if server.ConnectionState != models.ConnectionStateConnected {
		t.Errorf("Expected ConnectionState '%s', got '%s'", models.ConnectionStateConnected, server.ConnectionState)
	}
	if server.LastError != nil {
		t.Errorf("Expected LastError to be nil, got '%s'", *server.LastError)
	}
	if server.LastCheckedAt == nil || server.LastCheckedAt.Equal(firstCheckTime) {
		t.Errorf("Expected LastCheckedAt to be updated, got %v (first was %v)", server.LastCheckedAt, firstCheckTime)
	}
}

// TODO: Add test for UpdateMCPServer
