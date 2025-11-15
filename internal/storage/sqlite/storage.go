package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/alexrios/taskchampion-sync-server/internal/core"
	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

// Storage implements core.Storage using SQLite
type Storage struct {
	dbPath string
	mu     sync.Mutex // Serialize all transactions (SQLite requirement)
}

// New creates a new SQLite storage backend
// The database will be stored in a file named taskchampion-sync-server.sqlite3 in the given directory
func New(directory string) (*Storage, error) {
	// Create directory if it doesn't exist
	if err := os.MkdirAll(directory, 0755); err != nil {
		return nil, fmt.Errorf("failed to create directory %s: %w", directory, err)
	}

	dbPath := filepath.Join(directory, "taskchampion-sync-server.sqlite3")

	// Open connection to initialize schema
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}
	defer db.Close()

	// Enable WAL mode for better concurrency
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		return nil, fmt.Errorf("failed to set WAL mode: %w", err)
	}

	// Create tables
	schema := []string{
		`CREATE TABLE IF NOT EXISTS clients (
			client_id TEXT PRIMARY KEY,
			latest_version_id TEXT,
			snapshot_version_id TEXT,
			versions_since_snapshot INTEGER,
			snapshot_timestamp INTEGER,
			snapshot BLOB
		)`,
		`CREATE TABLE IF NOT EXISTS versions (
			version_id TEXT PRIMARY KEY,
			client_id TEXT,
			parent_version_id TEXT,
			history_segment BLOB
		)`,
		`CREATE INDEX IF NOT EXISTS versions_by_parent ON versions (parent_version_id)`,
		`CREATE INDEX IF NOT EXISTS versions_client_version ON versions (client_id, version_id)`,
	}

	for _, query := range schema {
		if _, err := db.Exec(query); err != nil {
			return nil, fmt.Errorf("failed to create schema: %w", err)
		}
	}

	return &Storage{dbPath: dbPath}, nil
}

// Txn creates a new transaction for the given client
func (s *Storage) Txn(ctx context.Context, clientID core.ClientID) (core.StorageTxn, error) {
	// Lock to ensure only one transaction at a time (SQLite IMMEDIATE requirement)
	s.mu.Lock()

	// Open a new connection for this transaction
	db, err := sql.Open("sqlite", s.dbPath)
	if err != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// For SQLite, we need to manually execute BEGIN IMMEDIATE
	// We can't use BeginTx because it doesn't support IMMEDIATE mode
	conn, err := db.Conn(ctx)
	if err != nil {
		db.Close()
		s.mu.Unlock()
		return nil, fmt.Errorf("failed to get connection: %w", err)
	}

	// Execute BEGIN IMMEDIATE to acquire write lock immediately
	if _, err := conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		conn.Close()
		db.Close()
		s.mu.Unlock()
		return nil, fmt.Errorf("failed to begin immediate transaction: %w", err)
	}

	return &Txn{
		db:        db,
		conn:      conn,
		clientID:  clientID,
		unlock:    s.mu.Unlock,
		committed: false,
	}, nil
}

// Txn represents a SQLite transaction
type Txn struct {
	db        *sql.DB
	conn      *sql.Conn
	clientID  core.ClientID
	unlock    func()
	committed bool
}

// uuidToString converts a UUID to string for storage
func uuidToString(u uuid.UUID) string {
	return u.String()
}

// stringToUUID parses a UUID from string storage
func stringToUUID(s string) (uuid.UUID, error) {
	return uuid.Parse(s)
}

// GetClient retrieves the client data
func (t *Txn) GetClient(ctx context.Context) (*core.Client, error) {
	var latestVersionID, snapshotVersionID sql.NullString
	var snapshotTimestamp sql.NullInt64
	var versionsSinceSnapshot sql.NullInt32

	query := `SELECT
				latest_version_id,
				snapshot_timestamp,
				versions_since_snapshot,
				snapshot_version_id
			FROM clients
			WHERE client_id = ?
			LIMIT 1`

	err := t.conn.QueryRowContext(ctx, query, uuidToString(uuid.UUID(t.clientID))).Scan(
		&latestVersionID,
		&snapshotTimestamp,
		&versionsSinceSnapshot,
		&snapshotVersionID,
	)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting client: %w", err)
	}

	client := &core.Client{}

	// Parse latest version ID
	if latestVersionID.Valid {
		vid, err := stringToUUID(latestVersionID.String)
		if err != nil {
			return nil, fmt.Errorf("invalid latest_version_id: %w", err)
		}
		client.LatestVersionID = core.VersionID(vid)
	}

	// Parse snapshot if all fields are present
	if snapshotVersionID.Valid && snapshotTimestamp.Valid && versionsSinceSnapshot.Valid {
		vid, err := stringToUUID(snapshotVersionID.String)
		if err != nil {
			return nil, fmt.Errorf("invalid snapshot_version_id: %w", err)
		}

		client.Snapshot = &core.Snapshot{
			VersionID:     core.VersionID(vid),
			Timestamp:     time.Unix(snapshotTimestamp.Int64, 0).UTC(),
			VersionsSince: uint32(versionsSinceSnapshot.Int32),
		}
	}

	return client, nil
}

// NewClient creates a new client with the given latest version ID
func (t *Txn) NewClient(ctx context.Context, latestVersionID core.VersionID) error {
	query := `INSERT INTO clients (client_id, latest_version_id) VALUES (?, ?)`

	_, err := t.conn.ExecContext(ctx, query,
		uuidToString(uuid.UUID(t.clientID)),
		uuidToString(uuid.UUID(latestVersionID)),
	)

	if err != nil {
		return fmt.Errorf("error creating client: %w", err)
	}

	return nil
}

// GetVersion retrieves a version by its ID
func (t *Txn) GetVersion(ctx context.Context, versionID core.VersionID) (*core.Version, error) {
	return t.getVersionImpl(ctx,
		"SELECT version_id, parent_version_id, history_segment FROM versions WHERE version_id = ? AND client_id = ?",
		versionID,
	)
}

// GetVersionByParent retrieves the child version of the given parent
func (t *Txn) GetVersionByParent(ctx context.Context, parentVersionID core.VersionID) (*core.Version, error) {
	return t.getVersionImpl(ctx,
		"SELECT version_id, parent_version_id, history_segment FROM versions WHERE parent_version_id = ? AND client_id = ?",
		parentVersionID,
	)
}

// getVersionImpl is a helper for version queries
func (t *Txn) getVersionImpl(ctx context.Context, query string, versionIDArg core.VersionID) (*core.Version, error) {
	var versionIDStr, parentVersionIDStr string
	var historySegment []byte

	err := t.conn.QueryRowContext(ctx, query,
		uuidToString(uuid.UUID(versionIDArg)),
		uuidToString(uuid.UUID(t.clientID)),
	).Scan(&versionIDStr, &parentVersionIDStr, &historySegment)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting version: %w", err)
	}

	versionID, err := stringToUUID(versionIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid version_id: %w", err)
	}

	parentVersionID, err := stringToUUID(parentVersionIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid parent_version_id: %w", err)
	}

	return &core.Version{
		VersionID:       core.VersionID(versionID),
		ParentVersionID: core.VersionID(parentVersionID),
		HistorySegment:  historySegment,
	}, nil
}

// GetVersionsAfter retrieves versions after a given version ID, in chronological order
func (t *Txn) GetVersionsAfter(ctx context.Context, afterVersionID core.VersionID, limit int) ([]*core.Version, error) {
	query := `
		SELECT version_id, parent_version_id, history_segment
		FROM versions
		WHERE client_id = ? AND version_id > ?
		ORDER BY version_id ASC`

	var rows *sql.Rows
	var err error

	if limit > 0 {
		query += " LIMIT ?"
		rows, err = t.conn.QueryContext(ctx, query,
			uuidToString(uuid.UUID(t.clientID)),
			uuidToString(uuid.UUID(afterVersionID)),
			limit)
	} else {
		rows, err = t.conn.QueryContext(ctx, query,
			uuidToString(uuid.UUID(t.clientID)),
			uuidToString(uuid.UUID(afterVersionID)))
	}

	if err != nil {
		return nil, fmt.Errorf("error querying versions: %w", err)
	}
	defer rows.Close()

	var versions []*core.Version
	for rows.Next() {
		var versionIDStr, parentVersionIDStr string
		var historySegment []byte

		if err := rows.Scan(&versionIDStr, &parentVersionIDStr, &historySegment); err != nil {
			return nil, fmt.Errorf("error scanning version: %w", err)
		}

		versionID, err := stringToUUID(versionIDStr)
		if err != nil {
			return nil, fmt.Errorf("invalid version_id: %w", err)
		}

		parentVersionID, err := stringToUUID(parentVersionIDStr)
		if err != nil {
			return nil, fmt.Errorf("invalid parent_version_id: %w", err)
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

// GetSnapshotData retrieves the snapshot data for a given version ID
func (t *Txn) GetSnapshotData(ctx context.Context, versionID core.VersionID) ([]byte, error) {
	var snapshotVersionIDStr string
	var snapshotData []byte

	query := `SELECT snapshot, snapshot_version_id FROM clients WHERE client_id = ?`

	err := t.conn.QueryRowContext(ctx, query,
		uuidToString(uuid.UUID(t.clientID)),
	).Scan(&snapshotData, &snapshotVersionIDStr)

	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("error getting snapshot: %w", err)
	}

	// Verify the version ID matches
	snapshotVersionID, err := stringToUUID(snapshotVersionIDStr)
	if err != nil {
		return nil, fmt.Errorf("invalid snapshot_version_id: %w", err)
	}

	if core.VersionID(snapshotVersionID) != versionID {
		return nil, fmt.Errorf("unexpected snapshot_version_id")
	}

	return snapshotData, nil
}

// AddVersion adds a new version to the chain
func (t *Txn) AddVersion(ctx context.Context, versionID, parentVersionID core.VersionID, historySegment core.HistorySegment) error {
	// Insert the version
	insertQuery := `INSERT INTO versions (version_id, client_id, parent_version_id, history_segment) VALUES (?, ?, ?, ?)`

	_, err := t.conn.ExecContext(ctx, insertQuery,
		uuidToString(uuid.UUID(versionID)),
		uuidToString(uuid.UUID(t.clientID)),
		uuidToString(uuid.UUID(parentVersionID)),
		historySegment,
	)
	if err != nil {
		return fmt.Errorf("error inserting version: %w", err)
	}

	// Update the client - CRITICAL: check that latest_version_id matches parent or is nil
	updateQuery := `UPDATE clients
		SET
			latest_version_id = ?,
			versions_since_snapshot = versions_since_snapshot + 1
		WHERE client_id = ? AND (latest_version_id = ? OR latest_version_id = ?)`

	result, err := t.conn.ExecContext(ctx, updateQuery,
		uuidToString(uuid.UUID(versionID)),
		uuidToString(uuid.UUID(t.clientID)),
		uuidToString(uuid.UUID(parentVersionID)),
		uuidToString(uuid.Nil),
	)
	if err != nil {
		return fmt.Errorf("error updating client: %w", err)
	}

	// Check that exactly one row was updated
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("error checking rows affected: %w", err)
	}

	if rowsAffected == 0 {
		return core.ErrVersionMismatch
	}

	return nil
}

// SetSnapshot stores a snapshot
func (t *Txn) SetSnapshot(ctx context.Context, snapshot core.Snapshot, data []byte) error {
	query := `UPDATE clients
		SET
			snapshot_version_id = ?,
			snapshot_timestamp = ?,
			versions_since_snapshot = ?,
			snapshot = ?
		WHERE client_id = ?`

	_, err := t.conn.ExecContext(ctx, query,
		uuidToString(uuid.UUID(snapshot.VersionID)),
		snapshot.Timestamp.Unix(),
		snapshot.VersionsSince,
		data,
		uuidToString(uuid.UUID(t.clientID)),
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

	if _, err := t.conn.ExecContext(ctx, "COMMIT"); err != nil {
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
	_, _ = t.conn.ExecContext(ctx, "ROLLBACK")
	return nil
}

// cleanup closes the database connection and releases the mutex
func (t *Txn) cleanup() {
	if t.conn != nil {
		t.conn.Close()
		t.conn = nil
	}
	if t.db != nil {
		t.db.Close()
		t.db = nil
	}
	if t.unlock != nil {
		t.unlock()
		t.unlock = nil
	}
}
