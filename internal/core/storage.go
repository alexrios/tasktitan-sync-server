package core

import "context"

// IsolationLevel defines the transaction isolation level
type IsolationLevel int

const (
	// ReadCommitted allows dirty reads between transactions
	ReadCommitted IsolationLevel = iota
	// RepeatableRead ensures consistent reads within a transaction
	RepeatableRead
	// Serializable provides the strongest isolation guarantees
	Serializable
)

// Storage defines the interface for persistent storage backends
type Storage interface {
	// Txn creates a new transaction for the given client
	Txn(ctx context.Context, clientID ClientID) (StorageTxn, error)

	// TxnWithIsolation creates a new transaction with specified isolation level
	// This allows optimizing read-heavy operations with lower isolation levels
	TxnWithIsolation(ctx context.Context, clientID ClientID, level IsolationLevel) (StorageTxn, error)
}

// HealthChecker is an optional interface that storage backends can implement
// to support health check probes.
type HealthChecker interface {
	Ping(ctx context.Context) error
}

// StorageTxn defines the interface for a storage transaction
// All operations are performed within the context of a single client
type StorageTxn interface {
	// GetClient retrieves the client data
	// Returns nil if the client doesn't exist
	GetClient(ctx context.Context) (*Client, error)

	// NewClient creates a new client with the given latest version ID
	NewClient(ctx context.Context, latestVersionID VersionID) error

	// GetVersion retrieves a version by its ID
	// Returns nil if the version doesn't exist
	GetVersion(ctx context.Context, versionID VersionID) (*Version, error)

	// GetVersionsAfter retrieves versions after a given version ID, in chronological order
	// This leverages UUIDv7's natural ordering for efficient range queries
	// Returns up to 'limit' versions. Use limit=0 for no limit.
	// Returns empty slice if no versions exist after the given ID
	GetVersionsAfter(ctx context.Context, afterVersionID VersionID, limit int) ([]*Version, error)

	// GetSnapshotData retrieves the snapshot data for a given version ID
	// Returns nil if no snapshot exists for that version
	GetSnapshotData(ctx context.Context, versionID VersionID) ([]byte, error)

	// AddVersion adds a new version to the chain
	// With UUIDv7, versions are naturally ordered, so parent checking is based on latest version
	AddVersion(ctx context.Context, versionID VersionID, historySegment HistorySegment) error

	// SetSnapshot stores a snapshot
	SetSnapshot(ctx context.Context, snapshot Snapshot, data []byte) error

	// Commit commits the transaction
	Commit(ctx context.Context) error

	// Rollback rolls back the transaction
	// Should be safe to call multiple times (idempotent)
	Rollback(ctx context.Context) error
}
