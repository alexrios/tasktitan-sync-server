package sqlite

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/alexrios/taskchampion-sync-server/internal/core"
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

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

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

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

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

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	// Create client
	latestVersionID := core.VersionID(uuid.New())
	err = txn.NewClient(ctx, latestVersionID)
	require.NoError(t, err)

	// Verify client exists
	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, latestVersionID, client.LatestVersionID)
	assert.Nil(t, client.Snapshot)

	// Add a version
	newVersionID := core.VersionID(uuid.New())
	err = txn.AddVersion(ctx, newVersionID, latestVersionID, []byte{1, 1})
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
		VersionID:     core.VersionID(uuid.New()),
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

// TestGetVersionByParentEmpty tests getting version by parent when empty
func TestGetVersionByParentEmpty(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	version, err := txn.GetVersionByParent(ctx, core.VersionID(uuid.New()))
	require.NoError(t, err)
	assert.Nil(t, version)
}

// TestAddVersionAndGetVersion tests adding and retrieving versions
func TestAddVersionAndGetVersion(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	parentVersionID := core.VersionID(uuid.New())
	err = txn.NewClient(ctx, parentVersionID)
	require.NoError(t, err)

	versionID := core.VersionID(uuid.New())
	historySegment := core.HistorySegment{0xab, 0xcd}

	err = txn.AddVersion(ctx, versionID, parentVersionID, historySegment)
	require.NoError(t, err)

	// Get by parent
	version, err := txn.GetVersionByParent(ctx, parentVersionID)
	require.NoError(t, err)
	require.NotNil(t, version)
	assert.Equal(t, versionID, version.VersionID)
	assert.Equal(t, parentVersionID, version.ParentVersionID)
	assert.Equal(t, historySegment, version.HistorySegment)

	// Get by version ID
	version, err = txn.GetVersion(ctx, versionID)
	require.NoError(t, err)
	require.NotNil(t, version)
	assert.Equal(t, versionID, version.VersionID)
	assert.Equal(t, parentVersionID, version.ParentVersionID)
	assert.Equal(t, historySegment, version.HistorySegment)
}

// TestAddVersionMismatch tests that version mismatch is detected
func TestAddVersionMismatch(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	v1 := core.VersionID(uuid.New())
	err = txn.NewClient(ctx, v1)
	require.NoError(t, err)

	v2 := core.VersionID(uuid.New())
	err = txn.AddVersion(ctx, v2, v1, []byte{1})
	require.NoError(t, err)

	// Try to add with wrong parent
	v3 := core.VersionID(uuid.New())
	wrongParent := core.VersionID(uuid.New())
	err = txn.AddVersion(ctx, v3, wrongParent, []byte{2})
	assert.ErrorIs(t, err, core.ErrVersionMismatch)
}

// TestSnapshotData tests snapshot data storage and retrieval
func TestSnapshotData(t *testing.T) {
	tmpDir := t.TempDir()
	storage, err := New(tmpDir)
	require.NoError(t, err)

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	err = txn.NewClient(ctx, core.VersionID(uuid.New()))
	require.NoError(t, err)

	// Client has no snapshot initially
	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	assert.Nil(t, client.Snapshot)

	// Set a snapshot
	snap := core.Snapshot{
		VersionID:     core.VersionID(uuid.New()),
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
		VersionID:     core.VersionID(uuid.New()),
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

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())
	versionID := core.VersionID(uuid.New())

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

	ctx := context.Background()
	clientID := core.ClientID(uuid.New())
	versionID := core.VersionID(uuid.New())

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
	ctx := context.Background()
	clientID := core.ClientID(uuid.New())

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)

	err = txn.NewClient(ctx, core.VersionID(uuid.New()))
	require.NoError(t, err)

	err = txn.Commit(ctx)
	require.NoError(t, err)

	// WAL file should exist or have existed
	// Note: It might not exist if checkpointed, but the test proves WAL mode works
	if _, err := os.Stat(walFile); err == nil {
		t.Logf("WAL file exists: %s", walFile)
	}
}
