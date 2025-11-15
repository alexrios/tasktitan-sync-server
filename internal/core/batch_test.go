package core

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetVersionsBatch(t *testing.T) {
	ctx := context.Background()

	t.Run("retrieve multiple versions in batch", func(t *testing.T) {
		storage, clientID := setup(t)
		server := NewServer(DefaultServerConfig(), storage)

		// Create client
		err := server.CreateClient(ctx, clientID)
		require.NoError(t, err)

		// Add 10 versions
		var versionIDs []VersionID
		parentID := VersionID(uuid.Nil)

		for i := 0; i < 10; i++ {
			result, _, err := server.AddVersion(ctx, clientID, parentID, []byte{byte(i)})
			require.NoError(t, err)
			require.Equal(t, AddVersionOk, result.Status)

			versionIDs = append(versionIDs, result.VersionID)
			parentID = result.VersionID

			// Small delay to ensure UUIDv7 ordering
			time.Sleep(2 * time.Millisecond)
		}

		// Test retrieving all versions after nil
		versions, err := server.GetVersionsBatch(ctx, clientID, VersionID(uuid.Nil), 0)
		require.NoError(t, err)
		assert.Len(t, versions, 10)

		// Verify chronological order
		for i := 0; i < len(versions)-1; i++ {
			assert.True(t, uuid.UUID(versions[i].VersionID).String() < uuid.UUID(versions[i+1].VersionID).String(),
				"versions should be in chronological order")
		}

		// Verify content
		for i, v := range versions {
			assert.Equal(t, HistorySegment([]byte{byte(i)}), v.HistorySegment)
		}
	})

	t.Run("retrieve with limit", func(t *testing.T) {
		storage, clientID := setup(t)
		server := NewServer(DefaultServerConfig(), storage)

		// Create client
		err := server.CreateClient(ctx, clientID)
		require.NoError(t, err)

		// Add 10 versions
		parentID := VersionID(uuid.Nil)
		for i := 0; i < 10; i++ {
			result, _, err := server.AddVersion(ctx, clientID, parentID, []byte{byte(i)})
			require.NoError(t, err)
			parentID = result.VersionID
			time.Sleep(2 * time.Millisecond)
		}

		// Test with limit of 5
		versions, err := server.GetVersionsBatch(ctx, clientID, VersionID(uuid.Nil), 5)
		require.NoError(t, err)
		assert.Len(t, versions, 5)

		// Should get the first 5 versions
		for i, v := range versions {
			assert.Equal(t, HistorySegment([]byte{byte(i)}), v.HistorySegment)
		}
	})

	t.Run("retrieve after specific version", func(t *testing.T) {
		storage, clientID := setup(t)
		server := NewServer(DefaultServerConfig(), storage)

		// Create client
		err := server.CreateClient(ctx, clientID)
		require.NoError(t, err)

		// Add 10 versions
		var versionIDs []VersionID
		parentID := VersionID(uuid.Nil)

		for i := 0; i < 10; i++ {
			result, _, err := server.AddVersion(ctx, clientID, parentID, []byte{byte(i)})
			require.NoError(t, err)
			versionIDs = append(versionIDs, result.VersionID)
			parentID = result.VersionID
			time.Sleep(2 * time.Millisecond)
		}

		// Get versions after the 5th version
		versions, err := server.GetVersionsBatch(ctx, clientID, versionIDs[4], 0)
		require.NoError(t, err)
		assert.Len(t, versions, 5) // Should get versions 5-9

		// Verify we got the right versions
		for i, v := range versions {
			assert.Equal(t, HistorySegment([]byte{byte(i + 5)}), v.HistorySegment)
			assert.Equal(t, versionIDs[i+5], v.VersionID)
		}
	})

	t.Run("empty result when no versions after given ID", func(t *testing.T) {
		storage, clientID := setup(t)
		server := NewServer(DefaultServerConfig(), storage)

		// Create client
		err := server.CreateClient(ctx, clientID)
		require.NoError(t, err)

		// Add one version
		result, _, err := server.AddVersion(ctx, clientID, VersionID(uuid.Nil), []byte{1})
		require.NoError(t, err)

		// Try to get versions after the last version
		versions, err := server.GetVersionsBatch(ctx, clientID, result.VersionID, 0)
		require.NoError(t, err)
		assert.Len(t, versions, 0)
	})

	t.Run("client does not exist", func(t *testing.T) {
		storage, clientID := setup(t)
		server := NewServer(DefaultServerConfig(), storage)

		// Try to get versions for non-existent client
		_, err := server.GetVersionsBatch(ctx, clientID, VersionID(uuid.Nil), 0)
		assert.ErrorIs(t, err, ErrNoSuchClient)
	})

	t.Run("pagination with multiple calls", func(t *testing.T) {
		storage, clientID := setup(t)
		server := NewServer(DefaultServerConfig(), storage)

		// Create client
		err := server.CreateClient(ctx, clientID)
		require.NoError(t, err)

		// Add 15 versions
		var versionIDs []VersionID
		parentID := VersionID(uuid.Nil)

		for i := 0; i < 15; i++ {
			result, _, err := server.AddVersion(ctx, clientID, parentID, []byte{byte(i)})
			require.NoError(t, err)
			versionIDs = append(versionIDs, result.VersionID)
			parentID = result.VersionID
			time.Sleep(2 * time.Millisecond)
		}

		// First page
		page1, err := server.GetVersionsBatch(ctx, clientID, VersionID(uuid.Nil), 5)
		require.NoError(t, err)
		assert.Len(t, page1, 5)

		// Second page (continuing from last version of page 1)
		page2, err := server.GetVersionsBatch(ctx, clientID, page1[4].VersionID, 5)
		require.NoError(t, err)
		assert.Len(t, page2, 5)

		// Third page
		page3, err := server.GetVersionsBatch(ctx, clientID, page2[4].VersionID, 5)
		require.NoError(t, err)
		assert.Len(t, page3, 5)

		// Verify no overlap and complete coverage
		allVersions := append(append(page1, page2...), page3...)
		for i, v := range allVersions {
			assert.Equal(t, versionIDs[i], v.VersionID)
			assert.Equal(t, HistorySegment([]byte{byte(i)}), v.HistorySegment)
		}
	})
}

// TestGetVersionsAfterStorageImplementations tests all storage implementations
func TestGetVersionsAfterStorageImplementations(t *testing.T) {
	ctx := context.Background()

	// Test with in-memory storage
	t.Run("InMemory", func(t *testing.T) {
		storage := NewInMemoryStorage()
		testGetVersionsAfterImplementation(t, ctx, storage)
	})
}

func testGetVersionsAfterImplementation(t *testing.T, ctx context.Context, storage Storage) {
	id, err := uuid.NewV7()
	require.NoError(t, err)
	clientID := ClientID(id)

	// Create transaction
	txn, err := storage.Txn(ctx, clientID)
	require.NoError(t, err)
	defer txn.Rollback(ctx)

	// Create client
	err = txn.NewClient(ctx, VersionID(uuid.Nil))
	require.NoError(t, err)

	// Add versions
	var versionIDs []VersionID
	parentID := VersionID(uuid.Nil)

	for i := 0; i < 5; i++ {
		versionID := VersionID(newUUIDV7(t))
		versionIDs = append(versionIDs, versionID)

		err = txn.AddVersion(ctx, versionID, parentID, []byte{byte(i)})
		require.NoError(t, err)

		parentID = versionID
		time.Sleep(2 * time.Millisecond) // Ensure different timestamps
	}

	// Test GetVersionsAfter
	versions, err := txn.GetVersionsAfter(ctx, VersionID(uuid.Nil), 0)
	require.NoError(t, err)
	assert.Len(t, versions, 5)

	// Test with limit
	versions, err = txn.GetVersionsAfter(ctx, VersionID(uuid.Nil), 3)
	require.NoError(t, err)
	assert.Len(t, versions, 3)

	// Test after specific version
	versions, err = txn.GetVersionsAfter(ctx, versionIDs[2], 0)
	require.NoError(t, err)
	assert.Len(t, versions, 2)

	err = txn.Commit(ctx)
	require.NoError(t, err)
}

// Benchmark batch retrieval vs sequential retrieval
func BenchmarkGetVersionsBatch(b *testing.B) {
	ctx := context.Background()
	storage := NewInMemoryStorage()
	server := NewServer(DefaultServerConfig(), storage)

	// Create a UUID v7 for benchmark
	id, err := uuid.NewV7()
	if err != nil {
		b.Fatal(err)
	}
	clientID := ClientID(id)

	// Create client and add 100 versions
	server.CreateClient(ctx, clientID)
	parentID := VersionID(uuid.Nil)
	var versionIDs []VersionID

	for i := 0; i < 100; i++ {
		result, _, _ := server.AddVersion(ctx, clientID, parentID, []byte{byte(i)})
		versionIDs = append(versionIDs, result.VersionID)
		parentID = result.VersionID
	}

	b.ResetTimer()

	b.Run("Batch", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			versions, err := server.GetVersionsBatch(ctx, clientID, VersionID(uuid.Nil), 100)
			if err != nil {
				b.Fatal(err)
			}
			if len(versions) != 100 {
				b.Fatalf("expected 100 versions, got %d", len(versions))
			}
		}
	})

	b.Run("Sequential", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			var versions []*Version
			parentID := VersionID(uuid.Nil)

			for j := 0; j < 100; j++ {
				result, err := server.GetChildVersion(ctx, clientID, parentID)
				if err != nil {
					b.Fatal(err)
				}
				if result.Status != GetVersionSuccess {
					b.Fatal("version not found")
				}

				versions = append(versions, &Version{
					VersionID:       result.VersionID,
					ParentVersionID: result.ParentVersionID,
					HistorySegment:  result.HistorySegment,
				})
				parentID = result.VersionID
			}

			if len(versions) != 100 {
				b.Fatalf("expected 100 versions, got %d", len(versions))
			}
		}
	})
}