package server

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Helper function to generate UUID v7 for tests
func newUUIDV7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	return id
}

// TestHandleIndex tests the index endpoint
func TestHandleIndex(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "TaskChampion Sync Server")
}

// TestHandleGetChildVersion_MissingClientID tests missing client ID header
func TestHandleGetChildVersion_MissingClientID(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	parentVersionID := newUUIDV7(t)
	req := httptest.NewRequest("GET", "/v1/client/get-child-version/"+parentVersionID.String(), nil)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "missing X-Client-Id")
}

// TestHandleGetChildVersion_InvalidClientID tests invalid client ID header
func TestHandleGetChildVersion_InvalidClientID(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	parentVersionID := newUUIDV7(t)
	req := httptest.NewRequest("GET", "/v1/client/get-child-version/"+parentVersionID.String(), nil)
	req.Header.Set(ClientIDHeader, "not-a-uuid")
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "invalid X-Client-Id")
}

// TestHandleGetChildVersion_InvalidParentVersionID tests invalid parent version ID
func TestHandleGetChildVersion_InvalidParentVersionID(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	clientID := newUUIDV7(t)
	req := httptest.NewRequest("GET", "/v1/client/get-child-version/not-a-uuid", nil)
	req.Header.Set(ClientIDHeader, clientID.String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "invalid parent_version_id")
}

// TestHandleGetChildVersion_NotFound tests version not found
func TestHandleGetChildVersion_NotFound(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, core.VersionID(core.NilVersionID))
	require.NoError(t, err)
	require.NoError(t, txn.Commit(ctx))

	parentVersionID := newUUIDV7(t)
	req := httptest.NewRequest("GET", "/v1/client/get-child-version/"+parentVersionID.String(), nil)
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

// TestHandleGetChildVersion_Success tests successful version retrieval
func TestHandleGetChildVersion_Success(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client and add version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)

	parentVersionID := core.VersionID(core.NilVersionID)
	err = txn.NewClient(ctx, parentVersionID)
	require.NoError(t, err)

	versionID := core.VersionID(newUUIDV7(t))
	historySegment := core.HistorySegment{0xab, 0xcd}
	err = txn.AddVersion(ctx, versionID, historySegment)
	require.NoError(t, err)
	require.NoError(t, txn.Commit(ctx))

	req := httptest.NewRequest("GET", "/v1/client/get-child-version/"+uuid.UUID(parentVersionID).String(), nil)
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, HistorySegmentContentType, w.Header().Get("Content-Type"))
	assert.Equal(t, uuid.UUID(versionID).String(), w.Header().Get(VersionIDHeader))
	assert.Equal(t, []byte(historySegment), w.Body.Bytes())
}

// TestHandleGetChildVersion_Gone tests version gone (not latest, no child)
func TestHandleGetChildVersion_Gone(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client and add a version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)

	v0 := core.VersionID(core.NilVersionID)
	err = txn.NewClient(ctx, v0)
	require.NoError(t, err)

	// Add one version
	v1 := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, v1, core.HistorySegment{1})
	require.NoError(t, err)

	// Add another version so v0 is not the latest
	v2 := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, v2, core.HistorySegment{2})
	require.NoError(t, err)

	require.NoError(t, txn.Commit(ctx))

	// Try to get child of v0 - v1 exists, so it should succeed
	// To get "Gone", we need to request a non-existent old parent
	// Let's request child of a random old version that doesn't exist
	oldVersion := core.VersionID(newUUIDV7(t))
	req := httptest.NewRequest("GET", "/v1/client/get-child-version/"+uuid.UUID(oldVersion).String(), nil)
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Since the parent doesn't match latest (v2) and its child doesn't exist, it's Gone
	assert.Equal(t, http.StatusGone, w.Code)
}

// TestHandleAddVersion_MissingContentType tests missing content type
func TestHandleAddVersion_MissingContentType(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	parentVersionID := newUUIDV7(t)
	req := httptest.NewRequest("POST", "/v1/client/add-version/"+parentVersionID.String(), bytes.NewReader([]byte{1, 2, 3}))
	req.Header.Set(ClientIDHeader, newUUIDV7(t).String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "invalid content-type")
}

// TestHandleAddVersion_EmptyBody tests empty request body
func TestHandleAddVersion_EmptyBody(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	parentVersionID := newUUIDV7(t)
	req := httptest.NewRequest("POST", "/v1/client/add-version/"+parentVersionID.String(), bytes.NewReader([]byte{}))
	req.Header.Set(ClientIDHeader, newUUIDV7(t).String())
	req.Header.Set("Content-Type", HistorySegmentContentType)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "empty body")
}

// TestHandleAddVersion_Success tests successful version addition
func TestHandleAddVersion_Success(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	parentVersionID := core.VersionID(core.NilVersionID)
	err = txn.NewClient(ctx, parentVersionID)
	require.NoError(t, err)
	require.NoError(t, txn.Commit(ctx))

	historySegment := []byte{0xab, 0xcd}
	req := httptest.NewRequest("POST", "/v1/client/add-version/"+uuid.UUID(parentVersionID).String(), bytes.NewReader(historySegment))
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	req.Header.Set("Content-Type", HistorySegmentContentType)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	versionIDStr := w.Header().Get(VersionIDHeader)
	assert.NotEmpty(t, versionIDStr)

	// Verify version was added
	versionID, err := uuid.Parse(versionIDStr)
	require.NoError(t, err)

	txn, err = storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	version, err := txn.GetVersion(ctx, core.VersionID(versionID))
	require.NoError(t, err)
	require.NotNil(t, version)
	assert.Equal(t, historySegment, []byte(version.HistorySegment))
}

// TestHandleAddVersion_AutoCreateClient tests auto-create client feature
func TestHandleAddVersion_AutoCreateClient(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)

	config := DefaultConfig()
	config.CreateClients = true
	server := New(config, coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Don't create client - let server auto-create
	parentVersionID := core.NilVersionID

	historySegment := []byte{0xab, 0xcd}
	req := httptest.NewRequest("POST", "/v1/client/add-version/"+uuid.UUID(parentVersionID).String(), bytes.NewReader(historySegment))
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	req.Header.Set("Content-Type", HistorySegmentContentType)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	// Verify client was created
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client)
}

// TestHandleAddVersion_NoCreateClient tests disabled auto-create
func TestHandleAddVersion_NoCreateClient(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)

	config := DefaultConfig()
	config.CreateClients = false
	server := New(config, coreServer)

	clientID := core.ClientID(newUUIDV7(t))
	parentVersionID := core.NilVersionID

	historySegment := []byte{0xab, 0xcd}
	req := httptest.NewRequest("POST", "/v1/client/add-version/"+uuid.UUID(parentVersionID).String(), bytes.NewReader(historySegment))
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	req.Header.Set("Content-Type", HistorySegmentContentType)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

// TestHandleAddVersion_Conflict tests version conflict
func TestHandleAddVersion_Conflict(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client and add a version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)

	v0 := core.VersionID(core.NilVersionID)
	err = txn.NewClient(ctx, v0)
	require.NoError(t, err)

	v1 := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, v1, core.HistorySegment{1})
	require.NoError(t, err)
	require.NoError(t, txn.Commit(ctx))

	// Try to add with wrong parent (v0 instead of v1)
	req := httptest.NewRequest("POST", "/v1/client/add-version/"+uuid.UUID(v0).String(), bytes.NewReader([]byte{2}))
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	req.Header.Set("Content-Type", HistorySegmentContentType)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusConflict, w.Code)
	expectedParentStr := w.Header().Get(ParentVersionIDHeader)
	assert.Equal(t, uuid.UUID(v1).String(), expectedParentStr)
}

// TestHandleAddVersion_SnapshotUrgency tests snapshot urgency headers
func TestHandleAddVersion_SnapshotUrgency(t *testing.T) {
	storage := core.NewInMemoryStorage()

	// Configure for low urgency (100 versions)
	config := core.ServerConfig{
		SnapshotDays:     365, // High enough to not trigger time-based urgency
		SnapshotVersions: 100,
	}
	coreServer := core.NewServer(config, storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client first
	err := coreServer.CreateClient(ctx, clientID)
	require.NoError(t, err)

	// Add first version
	v1ID, _, err := coreServer.AddVersion(ctx, clientID, core.VersionID(core.NilVersionID), core.HistorySegment{1})
	require.NoError(t, err)

	// Add a snapshot to reset urgency counter
	err = coreServer.AddSnapshot(ctx, clientID, v1ID.VersionID, []byte{1, 2, 3})
	require.NoError(t, err)

	// Now add 10 versions and check urgency isn't triggered yet (< 90% of 100)
	previousVersion := v1ID.VersionID
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest("POST", "/v1/client/add-version/"+uuid.UUID(previousVersion).String(), bytes.NewReader([]byte{byte(i)}))
		req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
		req.Header.Set("Content-Type", HistorySegmentContentType)
		w := httptest.NewRecorder()

		server.ServeHTTP(w, req)

		require.Equal(t, http.StatusOK, w.Code)

		versionIDStr := w.Header().Get(VersionIDHeader)
		versionID, err := uuid.Parse(versionIDStr)
		require.NoError(t, err)
		previousVersion = core.VersionID(versionID)

		// Should not have urgency header yet (only 10 versions of 100)
		urgency := w.Header().Get(SnapshotRequestHeader)
		assert.True(t, urgency == "", "Expected no urgency at version %d, got %s", i, urgency)
	}

	// Add 89 more versions using core server directly to speed up test
	for i := 0; i < 89; i++ {
		result, _, err := coreServer.AddVersion(ctx, clientID, previousVersion, core.HistorySegment{byte(i)})
		require.NoError(t, err)
		previousVersion = result.VersionID
	}

	// Now add one more via HTTP and check for low urgency (100 versions >= SnapshotVersions)
	req := httptest.NewRequest("POST", "/v1/client/add-version/"+uuid.UUID(previousVersion).String(), bytes.NewReader([]byte{99}))
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	req.Header.Set("Content-Type", HistorySegmentContentType)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "urgency=low", w.Header().Get(SnapshotRequestHeader))
}

// TestHandleAddSnapshot_MissingContentType tests missing content type
func TestHandleAddSnapshot_MissingContentType(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	versionID := newUUIDV7(t)
	req := httptest.NewRequest("POST", "/v1/client/add-snapshot/"+versionID.String(), bytes.NewReader([]byte{1, 2, 3}))
	req.Header.Set(ClientIDHeader, newUUIDV7(t).String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "invalid content-type")
}

// TestHandleAddSnapshot_Success tests successful snapshot upload
func TestHandleAddSnapshot_Success(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client and add version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)

	v0 := core.VersionID(core.NilVersionID)
	err = txn.NewClient(ctx, v0)
	require.NoError(t, err)

	versionID := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, versionID, core.HistorySegment{1})
	require.NoError(t, err)
	require.NoError(t, txn.Commit(ctx))

	snapshotData := []byte{9, 8, 7, 6}
	req := httptest.NewRequest("POST", "/v1/client/add-snapshot/"+uuid.UUID(versionID).String(), bytes.NewReader(snapshotData))
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	req.Header.Set("Content-Type", SnapshotContentType)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	// Verify snapshot was stored
	txn, err = storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client.Snapshot)
	assert.Equal(t, versionID, client.Snapshot.VersionID)
}

// TestHandleGetSnapshot_NotFound tests snapshot not found
func TestHandleGetSnapshot_NotFound(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client without snapshot
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, core.VersionID(core.NilVersionID))
	require.NoError(t, err)
	require.NoError(t, txn.Commit(ctx))

	req := httptest.NewRequest("GET", "/v1/client/snapshot", nil)
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusNotFound, w.Code)
}

// TestHandleGetSnapshot_Success tests successful snapshot retrieval
func TestHandleGetSnapshot_Success(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	// Create client
	err := coreServer.CreateClient(ctx, clientID)
	require.NoError(t, err)

	v0 := core.VersionID(core.NilVersionID)

	snapshotData := []byte{9, 8, 7, 6}
	result, _, err := coreServer.AddVersion(ctx, clientID, v0, core.HistorySegment{1})
	require.NoError(t, err)

	err = coreServer.AddSnapshot(ctx, clientID, result.VersionID, snapshotData)
	require.NoError(t, err)

	req := httptest.NewRequest("GET", "/v1/client/snapshot", nil)
	req.Header.Set(ClientIDHeader, uuid.UUID(clientID).String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, SnapshotContentType, w.Header().Get("Content-Type"))
	assert.NotEmpty(t, w.Header().Get(VersionIDHeader))

	responseBody, err := io.ReadAll(w.Body)
	require.NoError(t, err)
	assert.Equal(t, snapshotData, responseBody)
}

// TestClientIDAllowlist tests client ID allowlist enforcement
func TestClientIDAllowlist(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)

	allowedClientID := newUUIDV7(t)
	config := Config{
		CreateClients: true,
		ClientIDAllowlist: map[uuid.UUID]bool{
			allowedClientID: true,
		},
	}
	server := New(config, coreServer)

	// Test allowed client
	req := httptest.NewRequest("GET", "/v1/client/snapshot", nil)
	req.Header.Set(ClientIDHeader, allowedClientID.String())
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	// Should proceed to handler (not found is ok, not forbidden)
	assert.Equal(t, http.StatusNotFound, w.Code)

	// Test disallowed client
	disallowedClientID := newUUIDV7(t)
	req = httptest.NewRequest("GET", "/v1/client/snapshot", nil)
	req.Header.Set(ClientIDHeader, disallowedClientID.String())
	w = httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "not in allowlist")
}

// TestNoCacheMiddleware tests cache control headers
func TestNoCacheMiddleware(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, "no-cache, no-store, must-revalidate", w.Header().Get("Cache-Control"))
	assert.Equal(t, "no-cache", w.Header().Get("Pragma"))
	assert.Equal(t, "0", w.Header().Get("Expires"))
}

// TestSecurityHeadersMiddleware tests security headers
func TestSecurityHeadersMiddleware(t *testing.T) {
	storage := core.NewInMemoryStorage()
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)
	server := New(DefaultConfig(), coreServer)

	req := httptest.NewRequest("GET", "/", nil)
	w := httptest.NewRecorder()

	server.ServeHTTP(w, req)

	assert.Equal(t, "nosniff", w.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", w.Header().Get("X-Frame-Options"))
	assert.Equal(t, "default-src 'none'", w.Header().Get("Content-Security-Policy"))
	assert.Equal(t, "no-referrer", w.Header().Get("Referrer-Policy"))
}
