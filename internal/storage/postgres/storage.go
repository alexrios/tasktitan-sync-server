package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alexrios/taskchampion-sync-server/internal/core"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Storage implements core.Storage using PostgreSQL
type Storage struct {
	pool *pgxpool.Pool
}

// New creates a new Postgres storage backend
// The database must already exist and have the schema created
func New(ctx context.Context, connectionString string) (*Storage, error) {
	config, err := pgxpool.ParseConfig(connectionString)
	if err != nil {
		return nil, fmt.Errorf("failed to parse connection string: %w", err)
	}

	// Configure connection pool
	config.MaxConns = 20                      // Max concurrent connections
	config.MinConns = 2                       // Keep warm connections
	config.MaxConnLifetime = 1 * time.Hour    // Recycle connections
	config.MaxConnIdleTime = 30 * time.Minute // Close idle connections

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

// Txn creates a new transaction for the given client
func (s *Storage) Txn(ctx context.Context, clientID core.ClientID) (core.StorageTxn, error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to acquire connection: %w", err)
	}

	// Begin transaction with SERIALIZABLE isolation level
	tx, err := conn.Begin(ctx)
	if err != nil {
		conn.Release()
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}

	// Set SERIALIZABLE isolation level
	if _, err := tx.Exec(ctx, "SET TRANSACTION ISOLATION LEVEL SERIALIZABLE"); err != nil {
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

// GetClient retrieves the client data
func (t *Txn) GetClient(ctx context.Context) (*core.Client, error) {
	query := `SELECT
				latest_version_id,
				snapshot_timestamp,
				versions_since_snapshot,
				snapshot_version_id
			FROM clients
			WHERE client_id = $1
			LIMIT 1`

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

// NewClient creates a new client with the given latest version ID
func (t *Txn) NewClient(ctx context.Context, latestVersionID core.VersionID) error {
	query := `INSERT INTO clients (client_id, latest_version_id) VALUES ($1, $2)`

	_, err := t.tx.Exec(ctx, query,
		uuid.UUID(t.clientID),
		uuid.UUID(latestVersionID),
	)

	if err != nil {
		return fmt.Errorf("error creating client: %w", err)
	}

	return nil
}

// GetVersion retrieves a version by its ID
func (t *Txn) GetVersion(ctx context.Context, versionID core.VersionID) (*core.Version, error) {
	return t.getVersionImpl(ctx,
		"SELECT version_id, parent_version_id, history_segment FROM versions WHERE version_id = $1 AND client_id = $2",
		versionID,
	)
}

// GetVersionByParent retrieves the child version of the given parent
func (t *Txn) GetVersionByParent(ctx context.Context, parentVersionID core.VersionID) (*core.Version, error) {
	return t.getVersionImpl(ctx,
		"SELECT version_id, parent_version_id, history_segment FROM versions WHERE parent_version_id = $1 AND client_id = $2",
		parentVersionID,
	)
}

// GetVersionsAfter retrieves versions after a given version ID, in chronological order
func (t *Txn) GetVersionsAfter(ctx context.Context, afterVersionID core.VersionID, limit int) ([]*core.Version, error) {
	query := `
		SELECT version_id, parent_version_id, history_segment
		FROM versions
		WHERE client_id = $1 AND version_id > $2
		ORDER BY version_id ASC`

	var args []interface{}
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
		var versionID, parentVersionID uuid.UUID
		var historySegment []byte

		if err := rows.Scan(&versionID, &parentVersionID, &historySegment); err != nil {
			return nil, fmt.Errorf("error scanning version: %w", err)
		}

		versions = append(versions, &core.Version{
			VersionID:       core.VersionID(versionID),
			ParentVersionID: core.VersionID(parentVersionID),
			HistorySegment:  historySegment,
		})
	}

	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("error iterating versions: %w", err)
	}

	return versions, nil
}

// getVersionImpl is a helper for version queries
func (t *Txn) getVersionImpl(ctx context.Context, query string, versionIDArg core.VersionID) (*core.Version, error) {
	var versionID, parentVersionID uuid.UUID
	var historySegment []byte

	err := t.tx.QueryRow(ctx, query,
		uuid.UUID(versionIDArg),
		uuid.UUID(t.clientID),
	).Scan(&versionID, &parentVersionID, &historySegment)

	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting version: %w", err)
	}

	return &core.Version{
		VersionID:       core.VersionID(versionID),
		ParentVersionID: core.VersionID(parentVersionID),
		HistorySegment:  historySegment,
	}, nil
}

// GetSnapshotData retrieves the snapshot data for a given version ID
func (t *Txn) GetSnapshotData(ctx context.Context, versionID core.VersionID) ([]byte, error) {
	query := `SELECT snapshot
		FROM clients
		WHERE client_id = $1 AND snapshot_version_id = $2
		LIMIT 1`

	var snapshotData []byte

	err := t.tx.QueryRow(ctx, query,
		uuid.UUID(t.clientID),
		uuid.UUID(versionID),
	).Scan(&snapshotData)

	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting snapshot: %w", err)
	}

	return snapshotData, nil
}

// AddVersion adds a new version to the chain
func (t *Txn) AddVersion(ctx context.Context, versionID, parentVersionID core.VersionID, historySegment core.HistorySegment) error {
	// Insert the version
	insertQuery := `INSERT INTO versions (version_id, client_id, parent_version_id, history_segment) VALUES ($1, $2, $3, $4)`

	_, err := t.tx.Exec(ctx, insertQuery,
		uuid.UUID(versionID),
		uuid.UUID(t.clientID),
		uuid.UUID(parentVersionID),
		historySegment,
	)
	if err != nil {
		return fmt.Errorf("error inserting version: %w", err)
	}

	// Update the client - CRITICAL: check that latest_version_id matches parent or is nil
	updateQuery := `UPDATE clients
		SET
			latest_version_id = $1,
			versions_since_snapshot = versions_since_snapshot + 1
		WHERE client_id = $2 AND (latest_version_id = $3 OR latest_version_id = $4)`

	result, err := t.tx.Exec(ctx, updateQuery,
		uuid.UUID(versionID),
		uuid.UUID(t.clientID),
		uuid.UUID(parentVersionID),
		uuid.Nil,
	)
	if err != nil {
		return fmt.Errorf("error updating client: %w", err)
	}

	// Check that exactly one row was updated
	if result.RowsAffected() == 0 {
		return core.ErrVersionMismatch
	}

	return nil
}

// SetSnapshot stores a snapshot
func (t *Txn) SetSnapshot(ctx context.Context, snapshot core.Snapshot, data []byte) error {
	query := `UPDATE clients
		SET
			snapshot_version_id = $1,
			versions_since_snapshot = $2,
			snapshot_timestamp = $3,
			snapshot = $4
		WHERE client_id = $5`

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

	defer t.cleanup()

	if err := t.tx.Commit(ctx); err != nil {
		return fmt.Errorf("error committing transaction: %w", err)
	}

	t.committed = true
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
