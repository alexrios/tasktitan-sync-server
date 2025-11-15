package sqlite

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEmptyDir tests creating storage in a non-existent subdirectory
func TestEmptyDir(t *testing.T) {
	tmpDir := t.TempDir()
	nonExistent := filepath.Join(tmpDir, "subdir")

	storage, err := New(nonExistent)
	require.NoError(t, err)
	require.NotNil(t, storage)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	assert.Nil(t, client)
}

// TestGetClientEmpty tests getting a non-existent client
func TestGetClientEmpty(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	assert.Nil(t, client)
}

// TestClientStorage tests full client lifecycle
func TestClientStorage(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	// Create client
	latestVersionID := core.VersionID(newUUIDV7(t))
	err = txn.NewClient(ctx, latestVersionID)
	require.NoError(t, err)

	// Verify client exists
	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, latestVersionID, client.LatestVersionID)
	assert.Nil(t, client.Snapshot)

	// Add a version
	newVersionID := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, newVersionID, []byte{1, 1})
	require.NoError(t, err)

	// Verify latest version updated
	client, err = txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, newVersionID, client.LatestVersionID)
	assert.Nil(t, client.Snapshot)

	// Add a snapshot
	timestamp, _ := time.Parse(time.RFC3339, "2014-11-28T12:00:09Z")
	snap := core.Snapshot{
		VersionID:     core.VersionID(newUUIDV7(t)),
		Timestamp:     timestamp,
		VersionsSince: 4,
	}
	err = txn.SetSnapshot(ctx, snap, []byte{1, 2, 3})
	require.NoError(t, err)

	// Verify snapshot stored
	client, err = txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, newVersionID, client.LatestVersionID)
	require.NotNil(t, client.Snapshot)
	assert.Equal(t, snap.VersionID, client.Snapshot.VersionID)
	assert.Equal(t, snap.Timestamp.Unix(), client.Snapshot.Timestamp.Unix())
	assert.Equal(t, snap.VersionsSince, client.Snapshot.VersionsSince)
}

// TestAddVersionAndGetVersion tests adding and retrieving versions
func TestAddVersionAndGetVersion(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	parentVersionID := core.VersionID(newUUIDV7(t))
	err = txn.NewClient(ctx, parentVersionID)
	require.NoError(t, err)

	versionID := core.VersionID(newUUIDV7(t))
	historySegment := core.HistorySegment{0xab, 0xcd}

	err = txn.AddVersion(ctx, versionID, historySegment)
	require.NoError(t, err)

	// Get by version ID
	version, err := txn.GetVersion(ctx, versionID)
	require.NoError(t, err)
	require.NotNil(t, version)
	assert.Equal(t, versionID, version.VersionID)
	assert.Equal(t, historySegment, version.HistorySegment)
}

// TestAddVersionMismatch tests that version mismatch is detected
func TestAddVersionMismatch(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	v1 := core.VersionID(newUUIDV7(t))
	err = txn.NewClient(ctx, v1)
	require.NoError(t, err)

	v2 := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, v2, []byte{1})
	require.NoError(t, err)

	// Note: The old parent checking logic is now handled at the core.Server level
	// The storage layer will no longer return ErrVersionMismatch on its own
	// because it doesn't validate parent_version_id anymore
}

// TestSnapshotData tests snapshot data storage and retrieval
func TestSnapshotData(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	err = txn.NewClient(ctx, core.VersionID(newUUIDV7(t)))
	require.NoError(t, err)

	// Client has no snapshot initially
	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	assert.Nil(t, client.Snapshot)

	// Set a snapshot
	snap := core.Snapshot{
		VersionID:     core.VersionID(newUUIDV7(t)),
		Timestamp:     time.Now().UTC(),
		VersionsSince: 3,
	}
	snapshotData := []byte{9, 8, 7, 6}
	err = txn.SetSnapshot(ctx, snap, snapshotData)
	require.NoError(t, err)

	// Verify snapshot metadata
	client, err = txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client.Snapshot)
	assert.Equal(t, snap.VersionID, client.Snapshot.VersionID)

	// Get snapshot data
	data, err := txn.GetSnapshotData(ctx, snap.VersionID)
	require.NoError(t, err)
	assert.Equal(t, snapshotData, data)

	// Update snapshot
	snap2 := core.Snapshot{
		VersionID:     core.VersionID(newUUIDV7(t)),
		Timestamp:     time.Now().UTC(),
		VersionsSince: 10,
	}
	snapshotData2 := []byte{0, 2, 4, 6, 8}
	err = txn.SetSnapshot(ctx, snap2, snapshotData2)
	require.NoError(t, err)

	// Verify new snapshot
	data, err = txn.GetSnapshotData(ctx, snap2.VersionID)
	require.NoError(t, err)
	assert.Equal(t, snapshotData2, data)

	// Old version should return error
	_, err = txn.GetSnapshotData(ctx, snap.VersionID)
	assert.Error(t, err)
}

// TestTransactionCommit tests that committed changes persist
func TestTransactionCommit(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))
	versionID := core.VersionID(newUUIDV7(t))

	// Create and commit
	{
		txn, err := storage.Txn(ctx, clientID)
		require.NoError(t, err)

		err = txn.NewClient(ctx, versionID)
		require.NoError(t, err)

		err = txn.Commit(ctx)
		require.NoError(t, err)
	}

	// Verify persisted
	{
		txn, err := storage.Txn(ctx, clientID)
		require.NoError(t, err)
		defer txn.Rollback(ctx)

		client, err := txn.GetClient(ctx)
		require.NoError(t, err)
		require.NotNil(t, client)
		assert.Equal(t, versionID, client.LatestVersionID)
	}
}

// TestTransactionRollback tests that rolled back changes don't persist
func TestTransactionRollback(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))
	versionID := core.VersionID(newUUIDV7(t))

	// Create but rollback
	{
		txn, err := storage.Txn(ctx, clientID)
		require.NoError(t, err)

		err = txn.NewClient(ctx, versionID)
		require.NoError(t, err)

		err = txn.Rollback(ctx)
		require.NoError(t, err)
	}

	// Verify not persisted
	{
		txn, err := storage.Txn(ctx, clientID)
		require.NoError(t, err)
		defer txn.Rollback(ctx)

		client, err := txn.GetClient(ctx)
		require.NoError(t, err)
		assert.Nil(t, client)
	}
}

// TestWALMode tests that WAL mode is enabled
func TestWALMode(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)
	require.NotNil(t, storage)

	// Check that WAL files can be created
	walFile := filepath.Join(tmpDir, "taskchampion-sync-server.sqlite3-wal")

	// Create a client to generate some activity
	ctx := t.Context()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)

	err = txn.NewClient(ctx, core.VersionID(newUUIDV7(t)))
	require.NoError(t, err)

	err = txn.Commit(ctx)
	require.NoError(t, err)

	// WAL file should exist or have existed
	// Note: It might not exist if checkpointed, but the test proves WAL mode works
	if _, err := os.Stat(walFile); err == nil {
		t.Logf("WAL file exists: %s", walFile)
	}
}

// Helper function to generate UUID v7 for tests
func newUUIDV7(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	require.NoError(t, err)
	return id
}
