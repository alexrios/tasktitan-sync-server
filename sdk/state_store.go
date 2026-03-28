package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/google/uuid"
)

// StateStore persists sync state across restarts.
type StateStore interface {
	SaveState(state SyncState) error
	LoadState() (SyncState, error)
}

// SyncState holds the persistent sync state.
type SyncState struct {
	LastVersionID   uuid.UUID `json:"last_version_id"`
	SnapshotVersion uuid.UUID `json:"snapshot_version"`
}

// FileStateStore persists sync state to a JSON file.
type FileStateStore struct {
	path string
}

// NewFileStateStore creates a FileStateStore that reads/writes the given path.
func NewFileStateStore(path string) *FileStateStore {
	return &FileStateStore{path: path}
}

// SaveState writes state to the file atomically.
func (s *FileStateStore) SaveState(state SyncState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshaling state: %w", err)
	}

	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return fmt.Errorf("creating state directory: %w", err)
	}

	// Write to temp file then rename for atomicity
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0600); err != nil {
		return fmt.Errorf("writing state file: %w", err)
	}

	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("renaming state file: %w", err)
	}

	return nil
}

// LoadState reads state from the file. Returns zero state if the file doesn't exist.
func (s *FileStateStore) LoadState() (SyncState, error) {
	data, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return SyncState{LastVersionID: uuid.Nil}, nil
	}
	if err != nil {
		return SyncState{}, fmt.Errorf("reading state file: %w", err)
	}

	var state SyncState
	if err := json.Unmarshal(data, &state); err != nil {
		return SyncState{}, fmt.Errorf("unmarshaling state: %w", err)
	}

	return state, nil
}
