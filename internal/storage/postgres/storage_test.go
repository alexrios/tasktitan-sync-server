package postgres

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/alexrios/taskchampion-sync-server/internal/core"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// getTestDatabaseURL returns the DATABASE_URL for testing or skips the test
func getTestDatabaseURL(t *testing.T) string {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		t.Skip("DATABASE_URL not set, skipping Postgres tests")
	}
	return dbURL
}

// setupTestDatabase creates tables and returns a storage instance
func setupTestDatabase(t *testing.T) (*Storage, func()) {
	ctx := context.Background()
	dbURL := getTestDatabaseURL(t)

	// Connect directly to create schema
	conn, err := pgx.Connect(ctx, dbURL)
	require.NoError(t, err)
	defer conn.Close(ctx)

	// Drop tables if they exist (cleanup from previous tests)
	_, _ = conn.Exec(ctx, "DROP TABLE IF EXISTS versions CASCADE")
	_, _ = conn.Exec(ctx, "DROP TABLE IF EXISTS clients CASCADE")

	// Create schema
	schema := `
		CREATE TABLE clients (
			client_id UUID PRIMARY KEY,
			latest_version_id UUID default '00000000-0000-0000-0000-000000000000',
			snapshot_version_id UUID,
			versions_since_snapshot INTEGER,
			snapshot_timestamp BIGINT,
			snapshot BYTEA);

		CREATE TABLE versions (
			client_id UUID NOT NULL,
			FOREIGN KEY(client_id) REFERENCES clients (client_id) ON DELETE CASCADE,
			version_id UUID NOT NULL,
			parent_version_id UUID,
			history_segment BYTEA,
			CONSTRAINT versions_pkey PRIMARY KEY (client_id, version_id)
		);
		CREATE INDEX versions_by_parent ON versions (parent_version_id);
	`

	_, err = conn.Exec(ctx, schema)
	require.NoError(t, err)

	// Create storage
	storage, err := New(ctx, dbURL)
	require.NoError(t, err)

	// Return cleanup function
	cleanup := func() {
		storage.Close()
	}

	return storage, cleanup
}

// TestGetClientEmpty tests getting a non-existent client
func TestGetClientEmpty(t *testing.T) {
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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

	// Commit the transaction
	err = txn.Commit(ctx)
	require.NoError(t, err)
}

// TestGetVersionByParentEmpty tests getting version by parent when empty
func TestGetVersionByParentEmpty(t *testing.T) {
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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

	err = txn.Commit(ctx)
	require.NoError(t, err)
}

// TestAddVersionMismatch tests that version mismatch is detected
func TestAddVersionMismatch(t *testing.T) {
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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

	// Old version should return nil (not error like SQLite)
	data, err = txn.GetSnapshotData(ctx, snap.VersionID)
	require.NoError(t, err)
	assert.Nil(t, data)

	err = txn.Commit(ctx)
	require.NoError(t, err)
}

// TestTransactionCommit tests that committed changes persist
func TestTransactionCommit(t *testing.T) {
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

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

// TestConcurrentAccess tests that different clients can write concurrently
func TestConcurrentAccess(t *testing.T) {
	storage, cleanup := setupTestDatabase(t)
	defer cleanup()

	ctx := context.Background()
	client1 := core.ClientID(uuid.New())
	client2 := core.ClientID(uuid.New())

	// Create two clients concurrently
	done := make(chan error, 2)

	go func() {
		txn, err := storage.Txn(ctx, client1)
		if err != nil {
			done <- err
			return
		}
		defer txn.Rollback(ctx)

		err = txn.NewClient(ctx, core.VersionID(uuid.New()))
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

		err = txn.NewClient(ctx, core.VersionID(uuid.New()))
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
