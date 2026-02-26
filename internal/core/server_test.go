package core

import (
	"testing"
	"time"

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

// setup creates a new storage and client ID for testing
func setup(t *testing.T) (*InMemoryStorage, ClientID) {
	storage := NewInMemoryStorage()
	clientID := ClientID(newUUIDV7(t))
	return storage, clientID
}

// addVersions adds a number of versions to the storage for testing
func addVersions(t *testing.T, storage Storage, clientID ClientID, numVersions int, snapshotVersion *int, snapshotDaysAgo *int) []VersionID {
	ctx := t.Context()
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	var versions []VersionID
	versionID := VersionID(NilVersionID)

	err = txn.NewClient(ctx, versionID)
	require.NoError(t, err)

	for vnum := range numVersions {
		versionID = VersionID(newUUIDV7(t))
		versions = append(versions, versionID)

		// Generate some unique data for this version
		historySegment := HistorySegment{0, 0, byte(vnum)}
		err = txn.AddVersion(ctx, versionID, historySegment)
		require.NoError(t, err)

		if snapshotVersion != nil && *snapshotVersion == vnum {
			timestamp := time.Now().UTC()
			if snapshotDaysAgo != nil {
				timestamp = timestamp.AddDate(0, 0, -*snapshotDaysAgo)
			}

			snapshot := Snapshot{
				VersionID:     versionID,
				VersionsSince: 0,
				Timestamp:     timestamp,
			}
			// Generate some unique data for this snapshot
			snapshotData := []byte{byte(vnum)}
			err = txn.SetSnapshot(ctx, snapshot, snapshotData)
			require.NoError(t, err)
		}
	}

	err = txn.Commit(ctx)
	require.NoError(t, err)

	return versions
}

// Test snapshot urgency max function
func TestSnapshotUrgencyMax(t *testing.T) {
	assert.Equal(t, SnapshotNone, SnapshotNone.Max(SnapshotNone))
	assert.Equal(t, SnapshotLow, SnapshotNone.Max(SnapshotLow))
	assert.Equal(t, SnapshotHigh, SnapshotNone.Max(SnapshotHigh))
	assert.Equal(t, SnapshotLow, SnapshotLow.Max(SnapshotNone))
	assert.Equal(t, SnapshotLow, SnapshotLow.Max(SnapshotLow))
	assert.Equal(t, SnapshotHigh, SnapshotLow.Max(SnapshotHigh))
	assert.Equal(t, SnapshotHigh, SnapshotHigh.Max(SnapshotNone))
	assert.Equal(t, SnapshotHigh, SnapshotHigh.Max(SnapshotLow))
	assert.Equal(t, SnapshotHigh, SnapshotHigh.Max(SnapshotHigh))
}

// Test snapshot urgency calculation based on days
func TestSnapshotUrgencyForDays(t *testing.T) {
	config := DefaultServerConfig()

	assert.Equal(t, SnapshotNone, SnapshotNone.ForDays(config, 0))
	assert.Equal(t, SnapshotLow, SnapshotNone.ForDays(config, config.SnapshotDays))
	assert.Equal(t, SnapshotHigh, SnapshotNone.ForDays(config, config.SnapshotDays*2))
}

// Test snapshot urgency calculation based on versions
func TestSnapshotUrgencyForVersions(t *testing.T) {
	config := DefaultServerConfig()

	assert.Equal(t, SnapshotNone, SnapshotNone.ForVersions(config, 0))
	assert.Equal(t, SnapshotLow, SnapshotNone.ForVersions(config, config.SnapshotVersions))
	assert.Equal(t, SnapshotHigh, SnapshotNone.ForVersions(config, config.SnapshotVersions*2))
}

// Test GetChildVersion with initial NIL version
func TestGetChildVersionNotFoundInitialNil(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	// Create client with NIL version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, VersionID(NilVersionID))
	require.NoError(t, err)
	err = txn.Commit(ctx)
	require.NoError(t, err)

	server := NewServer(DefaultServerConfig(), storage)

	// When no latest version exists, the first version is NotFound
	result, err := server.GetChildVersion(ctx, clientID, VersionID(NilVersionID))
	require.NoError(t, err)
	assert.Equal(t, GetVersionNotFound, result.Status)
}

// Test GetChildVersion with initial continuing (any parent is NOT_FOUND when client is empty)
func TestGetChildVersionNotFoundInitialContinuing(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	// Create client with NIL version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, VersionID(NilVersionID))
	require.NoError(t, err)
	err = txn.Commit(ctx)
	require.NoError(t, err)

	server := NewServer(DefaultServerConfig(), storage)

	// When no latest version exists, any child version is NOT_FOUND
	result, err := server.GetChildVersion(ctx, clientID, VersionID(newUUIDV7(t)))
	require.NoError(t, err)
	assert.Equal(t, GetVersionNotFound, result.Status)
}

// Test GetChildVersion when client is up to date
func TestGetChildVersionNotFoundUpToDate(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	parentVersionID := VersionID(newUUIDV7(t))

	// Create client and add a parent version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, VersionID(NilVersionID))
	require.NoError(t, err)
	err = txn.AddVersion(ctx, parentVersionID, HistorySegment{})
	require.NoError(t, err)
	err = txn.Commit(ctx)
	require.NoError(t, err)

	server := NewServer(DefaultServerConfig(), storage)

	// Requesting the child of the latest version returns NotFound
	result, err := server.GetChildVersion(ctx, clientID, parentVersionID)
	require.NoError(t, err)
	assert.Equal(t, GetVersionNotFound, result.Status)
}

// Test GetChildVersion returns Gone for a random parent (not latest, not NIL)
func TestGetChildVersionGone(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	v1 := VersionID(newUUIDV7(t))

	// Create client with one version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, VersionID(NilVersionID))
	require.NoError(t, err)
	err = txn.AddVersion(ctx, v1, HistorySegment{1})
	require.NoError(t, err)
	err = txn.Commit(ctx)
	require.NoError(t, err)

	server := NewServer(DefaultServerConfig(), storage)

	// Requesting a child for a random parent (not latest, not the actual parent) returns Gone
	randomParent := VersionID(newUUIDV7(t))
	result, err := server.GetChildVersion(ctx, clientID, randomParent)
	require.NoError(t, err)
	assert.Equal(t, GetVersionGone, result.Status)
}

// Test GetChildVersion returns success when version exists
func TestGetChildVersionSuccess(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	v1 := VersionID(newUUIDV7(t))
	historySegment := HistorySegment{1, 2, 3}

	// Create client with one version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, VersionID(NilVersionID))
	require.NoError(t, err)
	err = txn.AddVersion(ctx, v1, historySegment)
	require.NoError(t, err)
	err = txn.Commit(ctx)
	require.NoError(t, err)

	server := NewServer(DefaultServerConfig(), storage)

	// Request the child of NIL, which is v1
	result, err := server.GetChildVersion(ctx, clientID, VersionID(NilVersionID))
	require.NoError(t, err)
	assert.Equal(t, GetVersionSuccess, result.Status)
	assert.Equal(t, v1, result.VersionID)
	assert.Equal(t, historySegment, result.HistorySegment)
}

// Test AddVersion with no existing client returns error
func TestAddVersionNoSuchClient(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	server := NewServer(DefaultServerConfig(), storage)

	// Try to add version for non-existent client
	_, _, err := server.AddVersion(ctx, clientID, VersionID(NilVersionID), []byte{1})
	assert.ErrorIs(t, err, ErrNoSuchClient)
}

// Test AddVersion successfully adds first version
func TestAddVersionFirstVersion(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	// Create client
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, VersionID(NilVersionID))
	require.NoError(t, err)
	err = txn.Commit(ctx)
	require.NoError(t, err)

	server := NewServer(DefaultServerConfig(), storage)

	historySegment := HistorySegment{1, 2, 3}
	result, urgency, err := server.AddVersion(ctx, clientID, VersionID(NilVersionID), historySegment)
	require.NoError(t, err)

	// Should succeed
	assert.Equal(t, AddVersionOk, result.Status)
	assert.NotEqual(t, uuid.Nil, uuid.UUID(result.VersionID))

	// Should request snapshot (no snapshot exists)
	assert.Equal(t, SnapshotHigh, urgency)

	// Verify the version was stored
	txn, err = storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	require.NoError(t, err)
	require.NotNil(t, client)
	assert.Equal(t, result.VersionID, client.LatestVersionID)

	version, err := txn.GetVersion(ctx, result.VersionID)
	require.NoError(t, err)
	require.NotNil(t, version)
	assert.Equal(t, result.VersionID, version.VersionID)
	assert.Equal(t, historySegment, version.HistorySegment)
}

// Test AddVersion rejects mismatched parent
func TestAddVersionRejectsMismatchedParent(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	v1 := VersionID(newUUIDV7(t))

	// Create client with one version
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	err = txn.NewClient(ctx, VersionID(NilVersionID))
	require.NoError(t, err)
	err = txn.AddVersion(ctx, v1, HistorySegment{1})
	require.NoError(t, err)
	err = txn.Commit(ctx)
	require.NoError(t, err)

	server := NewServer(DefaultServerConfig(), storage)

	// Try to add with wrong parent
	wrongParent := VersionID(newUUIDV7(t))
	result, urgency, err := server.AddVersion(ctx, clientID, wrongParent, []byte{2})
	require.NoError(t, err)

	// Should be rejected
	assert.Equal(t, AddVersionExpectedParent, result.Status)
	assert.Equal(t, v1, result.ExpectedParentID)
	assert.Equal(t, SnapshotNone, urgency)
}

// Test AddVersion with snapshot urgency calculation
func TestAddVersionSnapshotUrgency(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()
	config := DefaultServerConfig()

	// Add versions with a recent snapshot
	snapshotAt := 5
	snapshotDaysAgo := 7
	versions := addVersions(t, storage, clientID, 10, &snapshotAt, &snapshotDaysAgo)

	server := NewServer(config, storage)

	// Add another version
	result, urgency, err := server.AddVersion(ctx, clientID, versions[len(versions)-1], []byte{99})
	require.NoError(t, err)
	assert.Equal(t, AddVersionOk, result.Status)

	// Urgency should be None (snapshot is recent enough)
	assert.Equal(t, SnapshotNone, urgency)
}

// Test AddSnapshot for recent version succeeds
func TestAddSnapshotSuccess(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	versions := addVersions(t, storage, clientID, 3, nil, nil)

	server := NewServer(DefaultServerConfig(), storage)

	// Add snapshot for the latest version
	snapshotData := []byte{1, 2, 3, 4, 5}
	err := server.AddSnapshot(ctx, clientID, versions[len(versions)-1], snapshotData)
	require.NoError(t, err)

	// Verify snapshot was stored
	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.NotNil(t, versionID)
	assert.Equal(t, versions[len(versions)-1], *versionID)
	assert.Equal(t, snapshotData, data)
}

// Test AddSnapshot rejects old version (beyond search window)
func TestAddSnapshotRejectsOldVersion(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	// Add more versions than SnapshotSearchLen
	versions := addVersions(t, storage, clientID, 10, nil, nil)

	server := NewServer(DefaultServerConfig(), storage)

	// Try to add snapshot for the first version (too old)
	snapshotData := []byte{1, 2, 3}
	err := server.AddSnapshot(ctx, clientID, versions[0], snapshotData)
	require.NoError(t, err) // Should not error, just silently reject

	// Verify no snapshot was stored
	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.Nil(t, versionID)
	assert.Nil(t, data)
}

// Test AddSnapshot rejects duplicate snapshot
func TestAddSnapshotRejectsDuplicate(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	snapshotAt := 2
	versions := addVersions(t, storage, clientID, 3, &snapshotAt, nil)

	server := NewServer(DefaultServerConfig(), storage)

	// Try to add the same snapshot again
	snapshotData := []byte{9, 9, 9}
	err := server.AddSnapshot(ctx, clientID, versions[snapshotAt], snapshotData)
	require.NoError(t, err) // Should not error, just silently reject

	// Verify original snapshot is still there
	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.NotNil(t, versionID)
	// Original snapshot data was []byte{byte(snapshotAt)}
	assert.Equal(t, []byte{byte(snapshotAt)}, data)
}

// Test GetSnapshot with no snapshot returns nil
func TestGetSnapshotNoSnapshot(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	// Create client with no snapshot
	addVersions(t, storage, clientID, 1, nil, nil)

	server := NewServer(DefaultServerConfig(), storage)

	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.Nil(t, versionID)
	assert.Nil(t, data)
}

// Test AddSnapshot rejects version newer than latest
func TestAddSnapshotRejectsNewerThanLatest(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	versions := addVersions(t, storage, clientID, 3, nil, nil)

	server := NewServer(DefaultServerConfig(), storage)

	// Create a version ID that is newer than the latest
	futureVersionID := VersionID(newUUIDV7(t))

	err := server.AddSnapshot(ctx, clientID, futureVersionID, []byte{1, 2, 3})
	require.NoError(t, err)

	// Verify no snapshot was stored (silently rejected)
	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.Nil(t, versionID)
	assert.Nil(t, data)
	_ = versions
}

// Test AddSnapshot rejects non-existent version
func TestAddSnapshotRejectsNonExistentVersion(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	versions := addVersions(t, storage, clientID, 3, nil, nil)

	server := NewServer(DefaultServerConfig(), storage)

	// Use a version ID that has an older timestamp (so it passes the "newer than latest" check)
	// but doesn't actually exist in storage
	oldTime := time.Now().Add(-1 * time.Second)
	nonExistentVersionID := VersionID(CreateUUIDv7LowerBound(oldTime))

	err := server.AddSnapshot(ctx, clientID, nonExistentVersionID, []byte{1, 2, 3})
	require.NoError(t, err)

	// Verify no snapshot was stored (silently rejected)
	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.Nil(t, versionID)
	assert.Nil(t, data)
	_ = versions
}

// Test AddSnapshot rejects snapshot older than existing snapshot
func TestAddSnapshotRejectsOlderThanExisting(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	// Add versions with a snapshot at version 2 (the latest)
	snapshotAt := 2
	versions := addVersions(t, storage, clientID, 3, &snapshotAt, nil)

	server := NewServer(DefaultServerConfig(), storage)

	// Try to add a snapshot for version 0 (older than the existing snapshot at version 2)
	err := server.AddSnapshot(ctx, clientID, versions[0], []byte{9, 9, 9})
	require.NoError(t, err)

	// Verify original snapshot is still there (older snapshot was rejected)
	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.NotNil(t, versionID)
	assert.Equal(t, versions[snapshotAt], *versionID)
	assert.Equal(t, []byte{byte(snapshotAt)}, data)
}

// Test AddSnapshot rejects snapshot with expired timestamp (older than SnapshotMaxAge)
func TestAddSnapshotRejectsExpiredTimestamp(t *testing.T) {
	storage, clientID := setup(t)
	ctx := t.Context()

	// Add 3 versions (latest will have a recent timestamp)
	addVersions(t, storage, clientID, 3, nil, nil)

	server := NewServer(DefaultServerConfig(), storage)

	// Create a version ID with a timestamp older than SnapshotMaxAge (5 minutes)
	oldTime := time.Now().Add(-10 * time.Minute)
	expiredVersionID := VersionID(CreateUUIDv7LowerBound(oldTime))

	err := server.AddSnapshot(ctx, clientID, expiredVersionID, []byte{1, 2, 3})
	require.NoError(t, err)

	// Verify no snapshot was stored (silently rejected due to expired timestamp)
	versionID, data, err := server.GetSnapshot(ctx, clientID)
	require.NoError(t, err)
	assert.Nil(t, versionID)
	assert.Nil(t, data)
}

// Test GetSnapshot with non-existent client
func TestGetSnapshotNoSuchClient(t *testing.T) {
	storage, _ := setup(t)
	ctx := t.Context()

	server := NewServer(DefaultServerConfig(), storage)

	nonExistentClient := ClientID(newUUIDV7(t))
	_, _, err := server.GetSnapshot(ctx, nonExistentClient)
	assert.ErrorIs(t, err, ErrNoSuchClient)
}
