package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Storage implements core.Storage using PostgreSQL
type Storage struct {
	pool *pgxpool.Pool
}

// PoolConfig holds connection pool settings for PostgreSQL.
type PoolConfig struct {
	MaxConns        int32 // Maximum concurrent connections (default 20)
	MinConns        int32 // Minimum warm connections (default 2)
	MaxConnLifetime int   // Connection recycle interval in seconds (default 3600)
	MaxConnIdleTime int   // Idle connection timeout in seconds (default 1800)
}

// New creates a new Postgres storage backend
// The database must already exist and have the schema created
func New(ctx context.Context, connectionString string, poolCfg ...PoolConfig) (*Storage, error) {
	config, err := pgxpool.ParseConfig(connectionString)
	if err != nil {
		return nil, fmt.Errorf("failed to parse connection string: %w", err)
	}

	// Apply pool config (use defaults if not provided)
	pc := PoolConfig{
		MaxConns:        20,
		MinConns:        2,
		MaxConnLifetime: 3600,
		MaxConnIdleTime: 1800,
	}
	if len(poolCfg) > 0 {
		pc = poolCfg[0]
	}

	config.MaxConns = pc.MaxConns
	config.MinConns = pc.MinConns
	config.MaxConnLifetime = time.Duration(pc.MaxConnLifetime) * time.Second
	config.MaxConnIdleTime = time.Duration(pc.MaxConnIdleTime) * time.Second

	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("failed to create connection pool: %w", err)
	}

	// Test the connection
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("failed to ping database: %w", err)
	}

	return &Storage{pool: pool}, nil
}

// Close closes the connection pool
func (s *Storage) Close() {
	s.pool.Close()
}

// Ping checks database connectivity.
func (s *Storage) Ping(ctx context.Context) error {
	return s.pool.Ping(ctx)
}

// Txn creates a new transaction for the given client with default isolation (Serializable)
func (s *Storage) Txn(ctx context.Context, clientID core.ClientID) (core.StorageTxn, error) {
	// Default to Serializable for backward compatibility
	return s.TxnWithIsolation(ctx, clientID, core.Serializable)
}

// TxnWithIsolation creates a new transaction with specified isolation level
func (s *Storage) TxnWithIsolation(ctx context.Context, clientID core.ClientID, level core.IsolationLevel) (core.StorageTxn, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire connection: %w", err)
	}

	// Begin transaction
	tx, err := conn.Begin(ctx)
	if err != nil {
		conn.Release()
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}

	// Set appropriate isolation level based on the operation type
	var isolationSQL string
	switch level {
	case core.ReadCommitted:
		isolationSQL = "SET TRANSACTION ISOLATION LEVEL READ COMMITTED"
	case core.RepeatableRead:
		isolationSQL = "SET TRANSACTION ISOLATION LEVEL REPEATABLE READ"
	case core.Serializable:
		isolationSQL = "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE"
	default:
		isolationSQL = "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE"
	}

	if _, err := tx.Exec(ctx, isolationSQL); err != nil {
		tx.Rollback(ctx)
		conn.Release()
		return nil, fmt.Errorf("failed to set isolation level: %w", err)
	}

	return &Txn{
		conn:      conn,
		tx:        tx,
		clientID:  clientID,
		committed: false,
	}, nil
}

// Txn represents a Postgres transaction
type Txn struct {
	conn      *pgxpool.Conn
	tx        pgx.Tx
	clientID  core.ClientID
	committed bool
}

const getClientSQL = `SELECT
				latest_version_id,
				snapshot_timestamp,
				versions_since_snapshot,
				snapshot_version_id
			FROM clients
			WHERE client_id = $1
			LIMIT 1`

// GetClient retrieves the client data
func (t *Txn) GetClient(ctx context.Context) (*core.Client, error) {
	query := getClientSQL

	var latestVersionID uuid.UUID
	var snapshotTimestamp *int64
	var versionsSinceSnapshot *int32
	var snapshotVersionID *uuid.UUID

	err := t.tx.QueryRow(ctx, query, uuid.UUID(t.clientID)).Scan(
		&latestVersionID,
		&snapshotTimestamp,
		&versionsSinceSnapshot,
		&snapshotVersionID,
	)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting client: %w", err)
	}

	client := &core.Client{
		LatestVersionID: core.VersionID(latestVersionID),
	}

	// Parse snapshot if all fields are present
	if snapshotVersionID != nil && snapshotTimestamp != nil && versionsSinceSnapshot != nil {
		client.Snapshot = &core.Snapshot{
			VersionID:     core.VersionID(*snapshotVersionID),
			Timestamp:     time.Unix(*snapshotTimestamp, 0).UTC(),
			VersionsSince: uint32(*versionsSinceSnapshot),
		}
	}

	return client, nil
}

const newClientSQL = `INSERT INTO clients (client_id, latest_version_id, versions_since_snapshot) VALUES ($1, $2, 0)`

// NewClient creates a new client with the given latest version ID
func (t *Txn) NewClient(ctx context.Context, latestVersionID core.VersionID) error {
	query := newClientSQL

	_, err := t.tx.Exec(ctx, query,
		uuid.UUID(t.clientID),
		uuid.UUID(latestVersionID),
	)

	if err != nil {
		return fmt.Errorf("error creating client: %w", err)
	}

	return nil
}

const GetVersionSQL = "SELECT version_id, history_segment FROM versions WHERE version_id = $1 AND client_id = $2"

// GetVersion retrieves a version by its ID
func (t *Txn) GetVersion(ctx context.Context, versionID core.VersionID) (*core.Version, error) {
	query := GetVersionSQL

	var versionIDUUID uuid.UUID
	var historySegment []byte

	err := t.tx.QueryRow(ctx, query,
		uuid.UUID(versionID),
		uuid.UUID(t.clientID),
	).Scan(&versionIDUUID, &historySegment)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting version: %w", err)
	}

	return &core.Version{
		VersionID:      core.VersionID(versionIDUUID),
		HistorySegment: historySegment,
	}, nil
}

const getVersionsAfterSQL = `
		SELECT version_id, history_segment
		FROM versions
		WHERE client_id = $1 AND version_id > $2
		ORDER BY version_id ASC`

// GetVersionsAfter retrieves versions after a given version ID, in chronological order
func (t *Txn) GetVersionsAfter(ctx context.Context, afterVersionID core.VersionID, limit int) ([]*core.Version, error) {
	query := getVersionsAfterSQL

	var args []any
	args = append(args, uuid.UUID(t.clientID), uuid.UUID(afterVersionID))

	if limit > 0 {
		query += " LIMIT $3"
		args = append(args, limit)
	}

	rows, err := t.tx.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("error querying versions: %w", err)
	}
	defer rows.Close()

	var versions []*core.Version
	for rows.Next() {
		var versionID uuid.UUID
		var historySegment []byte

		if err := rows.Scan(&versionID, &historySegment); err != nil {
			return nil, fmt.Errorf("error scanning version: %w", err)
		}

		versions = append(versions, &core.Version{
			VersionID:      core.VersionID(versionID),
			HistorySegment: historySegment,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating versions: %w", err)
	}

	return versions, nil
}

const getSnapshotDataSQL = `SELECT snapshot
		FROM clients
		WHERE client_id = $1 AND snapshot_version_id = $2
		LIMIT 1`

// GetSnapshotData retrieves the snapshot data for a given version ID
func (t *Txn) GetSnapshotData(ctx context.Context, versionID core.VersionID) ([]byte, error) {
	query := getSnapshotDataSQL

	var snapshotData []byte

	err := t.tx.QueryRow(ctx, query,
		uuid.UUID(t.clientID),
		uuid.UUID(versionID),
	).Scan(&snapshotData)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting snapshot: %w", err)
	}

	return snapshotData, nil
}

const addVersionInsertSQL = `INSERT INTO versions (version_id, client_id, history_segment) VALUES ($1, $2, $3)`
const addVersionUpdateSQL = `UPDATE clients
		SET
			latest_version_id = $1,
			versions_since_snapshot = versions_since_snapshot + 1
		WHERE client_id = $2`

// AddVersion adds a new version to the chain
// With UUIDv7, versions are naturally ordered, so parent checking is based on latest version
func (t *Txn) AddVersion(ctx context.Context, versionID core.VersionID, historySegment core.HistorySegment) error {
	insertQuery := addVersionInsertSQL

	_, err := t.tx.Exec(ctx, insertQuery,
		uuid.UUID(versionID),
		uuid.UUID(t.clientID),
		historySegment,
	)
	if err != nil {
		return fmt.Errorf("error inserting version: %w", err)
	}

	// Update the client - set latest_version_id to the new version
	updateQuery := addVersionUpdateSQL

	_, err = t.tx.Exec(ctx, updateQuery,
		uuid.UUID(versionID),
		uuid.UUID(t.clientID),
	)
	if err != nil {
		return fmt.Errorf("error updating client: %w", err)
	}

	return nil
}

const setSnapShotSQL = `UPDATE clients
		SET
			snapshot_version_id = $1,
			versions_since_snapshot = $2,
			snapshot_timestamp = $3,
			snapshot = $4
		WHERE client_id = $5`

// SetSnapshot stores a snapshot
func (t *Txn) SetSnapshot(ctx context.Context, snapshot core.Snapshot, data []byte) error {
	query := setSnapShotSQL

	_, err := t.tx.Exec(ctx, query,
		uuid.UUID(snapshot.VersionID),
		int32(snapshot.VersionsSince),
		snapshot.Timestamp.Unix(),
		data,
		uuid.UUID(t.clientID),
	)

	if err != nil {
		return fmt.Errorf("error setting snapshot: %w", err)
	}

	return nil
}

// Commit commits the transaction
func (t *Txn) Commit(ctx context.Context) error {
	if t.committed {
		return fmt.Errorf("transaction already committed")
	}

	if err := t.tx.Commit(ctx); err != nil {
		t.cleanup()
		return fmt.Errorf("error committing transaction: %w", err)
	}

	t.committed = true
	t.cleanup()
	return nil
}

// Rollback rolls back the transaction
func (t *Txn) Rollback(ctx context.Context) error {
	if t.committed {
		return nil // Already committed, nothing to rollback
	}

	defer t.cleanup()

	// Ignore rollback errors on already-closed transactions
	_ = t.tx.Rollback(ctx)
	return nil
}

// cleanup releases the connection back to the pool
func (t *Txn) cleanup() {
	if t.conn != nil {
		t.conn.Release()
		t.conn = nil
	}
}
