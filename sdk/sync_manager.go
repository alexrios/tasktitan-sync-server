package sdk

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
)

// DefaultBatchSize is the default number of versions fetched per batch request.
const DefaultBatchSize = 100

// SyncManager provides high-level synchronization operations
type SyncManager struct {
	client          *Client
	retryConfig     RetryConfig
	batchSize       int
	lastVersionID   uuid.UUID
	snapshotVersion uuid.UUID
	stateStore      StateStore
}

// RetryConfig configures retry behavior
type RetryConfig struct {
	MaxRetries     int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
	BackoffFactor  float64
}

// DefaultRetryConfig returns sensible defaults for retry configuration
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxRetries:     3,
		InitialBackoff: 100 * time.Millisecond,
		MaxBackoff:     5 * time.Second,
		BackoffFactor:  2.0,
	}
}

// NewSyncManager creates a new sync manager
func NewSyncManager(client *Client) *SyncManager {
	return &SyncManager{
		client:        client,
		retryConfig:   DefaultRetryConfig(),
		batchSize:     DefaultBatchSize,
		lastVersionID: NilVersionID,
	}
}

// WithRetryConfig sets custom retry configuration
func (sm *SyncManager) WithRetryConfig(config RetryConfig) *SyncManager {
	sm.retryConfig = config
	return sm
}

// WithBatchSize sets the number of versions fetched per batch request.
func (sm *SyncManager) WithBatchSize(size int) *SyncManager {
	if size > 0 {
		sm.batchSize = size
	}
	return sm
}

// WithStateStore sets a persistent state store.
// Call LoadState after setting the store to restore previous sync position.
func (sm *SyncManager) WithStateStore(store StateStore) *SyncManager {
	sm.stateStore = store
	return sm
}

// LoadState restores sync state from the configured state store.
// Returns nil if no state store is configured.
func (sm *SyncManager) LoadState() error {
	if sm.stateStore == nil {
		return nil
	}

	state, err := sm.stateStore.LoadState()
	if err != nil {
		return fmt.Errorf("loading sync state: %w", err)
	}

	sm.lastVersionID = state.LastVersionID
	sm.snapshotVersion = state.SnapshotVersion
	return nil
}

// saveState persists the current sync state if a state store is configured.
func (sm *SyncManager) saveState() error {
	if sm.stateStore == nil {
		return nil
	}

	return sm.stateStore.SaveState(SyncState{
		LastVersionID:   sm.lastVersionID,
		SnapshotVersion: sm.snapshotVersion,
	})
}

// SetLastVersion sets the last known version ID
func (sm *SyncManager) SetLastVersion(versionID uuid.UUID) {
	sm.lastVersionID = versionID
}

// GetLastVersion returns the last known version ID
func (sm *SyncManager) GetLastVersion() uuid.UUID {
	return sm.lastVersionID
}

// SyncResult represents the result of a synchronization operation
type SyncResult struct {
	NewVersions    []*Version
	LatestVersion  uuid.UUID
	SnapshotNeeded SnapshotUrgency
}

// PullChanges retrieves all new versions since the last known version
func (sm *SyncManager) PullChanges(ctx context.Context) (*SyncResult, error) {
	result := &SyncResult{
		NewVersions:    make([]*Version, 0),
		LatestVersion:  sm.lastVersionID,
		SnapshotNeeded: SnapshotUrgencyNone,
	}

	// Use batch API for efficient retrieval
	for {
		versions, err := retryOperation(ctx, sm.retryConfig, func(ctx context.Context) ([]*Version, error) {
			return sm.client.GetVersionsBatch(ctx, result.LatestVersion, sm.batchSize)
		}, sm.calculateBackoff)
		if err != nil {
			return nil, fmt.Errorf("fetching versions: %w", err)
		}

		if len(versions) == 0 {
			break // No more versions
		}

		result.NewVersions = append(result.NewVersions, versions...)
		result.LatestVersion = versions[len(versions)-1].VersionID

		// If we got less than batchSize, we've reached the end
		if len(versions) < sm.batchSize {
			break
		}
	}

	// Update our last known version
	sm.lastVersionID = result.LatestVersion

	if err := sm.saveState(); err != nil {
		return nil, fmt.Errorf("saving sync state: %w", err)
	}

	return result, nil
}

// PushVersion adds a new version to the server
func (sm *SyncManager) PushVersion(ctx context.Context, historySegment []byte) (*AddVersionResult, error) {
	var lastErr error
	retries := 0

	for retries <= sm.retryConfig.MaxRetries {
		result, err := sm.client.AddVersion(ctx, sm.lastVersionID, historySegment)
		if err != nil {
			lastErr = err
			if retries < sm.retryConfig.MaxRetries {
				backoff := sm.calculateBackoff(retries)
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(backoff):
					retries++
					continue
				}
			}
			break
		}

		switch result.Status {
		case AddVersionStatusOK:
			// Success - update our last known version
			sm.lastVersionID = result.VersionID
			if err := sm.saveState(); err != nil {
				return nil, fmt.Errorf("saving sync state: %w", err)
			}
			return result, nil

		case AddVersionStatusExpectedParent:
			// Version conflict - need to sync first
			if retries < sm.retryConfig.MaxRetries {
				// Pull changes and retry
				syncResult, err := sm.PullChanges(ctx)
				if err != nil {
					return nil, fmt.Errorf("syncing after conflict: %w", err)
				}

				// Update to the expected parent
				if result.ExpectedParentID != uuid.Nil {
					sm.lastVersionID = result.ExpectedParentID
				} else if len(syncResult.NewVersions) > 0 {
					sm.lastVersionID = syncResult.LatestVersion
				}

				retries++
				continue
			}
			return result, nil
		}
	}

	if lastErr != nil {
		return nil, fmt.Errorf("after %d retries: %w", retries, lastErr)
	}
	return nil, errors.New("max retries exceeded")
}

// PushSnapshot uploads a snapshot for the current version
func (sm *SyncManager) PushSnapshot(ctx context.Context, snapshotData []byte) error {
	if sm.lastVersionID == uuid.Nil {
		return errors.New("no version to snapshot")
	}

	err := sm.retryOperationNoResult(ctx, func(ctx context.Context) error {
		return sm.client.AddSnapshot(ctx, sm.lastVersionID, snapshotData)
	})
	if err != nil {
		return fmt.Errorf("pushing snapshot: %w", err)
	}

	sm.snapshotVersion = sm.lastVersionID

	if err := sm.saveState(); err != nil {
		return fmt.Errorf("saving sync state: %w", err)
	}

	return nil
}

// PullSnapshot retrieves the latest snapshot from the server
func (sm *SyncManager) PullSnapshot(ctx context.Context) (*Snapshot, error) {
	snapshot, err := retryOperation(ctx, sm.retryConfig, func(ctx context.Context) (*Snapshot, error) {
		return sm.client.GetSnapshot(ctx)
	}, sm.calculateBackoff)
	if err != nil {
		return nil, fmt.Errorf("pulling snapshot: %w", err)
	}

	if snapshot != nil {
		sm.snapshotVersion = snapshot.VersionID
		// If snapshot is newer than our last version, update it
		if bytes.Compare(snapshot.VersionID[:], sm.lastVersionID[:]) > 0 {
			sm.lastVersionID = snapshot.VersionID
		}

		if err := sm.saveState(); err != nil {
			return nil, fmt.Errorf("saving sync state: %w", err)
		}
	}

	return snapshot, nil
}

// FullSync performs a complete synchronization
func (sm *SyncManager) FullSync(ctx context.Context) (*SyncResult, error) {
	// First try to get a snapshot
	snapshot, err := sm.PullSnapshot(ctx)
	if err != nil {
		return nil, fmt.Errorf("pulling snapshot: %w", err)
	}

	// If we have a snapshot, use it as our starting point
	if snapshot != nil {
		sm.lastVersionID = snapshot.VersionID
	}

	// Then pull all changes since the snapshot
	return sm.PullChanges(ctx)
}

// retryOperation performs an operation with retry logic
func retryOperation[T any](ctx context.Context, config RetryConfig, op func(context.Context) (T, error), calculateBackoff func(int) time.Duration) (T, error) {
	var zero T
	var lastErr error

	for retry := 0; retry <= config.MaxRetries; retry++ {
		result, err := op(ctx)
		if err == nil {
			return result, nil
		}

		lastErr = err
		if retry < config.MaxRetries {
			backoff := calculateBackoff(retry)
			select {
			case <-ctx.Done():
				return zero, ctx.Err()
			case <-time.After(backoff):
				continue
			}
		}
	}

	return zero, fmt.Errorf("after %d retries: %w", config.MaxRetries, lastErr)
}

// retryOperationNoResult performs an operation with retry logic (no return value)
func (sm *SyncManager) retryOperationNoResult(ctx context.Context, op func(context.Context) error) error {
	var lastErr error

	for retry := 0; retry <= sm.retryConfig.MaxRetries; retry++ {
		err := op(ctx)
		if err == nil {
			return nil
		}

		lastErr = err
		if retry < sm.retryConfig.MaxRetries {
			backoff := sm.calculateBackoff(retry)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(backoff):
				continue
			}
		}
	}

	return fmt.Errorf("after %d retries: %w", sm.retryConfig.MaxRetries, lastErr)
}

// calculateBackoff calculates the backoff duration for a retry attempt
func (sm *SyncManager) calculateBackoff(retry int) time.Duration {
	backoff := float64(sm.retryConfig.InitialBackoff)
	for range retry {
		backoff *= sm.retryConfig.BackoffFactor
	}

	if time.Duration(backoff) > sm.retryConfig.MaxBackoff {
		return sm.retryConfig.MaxBackoff
	}
	return time.Duration(backoff)
}