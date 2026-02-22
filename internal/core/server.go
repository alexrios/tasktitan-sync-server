package core

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// SnapshotSearchLen is the number of versions to search back from the latest
// to find the version for a newly-added snapshot. Snapshots for versions older
// than this will be rejected.
const SnapshotSearchLen = 5

// SnapshotMaxAge is the maximum age for a snapshot to be accepted without
// walking the version chain. If a snapshot is older than this duration compared
// to the latest version, it's immediately rejected as too old.
const SnapshotMaxAge = 5 * time.Minute

// Server implements the TaskChampion sync protocol
type Server struct {
	config  ServerConfig
	storage Storage
}

// NewServer creates a new server with the given configuration and storage
func NewServer(config ServerConfig, storage Storage) *Server {
	return &Server{
		config:  config,
		storage: storage,
	}
}

// GetChildVersion implements the GetChildVersion protocol transaction
// It retrieves the child version of the given parent version (next version after parentVersionID)
func (s *Server) GetChildVersion(ctx context.Context, clientID ClientID, parentVersionID VersionID) (*GetVersionResult, error) {
	// Use ReadCommitted for read-only operations to improve concurrency
	txn, err := s.storage.TxnWithIsolation(ctx, clientID, ReadCommitted)
	if err != nil {
		return nil, err
	}
	defer func(txn StorageTxn, ctx context.Context) {
		err := txn.Rollback(ctx)
		if err != nil {
			slog.Error("error rolling back", "error", err)
		}
	}(txn, ctx)

	client, err := txn.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, ErrNoSuchClient
	}

	// Use GetVersionsAfter to find the next version after parentVersionID
	// This leverages UUIDv7's natural chronological ordering
	versions, err := txn.GetVersionsAfter(ctx, parentVersionID, 1)
	if err != nil {
		return nil, err
	}

	if len(versions) > 0 {
		version := versions[0]
		return &GetVersionResult{
			Status:         GetVersionSuccess,
			VersionID:      version.VersionID,
			HistorySegment: version.HistorySegment,
		}, nil
	}

	// Return NotFound if an AddVersion with this parent_version_id would succeed
	// AddVersion will succeed if either:
	// - the requested parent version is the latest version; or
	// - there is no latest version (NIL_VERSION_ID)
	if client.LatestVersionID == parentVersionID || client.LatestVersionID.IsNil() {
		return &GetVersionResult{Status: GetVersionNotFound}, nil
	}

	// Otherwise return Gone
	return &GetVersionResult{Status: GetVersionGone}, nil
}

// GetVersionsBatch retrieves multiple versions after a given version ID
// This method leverages UUIDv7's natural ordering for efficient batch retrieval
// Returns versions in chronological order (oldest to newest)
func (s *Server) GetVersionsBatch(ctx context.Context, clientID ClientID, afterVersionID VersionID, limit int) ([]*Version, error) {
	// Use ReadCommitted for read-only batch operations
	txn, err := s.storage.TxnWithIsolation(ctx, clientID, ReadCommitted)
	if err != nil {
		return nil, err
	}
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	if err != nil {
		return nil, err
	}
	if client == nil {
		return nil, ErrNoSuchClient
	}

	versions, err := txn.GetVersionsAfter(ctx, afterVersionID, limit)
	if err != nil {
		return nil, err
	}

	return versions, nil
}

// AddVersion implements the AddVersion protocol transaction
// It adds a new version to the version chain
func (s *Server) AddVersion(ctx context.Context, clientID ClientID, parentVersionID VersionID, historySegment HistorySegment) (*AddVersionResult, SnapshotUrgency, error) {
	slog.Debug("add_version", "client_id", clientID.String(), "parent_version_id", parentVersionID.String())

	// Use RepeatableRead for write operations (sufficient for version chain consistency)
	txn, err := s.storage.TxnWithIsolation(ctx, clientID, RepeatableRead)
	if err != nil {
		return nil, SnapshotNone, err
	}
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	if err != nil {
		return nil, SnapshotNone, err
	}
	if client == nil {
		return nil, SnapshotNone, ErrNoSuchClient
	}

	// Check if this version is acceptable
	// Verify that the new version would come after the latest version (using UUIDv7 ordering)
	if !client.LatestVersionID.IsNil() && parentVersionID != client.LatestVersionID {
		slog.Debug("add_version request rejected: mismatched latest_version_id")
		return &AddVersionResult{
			Status:           AddVersionExpectedParent,
			ExpectedParentID: client.LatestVersionID,
		}, SnapshotNone, nil
	}

	// Generate a new version ID
	uuidv7, err := uuid.NewV7()
	if err != nil {
		return nil, SnapshotNone, err
	}
	versionID := VersionID(uuidv7)
	slog.Debug("add_version request accepted", "new_version_id", versionID.String())

	// Update the database
	if err := txn.AddVersion(ctx, versionID, historySegment); err != nil {
		return nil, SnapshotNone, err
	}

	if err := txn.Commit(ctx); err != nil {
		return nil, SnapshotNone, err
	}

	// Calculate snapshot urgency
	// Note: client.Snapshot.VersionsSince reflects the pre-increment value (before
	// this version was added), so add 1 to get the actual count after the commit.
	var timeUrgency, versionUrgency SnapshotUrgency

	if client.Snapshot == nil {
		timeUrgency = SnapshotHigh
		versionUrgency = SnapshotHigh
	} else {
		days := int64(time.Since(client.Snapshot.Timestamp).Hours() / 24)
		timeUrgency = SnapshotNone.ForDays(s.config, days)

		versionUrgency = SnapshotNone.ForVersions(s.config, client.Snapshot.VersionsSince+1)
	}

	urgency := timeUrgency.Max(versionUrgency)

	return &AddVersionResult{
		Status:    AddVersionOk,
		VersionID: versionID,
	}, urgency, nil
}

// AddSnapshot implements the AddSnapshot protocol transaction
// It stores a snapshot for the given version
func (s *Server) AddSnapshot(ctx context.Context, clientID ClientID, versionID VersionID, data []byte) error {
	slog.Debug("add_snapshot", "client_id", clientID.String(), "version_id", versionID.String())

	txn, err := s.storage.Txn(ctx, clientID)
	if err != nil {
		return err
	}
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	if err != nil {
		return err
	}
	if client == nil {
		return ErrNoSuchClient
	}

	// NOTE: if the snapshot is rejected, we log about it and return Ok(()),
	// as there's no reason to report an error to the client

	// Check if we already have this snapshot
	if client.Snapshot != nil && client.Snapshot.VersionID == versionID {
		slog.Debug("rejecting snapshot: already exists", "version_id", versionID.String())
		return nil
	}

	// Fast timestamp-based check to reject old snapshots before walking the chain
	// This optimization leverages UUIDv7's embedded timestamp to avoid expensive chain walking
	if !client.LatestVersionID.IsNil() && !versionID.IsNil() {
		latestTime := client.LatestVersionID.GetTimestamp()
		snapshotTime := versionID.GetTimestamp()

		// Reject if snapshot is older than SnapshotMaxAge compared to latest version
		if !latestTime.IsZero() && !snapshotTime.IsZero() {
			age := latestTime.Sub(snapshotTime)
			if age > SnapshotMaxAge {
				slog.Debug("rejecting snapshot: too old based on timestamp",
					"version_id", versionID.String(),
					"age", age,
					"max_age", SnapshotMaxAge)
				return nil
			}
		}
	}

	// With UUIDv7, versions are naturally ordered by timestamp (higher UUID = newer)
	// Check that snapshot version is not newer than latest version
	if versionID.Compare(client.LatestVersionID) > 0 {
		slog.Debug("rejecting snapshot: version is newer than latest version",
			"version_id", versionID.String(),
			"latest_version_id", client.LatestVersionID.String())
		return nil
	}

	// Check if the version exists
	version, err := txn.GetVersion(ctx, versionID)
	if err != nil {
		return err
	}
	if version == nil {
		slog.Debug("rejecting snapshot: version not found", "version_id", versionID.String())
		return nil
	}

	// Check that snapshot is not older than existing snapshot
	if client.Snapshot != nil && versionID.Compare(client.Snapshot.VersionID) < 0 {
		slog.Debug("rejecting snapshot: newer snapshot already exists",
			"version_id", versionID.String(),
			"snapshot_version_id", client.Snapshot.VersionID.String())
		return nil
	}

	// Check if the version is too old (not within recent snapshots)
	// Get recent versions to validate the snapshot is not too old
	recentVersions, err := txn.GetVersionsAfter(ctx, versionID, SnapshotSearchLen)
	if err != nil {
		return err
	}

	// If we got more than SnapshotSearchLen versions after this one, it's too old
	if len(recentVersions) >= SnapshotSearchLen {
		slog.Warn("rejecting snapshot: version too old", "version_id", versionID.String())
		return nil
	}

	slog.Debug("accepting snapshot", "version_id", versionID.String())

	snapshot := Snapshot{
		VersionID:     versionID,
		Timestamp:     time.Now().UTC(),
		VersionsSince: 0,
	}

	if err := txn.SetSnapshot(ctx, snapshot, data); err != nil {
		return err
	}

	return txn.Commit(ctx)
}

// GetSnapshot implements the GetSnapshot protocol transaction
// It retrieves the latest snapshot for the client
func (s *Server) GetSnapshot(ctx context.Context, clientID ClientID) (*VersionID, []byte, error) {
	// Use ReadCommitted for read-only snapshot retrieval
	txn, err := s.storage.TxnWithIsolation(ctx, clientID, ReadCommitted)
	if err != nil {
		return nil, nil, err
	}
	defer txn.Rollback(ctx)

	client, err := txn.GetClient(ctx)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		return nil, nil, ErrNoSuchClient
	}

	if client.Snapshot == nil {
		return nil, nil, nil
	}

	data, err := txn.GetSnapshotData(ctx, client.Snapshot.VersionID)
	if err != nil {
		return nil, nil, err
	}

	if data == nil {
		return nil, nil, nil
	}

	return &client.Snapshot.VersionID, data, nil
}

// CreateClient creates a new client with the NIL version
func (s *Server) CreateClient(ctx context.Context, clientID ClientID) error {
	txn, err := s.storage.Txn(ctx, clientID)
	if err != nil {
		return err
	}
	defer txn.Rollback(ctx)

	if err := txn.NewClient(ctx, VersionID(NilVersionID)); err != nil {
		return err
	}

	return txn.Commit(ctx)
}
