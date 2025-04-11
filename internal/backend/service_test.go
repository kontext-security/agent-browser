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
	servers           map[int64]models.MCPServer
	tools             map[int64][]models.Tool
	serverURLIndex    map[string]int64
	nextServerID      int64
	nextToolID        int64
	addServerError    error
	removeServerError error
	getServerError    error
	listServerError   error
	updateStatusError error
	upsertToolError   error
	listToolsError    error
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
	s := models.MCPServer{ID: id, Name: name, URL: url, CreatedAt: now}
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
		delete(m.tools, id)
		return nil
	}
	return errors.New("mock db: server not found for removal")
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
	return list, nil
}
func (m *mockDatabase) UpdateServerStatus(id int64, lastError *string, lastCheckedAt time.Time) error {
	if m.updateStatusError != nil {
		return m.updateStatusError
	}
	if s, exists := m.servers[id]; exists {
		s.LastError = lastError
		checkedAtCopy := lastCheckedAt
		s.LastCheckedAt = &checkedAtCopy
		m.servers[id] = s
		return nil
	}
	return errors.New("mock db: server not found for status update")
}
func (m *mockDatabase) UpsertTool(tool models.Tool) error {
	if m.upsertToolError != nil {
		return m.upsertToolError
	}
	serverTools := m.tools[tool.SourceServerID]
	found := false
	now := time.Now().UTC()
	for i := range serverTools {
		if serverTools[i].ExternalID == tool.ExternalID {
			serverTools[i].Name = tool.Name
			serverTools[i].Description = tool.Description
			serverTools[i].LastUpdatedAt = now
			found = true
			break
		}
	}
	if !found {
		newTool := tool
		newTool.ID = m.nextToolID
		m.nextToolID++
		newTool.CreatedAt = now
		newTool.LastUpdatedAt = now
		m.tools[tool.SourceServerID] = append(m.tools[tool.SourceServerID], newTool)
	}
	return nil
}
func (m *mockDatabase) ListToolsByServerID(serverID int64) ([]models.Tool, error) {
	if m.listToolsError != nil {
		return nil, m.listToolsError
	}
	if tools, exists := m.tools[serverID]; exists {
		list := make([]models.Tool, len(tools))
		copy(list, tools)
		return list, nil
	}
	return []models.Tool{}, nil
}

// --- Service Tests ---

// Helper to create service with mocks for tests
func newTestService(t *testing.T) (*Service, *mockDatabase) {
	t.Helper()
	mockDB := newMockDatabase()
	mockBus := events.NewBus()
	logger := log.NewLogger()
	srv := NewService(mockDB, mockBus, logger)
	return &srv, mockDB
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
	_, _ = s.AddMCPServer("Server 1", url)
	_, err := s.AddMCPServer("Server 2", url)
	if err == nil {
		t.Fatal("Expected error when adding server with duplicate URL, got nil")
	}
	expectedErr := "MCP server with URL '" + url + "' already exists"
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%s', got '%s'", expectedErr, err.Error())
	}
}

func TestService_RemoveMCPServer(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	addedServer, _ := s.AddMCPServer("ToRemove", "http://remove.it")
	id := addedServer.ID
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
	expectedErr := fmt.Sprintf("MCP server with ID %d not found", invalidID)
	if err.Error() != expectedErr {
		t.Errorf("Expected error '%s', got '%s'", expectedErr, err.Error())
	}
}

func TestService_ListMCPServers(t *testing.T) {
	sPtr, _ := newTestService(t)
	s := *sPtr
	_, _ = s.AddMCPServer("S1", "u1")
	_, _ = s.AddMCPServer("S2", "u2")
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
	sPtr, _ := newTestService(t)
	s := *sPtr
	added, _ := s.AddMCPServer("GetMe", "u.get")
	id := added.ID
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
	if added != 0 || updated != 0 {
		t.Logf("Note: Add/update counts not accurately implemented yet, got added=%d, updated=%d", added, updated)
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
	_, _, err = s.ProcessFetchedTools(serverID, fetchedUpdate)
	if err != nil {
		t.Fatalf("ProcessFetchedTools (update) failed: %v", err)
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
		t.Error("Original tool 'ext-2' missing from mock DB after update process")
	}
	if !foundToolThree {
		t.Error("New tool 'ext-3' not found in mock DB after update process")
	}
}

func TestService_UpdateMCPServerStatus(t *testing.T) {
	sPtr, mockDB := newTestService(t)
	s := *sPtr
	serverID, _ := mockDB.AddServer("StatusSrv", "s.url")
	checkErr := errors.New("Failed check")
	s.UpdateMCPServerStatus(serverID, checkErr)
	server, _ := mockDB.GetServerByID(serverID)
	if server.LastError == nil || *server.LastError != checkErr.Error() {
		t.Errorf("Expected LastError '%s', got '%v'", checkErr.Error(), server.LastError)
	}
	if server.LastCheckedAt == nil || server.LastCheckedAt.IsZero() {
		t.Error("Expected LastCheckedAt to be set after UpdateMCPServerStatus")
	}
	firstCheckTime := *server.LastCheckedAt
	time.Sleep(10 * time.Millisecond)
	s.UpdateMCPServerStatus(serverID, nil)
	server, _ = mockDB.GetServerByID(serverID)
	if server.LastError != nil {
		t.Errorf("Expected LastError to be nil, got '%s'", *server.LastError)
	}
	if server.LastCheckedAt == nil || server.LastCheckedAt.Equal(firstCheckTime) {
		t.Errorf("Expected LastCheckedAt to be updated, got %v (first was %v)", server.LastCheckedAt, firstCheckTime)
	}
}
