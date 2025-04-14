package database

import (
	"testing"
	"time"

	"github.com/co-browser/agent-browser/internal/backend/models"
	_ "github.com/mattn/go-sqlite3" // SQLite driver
)

// Define schema locally for tests (copied from database.go)
const schema = `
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

// setupTestDB creates an in-memory SQLite DB for testing and returns it.
// It ensures the schema is applied.
func setupTestDB(t *testing.T) *DB {
	t.Helper()

	// Use :memory: for in-memory database, ensure it's unique per test if needed,
	// though for simple tests, a shared in-memory DB per test function run is often fine.
	db, err := New(":memory:") // Creates a fresh in-memory DB
	if err != nil {
		// Proper cleanup before failing test
		if db != nil {
			_ = db.Close() // Explicitly ignore Close error
		}
		t.Fatalf("Failed to set up test database: %v", err)
	}

	// Ensure schema is applied (New should do this, but double-check)
	// Apply the local schema definition
	_, err = db.Exec(schema)
	if err != nil {
		_ = db.Close() // Explicitly ignore Close error
		t.Fatalf("Failed to apply schema to in-memory database: %v", err)
	}

	// Cleanup: Close the database when the test function completes.
	t.Cleanup(func() {
		err := db.Close()
		if err != nil {
			t.Errorf("Failed to close test database: %v", err)
		}
	})

	return db
}

// Test AddServer and GetServerByID/GetServerByURL
func TestAddGetServer(t *testing.T) {
	db := setupTestDB(t)

	name := "Test Server 1"
	url := "http://test1.example.com"

	id, err := db.AddServer(name, url)
	if err != nil {
		t.Fatalf("AddServer failed: %v", err)
	}
	if id <= 0 {
		t.Fatalf("Expected positive ID, got %d", id)
	}

	// Test GetServerByID
	retrievedByID, err := db.GetServerByID(id)
	if err != nil {
		t.Fatalf("GetServerByID failed: %v", err)
	}
	if retrievedByID == nil {
		t.Fatalf("GetServerByID returned nil for ID %d", id)
	}
	if retrievedByID.ID != id || retrievedByID.Name != name || retrievedByID.URL != url {
		t.Errorf("GetServerByID mismatch: got %+v, want ID=%d, Name=%s, URL=%s", *retrievedByID, id, name, url)
	}
	if retrievedByID.CreatedAt.IsZero() {
		t.Error("Expected CreatedAt to be set")
	}

	// Test GetServerByURL
	retrievedByURL, err := db.GetServerByURL(url)
	if err != nil {
		t.Fatalf("GetServerByURL failed: %v", err)
	}
	if retrievedByURL == nil {
		t.Fatalf("GetServerByURL returned nil for URL %s", url)
	}
	if retrievedByURL.ID != id || retrievedByURL.Name != name || retrievedByURL.URL != url {
		t.Errorf("GetServerByURL mismatch: got %+v, want ID=%d, Name=%s, URL=%s", *retrievedByURL, id, name, url)
	}
}

// Test AddServer duplicate URL constraint
func TestAddServer_DuplicateURL(t *testing.T) {
	db := setupTestDB(t)

	name1 := "Test Server 1"
	name2 := "Test Server 2"
	url := "http://duplicate.example.com"

	_, err := db.AddServer(name1, url)
	if err != nil {
		t.Fatalf("First AddServer failed: %v", err)
	}

	_, err = db.AddServer(name2, url) // Attempt to add with same URL
	if err == nil {
		t.Fatal("Expected error when adding server with duplicate URL, but got nil")
	}
	// TODO: Check for specific SQLite constraint error message if possible/needed
	// e.g., strings.Contains(err.Error(), "UNIQUE constraint failed: mcp_servers.url")
}

// Test RemoveServer
func TestRemoveServer(t *testing.T) {
	db := setupTestDB(t)

	name := "To Be Removed"
	url := "http://remove.me"

	id, err := db.AddServer(name, url)
	if err != nil {
		t.Fatalf("AddServer failed: %v", err)
	}

	err = db.RemoveServer(id)
	if err != nil {
		t.Fatalf("RemoveServer failed: %v", err)
	}

	// Verify it's gone
	retrieved, err := db.GetServerByID(id)
	if err != nil {
		t.Fatalf("GetServerByID after remove failed: %v", err)
	}
	if retrieved != nil {
		t.Errorf("Expected server ID %d to be removed, but GetServerByID returned %+v", id, *retrieved)
	}
}

// Test ListServers
func TestListServers(t *testing.T) {
	db := setupTestDB(t)

	serversToAdd := []struct {
		name string
		url  string
	}{
		{"Server A", "http://a.example.com"},
		{"Server C", "http://c.example.com"},
		{"Server B", "http://b.example.com"},
	}

	addedIDs := make(map[string]int64)
	for _, s := range serversToAdd {
		id, err := db.AddServer(s.name, s.url)
		if err != nil {
			t.Fatalf("AddServer failed for %s: %v", s.name, err)
		}
		addedIDs[s.url] = id
	}

	listedServers, err := db.ListServers()
	if err != nil {
		t.Fatalf("ListServers failed: %v", err)
	}

	if len(listedServers) != len(serversToAdd) {
		t.Fatalf("ListServers returned %d servers, expected %d", len(listedServers), len(serversToAdd))
	}

	// Check if all added servers are present and check order (should be alphabetical by name)
	expectedOrder := []string{"Server A", "Server B", "Server C"}
	for i, s := range listedServers {
		if s.Name != expectedOrder[i] {
			t.Errorf("ListServers order mismatch at index %d: got %s, want %s", i, s.Name, expectedOrder[i])
		}
		if _, ok := addedIDs[s.URL]; !ok {
			t.Errorf("ListServers returned unexpected server URL: %s", s.URL)
		}
		delete(addedIDs, s.URL) // Mark as found
	}

	if len(addedIDs) > 0 {
		t.Errorf("ListServers did not return all added servers. Missing: %v", addedIDs)
	}
}

// Test UpdateServerStatus
func TestUpdateServerStatus(t *testing.T) {
	db := setupTestDB(t)

	name := "Status Server"
	url := "http://status.example.com"

	id, err := db.AddServer(name, url)
	if err != nil {
		t.Fatalf("AddServer failed: %v", err)
	}

	// Initial state check (should be nil/default)
	s1, _ := db.GetServerByID(id)
	if s1.LastCheckedAt != nil || s1.LastError != nil || s1.ConnectionState != models.ConnectionStateDisconnected {
		t.Fatalf("Initial server status incorrect: State=%s, LastCheckedAt=%v, LastError=%v", s1.ConnectionState, s1.LastCheckedAt, s1.LastError)
	}

	// Update status with error
	errMsg := "Fetch failed"
	errMsgPtr := &errMsg                                 // Need a pointer
	checkTime1 := time.Now().UTC().Truncate(time.Second) // Truncate for comparison
	// Add the state argument
	err = db.UpdateServerStatus(id, models.ConnectionStateFailed, errMsgPtr, checkTime1)
	if err != nil {
		t.Fatalf("UpdateServerStatus (with error) failed: %v", err)
	}

	// Verify update 1
	s2, _ := db.GetServerByID(id)
	if s2.ConnectionState != models.ConnectionStateFailed {
		t.Errorf("UpdateServerStatus mismatch (1): State got %s, want %s", s2.ConnectionState, models.ConnectionStateFailed)
	}
	if s2.LastCheckedAt == nil || !s2.LastCheckedAt.Equal(checkTime1) {
		t.Errorf("UpdateServerStatus mismatch (1): LastCheckedAt got %v, want %v", s2.LastCheckedAt, checkTime1)
	}
	if s2.LastError == nil || *s2.LastError != errMsg {
		t.Errorf("UpdateServerStatus mismatch (1): LastError got %v, want %s", s2.LastError, errMsg)
	}

	// Update status without error
	checkTime2 := time.Now().UTC().Truncate(time.Second).Add(5 * time.Second)
	// Add the state argument, pass nil for error pointer
	err = db.UpdateServerStatus(id, models.ConnectionStateConnected, nil, checkTime2)
	if err != nil {
		t.Fatalf("UpdateServerStatus (without error) failed: %v", err)
	}

	// Verify update 2
	s3, _ := db.GetServerByID(id)
	if s3.ConnectionState != models.ConnectionStateConnected {
		t.Errorf("UpdateServerStatus mismatch (2): State got %s, want %s", s3.ConnectionState, models.ConnectionStateConnected)
	}
	if s3.LastCheckedAt == nil || !s3.LastCheckedAt.Equal(checkTime2) {
		t.Errorf("UpdateServerStatus mismatch (2): LastCheckedAt got %v, want %v", s3.LastCheckedAt, checkTime2)
	}
	if s3.LastError != nil {
		t.Errorf("UpdateServerStatus mismatch (2): LastError got %v, want nil", *s3.LastError)
	}
}

// --- Tool CRUD Tests ---

// Test UpsertTool (Insert and Update)
func TestUpsertTool(t *testing.T) {
	db := setupTestDB(t)

	// Need a server first
	serverID, err := db.AddServer("Tool Server", "http://tools.example.com")
	if err != nil {
		t.Fatalf("Setup: AddServer failed: %v", err)
	}

	tool1 := models.Tool{
		ExternalID:     "tool-123",
		SourceServerID: serverID,
		Name:           "Awesome Tool",
		Description:    "Does awesome things",
	}

	// 1. Insert
	// Capture both return values
	added, err := db.UpsertTool(tool1)
	if err != nil {
		t.Fatalf("UpsertTool (insert) failed: %v", err)
	}
	if !added {
		t.Error("UpsertTool (insert) should have returned added=true")
	}

	// Verify insert by listing
	tools, err := db.ListToolsByServerID(serverID)
	if err != nil {
		t.Fatalf("ListToolsByServerID after insert failed: %v", err)
	}
	if len(tools) != 1 {
		t.Fatalf("Expected 1 tool after insert, got %d", len(tools))
	}
	insertedTool := tools[0]
	if insertedTool.ExternalID != tool1.ExternalID || insertedTool.Name != tool1.Name || insertedTool.Description != tool1.Description || insertedTool.SourceServerID != serverID {
		t.Errorf("Inserted tool mismatch: got %+v, want %+v (with serverID %d)", insertedTool, tool1, serverID)
	}
	if insertedTool.ID <= 0 {
		t.Error("Expected positive internal ID after insert")
	}
	// Use UpdatedAt field
	if insertedTool.UpdatedAt.IsZero() {
		t.Error("Expected UpdatedAt to be set after insert")
	}
	initialUpdateTime := insertedTool.UpdatedAt // Use UpdatedAt

	// Ensure UpdatedAt is recent (e.g., within last 5 seconds)
	if time.Since(initialUpdateTime) > 5*time.Second {
		t.Errorf("UpdatedAt (%v) seems too old after insert", initialUpdateTime)
	}

	// 2. Update (same ExternalID, SourceServerID)
	// Need a slight delay to ensure UpdatedAt changes detectably
	time.Sleep(10 * time.Millisecond)

	updatedTool1 := models.Tool{
		ExternalID:     "tool-123",
		SourceServerID: serverID,
		Name:           "Awesome Tool v2",            // Changed name
		Description:    "Does awesome things better", // Changed description
	}

	// Capture both return values
	added, err = db.UpsertTool(updatedTool1)
	if err != nil {
		t.Fatalf("UpsertTool (update) failed: %v", err)
	}
	if added {
		t.Error("UpsertTool (update) should have returned added=false")
	}

	// Verify update
	tools, err = db.ListToolsByServerID(serverID)
	if err != nil {
		t.Fatalf("ListToolsByServerID after update failed: %v", err)
	}
	if len(tools) != 1 {
		t.Fatalf("Expected 1 tool after update, got %d", len(tools))
	}
	retrievedUpdatedTool := tools[0]
	if retrievedUpdatedTool.ID != insertedTool.ID { // Internal ID should remain the same
		t.Errorf("Internal ID changed after update: got %d, want %d", retrievedUpdatedTool.ID, insertedTool.ID)
	}
	if retrievedUpdatedTool.Name != updatedTool1.Name || retrievedUpdatedTool.Description != updatedTool1.Description {
		t.Errorf("Updated tool mismatch: got Name='%s', Desc='%s', want Name='%s', Desc='%s'",
			retrievedUpdatedTool.Name, retrievedUpdatedTool.Description, updatedTool1.Name, updatedTool1.Description)
	}
	// Use UpdatedAt field
	if retrievedUpdatedTool.UpdatedAt.IsZero() || retrievedUpdatedTool.UpdatedAt.Equal(initialUpdateTime) {
		t.Errorf("Expected UpdatedAt to change after update, but got %v (initial was %v)", retrievedUpdatedTool.UpdatedAt, initialUpdateTime)
	}
}

// Test UpsertTool duplicate constraint (different server)
func TestUpsertTool_UniqueConstraint(t *testing.T) {
	db := setupTestDB(t)

	serverID1, _ := db.AddServer("Server 1", "http://s1.example.com")
	serverID2, _ := db.AddServer("Server 2", "http://s2.example.com")

	tool := models.Tool{
		ExternalID:     "shared-tool-id",
		SourceServerID: serverID1,
		Name:           "Shared Tool",
		Description:    "From Server 1",
	}

	// Add tool for server 1
	// Capture both return values (using _)
	_, err := db.UpsertTool(tool)
	if err != nil {
		t.Fatalf("UpsertTool for server 1 failed: %v", err)
	}

	// Add tool with same ExternalID but for server 2 (should succeed)
	tool.SourceServerID = serverID2
	tool.Description = "From Server 2"
	// Capture both return values (using _)
	_, err = db.UpsertTool(tool)
	if err != nil {
		t.Fatalf("UpsertTool for server 2 with same external ID failed: %v", err)
	}

	// Verify both exist
	tools1, _ := db.ListToolsByServerID(serverID1)
	tools2, _ := db.ListToolsByServerID(serverID2)

	if len(tools1) != 1 || tools1[0].ExternalID != "shared-tool-id" || tools1[0].Description != "From Server 1" {
		t.Errorf("Tool mismatch for server 1: got %+v", tools1)
	}
	if len(tools2) != 1 || tools2[0].ExternalID != "shared-tool-id" || tools2[0].Description != "From Server 2" {
		t.Errorf("Tool mismatch for server 2: got %+v", tools2)
	}
}

// Test ListTools and ListToolsByServerID
func TestListTools(t *testing.T) {
	db := setupTestDB(t)

	servID1, _ := db.AddServer("S1", "http://s1.com")
	servID2, _ := db.AddServer("S2", "http://s2.com")

	toolsS1 := []models.Tool{
		{ExternalID: "t1a", SourceServerID: servID1, Name: "Tool A"},
		{ExternalID: "t1c", SourceServerID: servID1, Name: "Tool C"},
	}
	toolsS2 := []models.Tool{
		{ExternalID: "t2b", SourceServerID: servID2, Name: "Tool B"},
	}

	for _, tool := range toolsS1 {
		// Capture both return values (using _)
		_, err := db.UpsertTool(tool)
		if err != nil {
			t.Fatalf("UpsertTool failed: %v", err)
		}
	}
	for _, tool := range toolsS2 {
		// Capture both return values (using _)
		_, err := db.UpsertTool(tool)
		if err != nil {
			t.Fatalf("UpsertTool failed: %v", err)
		}
	}

	// Test ListToolsByServerID (Server 1)
	list1, err := db.ListToolsByServerID(servID1)
	if err != nil {
		t.Fatalf("ListToolsByServerID(servID1) failed: %v", err)
	}
	if len(list1) != len(toolsS1) {
		t.Fatalf("ListToolsByServerID(servID1) expected %d tools, got %d", len(toolsS1), len(list1))
	}
	// Check order (by name) and content
	if list1[0].Name != "Tool A" || list1[1].Name != "Tool C" {
		t.Errorf("ListToolsByServerID(servID1) order/content mismatch: got names %s, %s", list1[0].Name, list1[1].Name)
	}

	// Test ListTools (all)
	listAll, err := db.ListTools()
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}
	if len(listAll) != len(toolsS1)+len(toolsS2) {
		t.Fatalf("ListTools expected %d tools, got %d", len(toolsS1)+len(toolsS2), len(listAll))
	}
	// Check order (by server id, then name)
	expectedNamesAll := []string{"Tool A", "Tool C", "Tool B"}
	foundNames := []string{}
	for _, tool := range listAll {
		foundNames = append(foundNames, tool.Name)
	}
	if len(foundNames) != len(expectedNamesAll) { // Basic length check again
		t.Errorf("ListTools name count mismatch")
	}
	for i := range expectedNamesAll {
		if listAll[i].Name != expectedNamesAll[i] {
			t.Errorf("ListTools order/content mismatch at index %d: got name %s, want %s", i, listAll[i].Name, expectedNamesAll[i])
			break
		}
	}
}

// Test RemoveToolsByServerID
func TestRemoveToolsByServerID(t *testing.T) {
	db := setupTestDB(t)

	servID1, _ := db.AddServer("S1", "http://s1.rm")
	servID2, _ := db.AddServer("S2", "http://s2.keep")

	// Capture both return values (using _)
	_, err := db.UpsertTool(models.Tool{ExternalID: "t1a", SourceServerID: servID1, Name: "Tool A1"})
	if err != nil {
		t.Fatalf("UpsertTool failed: %v", err)
	}

	// Add a tool for server 2 as well
	// Capture both return values (using _)
	_, err = db.UpsertTool(models.Tool{ExternalID: "t2b", SourceServerID: servID2, Name: "Tool B2"})
	if err != nil {
		t.Fatalf("UpsertTool failed: %v", err)
	}

	err = db.RemoveToolsByServerID(servID1)
	if err != nil {
		t.Fatalf("RemoveToolsByServerID failed: %v", err)
	}

	// Verify tools for servID1 are gone
	list1, _ := db.ListToolsByServerID(servID1)
	if len(list1) != 0 {
		t.Errorf("Expected 0 tools for server %d after removal, got %d", servID1, len(list1))
	}

	// Verify tools for servID2 remain
	list2, _ := db.ListToolsByServerID(servID2)
	if len(list2) != 1 {
		t.Errorf("Expected 1 tool for server %d after removal of other server's tools, got %d", servID2, len(list2))
	}
	if list2[0].ExternalID != "t2b" {
		t.Errorf("Remaining tool mismatch: got ExternalID %s, want t2b", list2[0].ExternalID)
	}
}

// Test Foreign Key Cascade Delete (Remove Server deletes its Tools)
func TestForeignKey_CascadeDelete(t *testing.T) {
	db := setupTestDB(t)

	servID1, _ := db.AddServer("ServerToDelete", "http://s1.delete.me")
	servID2, _ := db.AddServer("ServerToKeep", "http://s2.keep.me")

	// Capture both return values (using _)
	_, err := db.UpsertTool(models.Tool{ExternalID: "t1a", SourceServerID: servID1, Name: "Tool A1"})
	if err != nil {
		t.Fatalf("UpsertTool failed: %v", err)
	}
	// Capture both return values (using _)
	_, err = db.UpsertTool(models.Tool{ExternalID: "t1b", SourceServerID: servID1, Name: "Tool B1"})
	if err != nil {
		t.Fatalf("UpsertTool failed: %v", err)
	}
	// Capture both return values (using _)
	_, err = db.UpsertTool(models.Tool{ExternalID: "t2a", SourceServerID: servID2, Name: "Tool A2"})
	if err != nil {
		t.Fatalf("UpsertTool failed: %v", err)
	}

	// Remove server 1
	err = db.RemoveServer(servID1)
	if err != nil {
		t.Fatalf("RemoveServer failed: %v", err)
	}

	// Verify server 1 is gone
	s1, _ := db.GetServerByID(servID1)
	if s1 != nil {
		t.Fatalf("Server %d was not removed", servID1)
	}

	// Verify tools for servID1 are gone (due to cascade)
	list1, _ := db.ListToolsByServerID(servID1)
	if len(list1) != 0 {
		t.Errorf("Expected 0 tools for server %d after CASCADE delete, got %d", servID1, len(list1))
	}

	// Verify server 2 and its tool remain
	s2, _ := db.GetServerByID(servID2)
	if s2 == nil {
		t.Fatalf("Server %d was unexpectedly removed", servID2)
	}
	list2, _ := db.ListToolsByServerID(servID2)
	if len(list2) != 1 {
		t.Errorf("Expected 1 tool for server %d after cascade delete of other server, got %d", servID2, len(list2))
	}
	if list2[0].ExternalID != "t2a" {
		t.Errorf("Remaining tool mismatch: got ExternalID %s, want t2a", list2[0].ExternalID)
	}
}
