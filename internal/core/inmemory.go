package core

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"
)

type clientVersionKey struct {
	ClientID  uuid.UUID
	VersionID uuid.UUID
}

type clientParentKey struct {
	ClientID      uuid.UUID
	ParentVersion uuid.UUID
}

// InMemoryStorage is an in-memory implementation of Storage for testing
type InMemoryStorage struct {
	mu        sync.Mutex
	clients   map[uuid.UUID]*Client
	versions  map[clientVersionKey]*Version
	children  map[clientParentKey]uuid.UUID
	snapshots map[uuid.UUID][]byte
}

// NewInMemoryStorage creates a new in-memory storage
func NewInMemoryStorage() *InMemoryStorage {
	return &InMemoryStorage{
		clients:   make(map[uuid.UUID]*Client),
		versions:  make(map[clientVersionKey]*Version),
		children:  make(map[clientParentKey]uuid.UUID),
		snapshots: make(map[uuid.UUID][]byte),
	}
}

// Txn creates a new transaction for the given client
func (s *InMemoryStorage) Txn(ctx context.Context, clientID ClientID) (StorageTxn, error) {
	s.mu.Lock()
	return &inMemoryTxn{
		storage:   s,
		clientID:  clientID,
		written:   false,
		committed: false,
	}, nil
}

// inMemoryTxn is an in-memory transaction
type inMemoryTxn struct {
	storage   *InMemoryStorage
	clientID  ClientID
	written   bool
	committed bool
}

// GetClient retrieves the client
func (t *inMemoryTxn) GetClient(ctx context.Context) (*Client, error) {
	client, ok := t.storage.clients[uuid.UUID(t.clientID)]
	if !ok {
		return nil, nil
	}

	// Return a copy to avoid mutation
	result := &Client{
		LatestVersionID: client.LatestVersionID,
	}
	if client.Snapshot != nil {
		snapshot := *client.Snapshot
		result.Snapshot = &snapshot
	}
	return result, nil
}

// NewClient creates a new client
func (t *inMemoryTxn) NewClient(ctx context.Context, latestVersionID VersionID) error {
	if _, exists := t.storage.clients[uuid.UUID(t.clientID)]; exists {
		return fmt.Errorf("client already exists")
	}

	t.storage.clients[uuid.UUID(t.clientID)] = &Client{
		LatestVersionID: latestVersionID,
	}
	t.written = true
	return nil
}

// GetVersion retrieves a version by ID
func (t *inMemoryTxn) GetVersion(ctx context.Context, versionID VersionID) (*Version, error) {
	key := clientVersionKey{
		ClientID:  uuid.UUID(t.clientID),
		VersionID: uuid.UUID(versionID),
	}

	version, ok := t.storage.versions[key]
	if !ok {
		return nil, nil
	}

	// Return a copy
	result := &Version{
		VersionID:       version.VersionID,
		ParentVersionID: version.ParentVersionID,
		HistorySegment:  make(HistorySegment, len(version.HistorySegment)),
	}
	copy(result.HistorySegment, version.HistorySegment)
	return result, nil
}

// GetVersionByParent retrieves a version by parent ID
func (t *inMemoryTxn) GetVersionByParent(ctx context.Context, parentVersionID VersionID) (*Version, error) {
	key := clientParentKey{
		ClientID:      uuid.UUID(t.clientID),
		ParentVersion: uuid.UUID(parentVersionID),
	}

	versionID, ok := t.storage.children[key]
	if !ok {
		return nil, nil
	}

	return t.GetVersion(ctx, VersionID(versionID))
}

// GetVersionsAfter retrieves versions after a given version ID, in chronological order
func (t *inMemoryTxn) GetVersionsAfter(ctx context.Context, afterVersionID VersionID, limit int) ([]*Version, error) {
	var versions []*Version

	// Iterate through all versions for this client
	for key, version := range t.storage.versions {
		// Only consider versions for this client
		if key.ClientID != uuid.UUID(t.clientID) {
			continue
		}

		// Only include versions after the given ID (using string comparison for UUIDv7 ordering)
		if key.VersionID.String() > uuid.UUID(afterVersionID).String() {
			// Create a copy of the version
			v := &Version{
				VersionID:       version.VersionID,
				ParentVersionID: version.ParentVersionID,
				HistorySegment:  make(HistorySegment, len(version.HistorySegment)),
			}
			copy(v.HistorySegment, version.HistorySegment)
			versions = append(versions, v)
		}
	}

	// Sort versions by VersionID (UUIDv7 natural ordering)
	// We can use string comparison since UUIDv7 has lexical ordering that matches chronological order
	for i := 0; i < len(versions)-1; i++ {
		for j := i + 1; j < len(versions); j++ {
			if uuid.UUID(versions[i].VersionID).String() > uuid.UUID(versions[j].VersionID).String() {
				versions[i], versions[j] = versions[j], versions[i]
			}
		}
	}

	// Apply limit if specified
	if limit > 0 && len(versions) > limit {
		versions = versions[:limit]
	}

	return versions, nil
}

// GetSnapshotData retrieves snapshot data
func (t *inMemoryTxn) GetSnapshotData(ctx context.Context, versionID VersionID) ([]byte, error) {
	data, ok := t.storage.snapshots[uuid.UUID(versionID)]
	if !ok {
		return nil, nil
	}

	// Return a copy
	result := make([]byte, len(data))
	copy(result, data)
	return result, nil
}

// AddVersion adds a new version
func (t *inMemoryTxn) AddVersion(ctx context.Context, versionID, parentVersionID VersionID, historySegment HistorySegment) error {
	client, ok := t.storage.clients[uuid.UUID(t.clientID)]
	if !ok {
		return ErrNoSuchClient
	}

	// Check parent version matches latest
	if client.LatestVersionID != parentVersionID && parentVersionID != VersionID(NilVersionID) {
		return ErrVersionMismatch
	}

	// Store version
	key := clientVersionKey{
		ClientID:  uuid.UUID(t.clientID),
		VersionID: uuid.UUID(versionID),
	}

	segment := make(HistorySegment, len(historySegment))
	copy(segment, historySegment)

	t.storage.versions[key] = &Version{
		VersionID:       versionID,
		ParentVersionID: parentVersionID,
		HistorySegment:  segment,
	}

	// Store parent->child mapping
	parentKey := clientParentKey{
		ClientID:      uuid.UUID(t.clientID),
		ParentVersion: uuid.UUID(parentVersionID),
	}
	t.storage.children[parentKey] = uuid.UUID(versionID)

	// Update client latest version
	client.LatestVersionID = versionID

	// Increment versions since snapshot if exists
	if client.Snapshot != nil {
		client.Snapshot.VersionsSince++
	}

	t.written = true
	return nil
}

// SetSnapshot sets the snapshot
func (t *inMemoryTxn) SetSnapshot(ctx context.Context, snapshot Snapshot, data []byte) error {
	client, ok := t.storage.clients[uuid.UUID(t.clientID)]
	if !ok {
		return ErrNoSuchClient
	}

	// Update client snapshot metadata
	client.Snapshot = &Snapshot{
		VersionID:     snapshot.VersionID,
		Timestamp:     snapshot.Timestamp,
		VersionsSince: snapshot.VersionsSince,
	}

	// Store snapshot data
	dataCopy := make([]byte, len(data))
	copy(dataCopy, data)
	t.storage.snapshots[uuid.UUID(snapshot.VersionID)] = dataCopy

	t.written = true
	return nil
}

// Commit commits the transaction
func (t *inMemoryTxn) Commit(ctx context.Context) error {
	if t.committed {
		return fmt.Errorf("transaction already committed")
	}

	t.committed = true
	t.storage.mu.Unlock()
	return nil
}

// Rollback rolls back the transaction
func (t *inMemoryTxn) Rollback(ctx context.Context) error {
	if t.committed {
		return nil
	}

	// Panic if we wrote but didn't commit (helps catch bugs)
	if t.written {
		panic("transaction dropped without commit")
	}

	t.committed = true
	t.storage.mu.Unlock()
	return nil
}
