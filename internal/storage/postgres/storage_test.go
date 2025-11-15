package postgres

import (
	"context"
	"testing"
	"time"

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

// TestGetClientEmpty tests getting a non-existent client
func TestGetClientEmpty(t *testing.T) {
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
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
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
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
	err = txn.AddVersion(ctx, newVersionID, core.HistorySegment{1, 1})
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

	// Commit the transaction
	err = txn.Commit(ctx)
	require.NoError(t, err)
}

// TestGetVersionsAfterEmpty tests getting versions when empty
func TestGetVersionsAfterEmpty(t *testing.T) {
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	versions, err := txn.GetVersionsAfter(ctx, core.VersionID(newUUIDV7(t)), 0)
	require.NoError(t, err)
	assert.Empty(t, versions)
}

// TestAddVersionAndGetVersion tests adding and retrieving versions
func TestAddVersionAndGetVersion(t *testing.T) {
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	initialVersionID := core.VersionID(newUUIDV7(t))
	err = txn.NewClient(ctx, initialVersionID)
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

	err = txn.Commit(ctx)
	require.NoError(t, err)
}

// TestGetVersionsAfter tests retrieving multiple versions
func TestGetVersionsAfter(t *testing.T) {
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
	clientID := core.ClientID(newUUIDV7(t))

	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	v1 := core.VersionID(newUUIDV7(t))
	err = txn.NewClient(ctx, v1)
	require.NoError(t, err)

	// Add multiple versions
	v2 := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, v2, core.HistorySegment{1})
	require.NoError(t, err)

	v3 := core.VersionID(newUUIDV7(t))
	err = txn.AddVersion(ctx, v3, core.HistorySegment{2})
	require.NoError(t, err)

	// Get versions after v1
	versions, err := txn.GetVersionsAfter(ctx, v1, 0)
	require.NoError(t, err)
	assert.Len(t, versions, 2)
	assert.Equal(t, v2, versions[0].VersionID)
	assert.Equal(t, v3, versions[1].VersionID)
}

// TestSnapshotData tests snapshot data storage and retrieval
func TestSnapshotData(t *testing.T) {
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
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

	// Old version should return nil (not error like SQLite)
	data, err = txn.GetSnapshotData(ctx, snap.VersionID)
	require.NoError(t, err)
	assert.Nil(t, data)

	err = txn.Commit(ctx)
	require.NoError(t, err)
}

// TestTransactionCommit tests that committed changes persist
func TestTransactionCommit(t *testing.T) {
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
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
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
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

// TestConcurrentAccess tests that different clients can write concurrently
func TestConcurrentAccess(t *testing.T) {
	t.Parallel()
	storage := newTestDB(t)

	ctx := context.Background()
	client1 := core.ClientID(newUUIDV7(t))
	client2 := core.ClientID(newUUIDV7(t))

	// Create two clients concurrently
	done := make(chan error, 2)

	go func() {
		txn, err := storage.Txn(ctx, client1)
		if err != nil {
			done <- err
			return
		}
		defer txn.Rollback(ctx)

		err = txn.NewClient(ctx, core.VersionID(newUUIDV7(t)))
		if err != nil {
			done <- err
			return
		}

		done <- txn.Commit(ctx)
	}()

	go func() {
		txn, err := storage.Txn(ctx, client2)
		if err != nil {
			done <- err
			return
		}
		defer txn.Rollback(ctx)

		err = txn.NewClient(ctx, core.VersionID(newUUIDV7(t)))
		if err != nil {
			done <- err
			return
		}

		done <- txn.Commit(ctx)
	}()

	// Wait for both to complete
	err1 := <-done
	err2 := <-done

	require.NoError(t, err1)
	require.NoError(t, err2)
}
