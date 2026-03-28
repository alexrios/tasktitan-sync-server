package sdk

import (
	"path/filepath"
	"testing"

	"github.com/google/uuid"
)

func TestFileStateStore_SaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sync_state.json")
	store := NewFileStateStore(path)

	versionID := uuid.New()
	snapshotID := uuid.New()

	err := store.SaveState(SyncState{
		LastVersionID:   versionID,
		SnapshotVersion: snapshotID,
	})
	if err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	state, err := store.LoadState()
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}

	if state.LastVersionID != versionID {
		t.Errorf("expected LastVersionID %s, got %s", versionID, state.LastVersionID)
	}
	if state.SnapshotVersion != snapshotID {
		t.Errorf("expected SnapshotVersion %s, got %s", snapshotID, state.SnapshotVersion)
	}
}

func TestFileStateStore_LoadNonExistent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does_not_exist.json")
	store := NewFileStateStore(path)

	state, err := store.LoadState()
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}

	if state.LastVersionID != uuid.Nil {
		t.Errorf("expected nil version ID, got %s", state.LastVersionID)
	}
}

func TestFileStateStore_CreatesDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "dir")
	path := filepath.Join(dir, "state.json")
	store := NewFileStateStore(path)

	err := store.SaveState(SyncState{LastVersionID: uuid.New()})
	if err != nil {
		t.Fatalf("SaveState: %v", err)
	}

	state, err := store.LoadState()
	if err != nil {
		t.Fatalf("LoadState: %v", err)
	}

	if state.LastVersionID == uuid.Nil {
		t.Error("expected non-nil version ID after save/load")
	}
}

func TestSyncManager_WithStateStore(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	store := NewFileStateStore(path)

	versionID := uuid.New()

	// Save state via first manager
	sm1 := NewSyncManager(nil).WithStateStore(store)
	sm1.lastVersionID = versionID
	if err := sm1.saveState(); err != nil {
		t.Fatalf("saveState: %v", err)
	}

	// Load state via second manager
	sm2 := NewSyncManager(nil).WithStateStore(store)
	if err := sm2.LoadState(); err != nil {
		t.Fatalf("LoadState: %v", err)
	}

	if sm2.lastVersionID != versionID {
		t.Errorf("expected lastVersionID %s, got %s", versionID, sm2.lastVersionID)
	}
}
