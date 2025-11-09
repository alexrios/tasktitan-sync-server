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
	ClientID       uuid.UUID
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

type inMemoryTxn struct {
	storage   *InMemoryStorage
	clientID  ClientID
	written   bool
	committed bool
}

// GetClient retrieves the client data
func (t *inMemoryTxn) GetClient(ctx context.Context) (*Client, error) {
	cid := uuid.UUID(t.clientID)
	if client, ok := t.storage.clients[cid]; ok {
		// Return a copy
		clientCopy := *client
		if client.Snapshot != nil {
			snapCopy := *client.Snapshot
			clientCopy.Snapshot = &snapCopy
		}
		return &clientCopy, nil
	}
	return nil, nil
}

// NewClient creates a new client with the given latest version ID
func (t *inMemoryTxn) NewClient(ctx context.Context, latestVersionID VersionID) error {
	cid := uuid.UUID(t.clientID)
	if _, exists := t.storage.clients[cid]; exists {
		return fmt.Errorf("client %s already exists", cid)
	}

	t.storage.clients[cid] = &Client{
		LatestVersionID: latestVersionID,
		Snapshot:        nil,
	}
	t.written = true
	return nil
}

// GetVersion retrieves a version by its ID
func (t *inMemoryTxn) GetVersion(ctx context.Context, versionID VersionID) (*Version, error) {
	key := clientVersionKey{
		ClientID:  uuid.UUID(t.clientID),
		VersionID: uuid.UUID(versionID),
	}
	if version, ok := t.storage.versions[key]; ok {
		// Return a copy
		versionCopy := *version
		versionCopy.HistorySegment = append([]byte(nil), version.HistorySegment...)
		return &versionCopy, nil
	}
	return nil, nil
}

// GetVersionByParent retrieves the child version of the given parent
func (t *inMemoryTxn) GetVersionByParent(ctx context.Context, parentVersionID VersionID) (*Version, error) {
	key := clientParentKey{
		ClientID:       uuid.UUID(t.clientID),
		ParentVersion: uuid.UUID(parentVersionID),
	}
	if childVersionID, ok := t.storage.children[key]; ok {
		return t.GetVersion(ctx, VersionID(childVersionID))
	}
	return nil, nil
}

// GetSnapshotData retrieves the snapshot data for a given version ID
func (t *inMemoryTxn) GetSnapshotData(ctx context.Context, versionID VersionID) ([]byte, error) {
	cid := uuid.UUID(t.clientID)
	client, ok := t.storage.clients[cid]
	if !ok {
		return nil, ErrNoSuchClient
	}

	// Sanity check - ensure the requested version matches the client's snapshot version
	if client.Snapshot == nil || client.Snapshot.VersionID != versionID {
		return nil, fmt.Errorf("unexpected snapshot_version_id")
	}

	if data, ok := t.storage.snapshots[cid]; ok {
		// Return a copy
		dataCopy := append([]byte(nil), data...)
		return dataCopy, nil
	}
	return nil, nil
}

// AddVersion adds a new version to the chain
func (t *inMemoryTxn) AddVersion(ctx context.Context, versionID, parentVersionID VersionID, historySegment HistorySegment) error {
	cid := uuid.UUID(t.clientID)
	client, ok := t.storage.clients[cid]
	if !ok {
		return fmt.Errorf("client %s does not exist", cid)
	}

	// Check if child already exists for this parent
	childKey := clientParentKey{
		ClientID:       cid,
		ParentVersion: uuid.UUID(parentVersionID),
	}
	if _, exists := t.storage.children[childKey]; exists {
		return fmt.Errorf("client %s already has a child for %s", cid, uuid.UUID(parentVersionID))
	}

	// Check if version already exists
	versionKey := clientVersionKey{
		ClientID:  cid,
		VersionID: uuid.UUID(versionID),
	}
	if _, exists := t.storage.versions[versionKey]; exists {
		return fmt.Errorf("client %s already has version %s", cid, uuid.UUID(versionID))
	}

	// Create version
	version := &Version{
		VersionID:       versionID,
		ParentVersionID: parentVersionID,
		HistorySegment:  append([]byte(nil), historySegment...),
	}

	// Update client
	client.LatestVersionID = versionID
	if client.Snapshot != nil {
		client.Snapshot.VersionsSince++
	}

	// Store version and child mapping
	t.storage.versions[versionKey] = version
	t.storage.children[childKey] = uuid.UUID(versionID)

	t.written = true
	return nil
}

// SetSnapshot stores a snapshot
func (t *inMemoryTxn) SetSnapshot(ctx context.Context, snapshot Snapshot, data []byte) error {
	cid := uuid.UUID(t.clientID)
	client, ok := t.storage.clients[cid]
	if !ok {
		return ErrNoSuchClient
	}

	// Update client with snapshot metadata
	snapCopy := snapshot
	client.Snapshot = &snapCopy

	// Store snapshot data
	t.storage.snapshots[cid] = append([]byte(nil), data...)

	t.written = true
	return nil
}

// Commit commits the transaction
func (t *inMemoryTxn) Commit(ctx context.Context) error {
	t.committed = true
	t.storage.mu.Unlock()
	return nil
}

// Rollback rolls back the transaction
func (t *inMemoryTxn) Rollback(ctx context.Context) error {
	if !t.committed {
		// For in-memory storage, we can't actually rollback since we modify in place
		// In a real implementation with proper transaction support, this would undo changes
		// For testing, we panic if uncommitted writes are rolled back
		if t.written {
			panic("uncommitted in-memory storage transaction rolled back with writes")
		}
		t.storage.mu.Unlock()
	}
	return nil
}
