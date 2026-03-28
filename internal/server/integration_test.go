package server_test

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/alexrios/tasktitan-sync-server/internal/server"
	"github.com/alexrios/tasktitan-sync-server/internal/storage/sqlite"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEndToEnd exercises the full stack: HTTP handler -> core.Server -> SQLite storage.
// It adds a version via POST, reads it back via GET, and verifies the content matches.
func TestEndToEnd(t *testing.T) {
	// 1. Create SQLite storage in a temp directory
	tmpDir := t.TempDir()
	storage, err := sqlite.New(tmpDir)
	require.NoError(t, err)
	t.Cleanup(func() { storage.Close() })

	// 2. Create core.Server with default config
	coreServer := core.NewServer(core.DefaultServerConfig(), storage)

	// 3. Create HTTP server with auto-create enabled
	httpServer := server.New(server.DefaultConfig(), coreServer)
	ts := httptest.NewServer(httpServer)
	t.Cleanup(ts.Close)

	clientID, err := uuid.NewV7()
	require.NoError(t, err)

	// 4. Add a version via POST (auto-creates client)
	historySegment := []byte{0xde, 0xad, 0xbe, 0xef}
	addReq, err := http.NewRequest("POST",
		ts.URL+"/v1/client/add-version/"+uuid.Nil.String(),
		bytes.NewReader(historySegment))
	require.NoError(t, err)
	addReq.Header.Set("X-Client-Id", clientID.String())
	addReq.Header.Set("Content-Type", "application/vnd.taskchampion.history-segment")

	addResp, err := http.DefaultClient.Do(addReq)
	require.NoError(t, err)
	defer addResp.Body.Close()

	require.Equal(t, http.StatusOK, addResp.StatusCode)
	versionIDStr := addResp.Header.Get("X-Version-Id")
	require.NotEmpty(t, versionIDStr)

	// 5. Read the version back via GET
	getReq, err := http.NewRequest("GET",
		ts.URL+"/v1/client/get-child-version/"+uuid.Nil.String(), nil)
	require.NoError(t, err)
	getReq.Header.Set("X-Client-Id", clientID.String())

	getResp, err := http.DefaultClient.Do(getReq)
	require.NoError(t, err)
	defer getResp.Body.Close()

	require.Equal(t, http.StatusOK, getResp.StatusCode)
	assert.Equal(t, versionIDStr, getResp.Header.Get("X-Version-Id"))

	body, err := io.ReadAll(getResp.Body)
	require.NoError(t, err)
	assert.Equal(t, historySegment, body)
}
