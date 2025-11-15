package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/alexrios/tasktitan-sync-server/sdk"
	"github.com/google/uuid"
)

func main() {
	// Get server URL from environment or use default
	serverURL := os.Getenv("SYNC_SERVER_URL")
	if serverURL == "" {
		serverURL = "http://localhost:8080"
	}

	// Generate or get client ID
	clientIDStr := os.Getenv("CLIENT_ID")
	var clientID uuid.UUID
	var err error

	if clientIDStr != "" {
		clientID, err = uuid.Parse(clientIDStr)
		if err != nil {
			log.Fatalf("Invalid CLIENT_ID: %v", err)
		}
	} else {
		// Generate a new client ID using UUIDv7 for chronological ordering
		clientID, err = uuid.NewV7()
		if err != nil {
			log.Fatalf("Failed to generate client ID: %v", err)
		}
		fmt.Printf("Generated new client ID: %s\n", clientID)
	}

	// Create client
	client := sdk.NewClient(serverURL, clientID)

	// Create sync manager for high-level operations
	syncManager := sdk.NewSyncManager(client)

	ctx := context.Background()

	// Example 1: Pull all changes from server
	fmt.Println("\n=== Pulling changes from server ===")
	syncResult, err := syncManager.FullSync(ctx)
	if err != nil {
		log.Printf("Failed to sync: %v", err)
	} else {
		fmt.Printf("Synced %d versions\n", len(syncResult.NewVersions))
		fmt.Printf("Latest version: %s\n", syncResult.LatestVersion)
	}

	// Example 2: Push a new version
	fmt.Println("\n=== Pushing new version ===")
	historySegment := []byte("example history segment data")
	addResult, err := syncManager.PushVersion(ctx, historySegment)
	if err != nil {
		log.Printf("Failed to push version: %v", err)
	} else {
		fmt.Printf("Added version: %s\n", addResult.VersionID)

		// Check if snapshot is needed
		switch addResult.SnapshotUrgency {
		case sdk.SnapshotUrgencyHigh:
			fmt.Println("Snapshot urgently needed!")
		case sdk.SnapshotUrgencyLow:
			fmt.Println("Snapshot would be helpful")
		case sdk.SnapshotUrgencyNone:
			fmt.Println("No snapshot needed")
		}
	}

	// Example 3: Push a snapshot if needed
	if addResult != nil && addResult.SnapshotUrgency != sdk.SnapshotUrgencyNone {
		fmt.Println("\n=== Pushing snapshot ===")
		snapshotData := []byte("example snapshot data")
		err = syncManager.PushSnapshot(ctx, snapshotData)
		if err != nil {
			log.Printf("Failed to push snapshot: %v", err)
		} else {
			fmt.Println("Snapshot uploaded successfully")
		}
	}

	// Example 4: Use low-level client directly for batch operations
	fmt.Println("\n=== Using batch API directly ===")
	versions, err := client.GetVersionsBatch(ctx, sdk.NilVersionID, 10)
	if err != nil {
		log.Printf("Failed to get versions batch: %v", err)
	} else {
		fmt.Printf("Retrieved %d versions in batch\n", len(versions))
		for i, v := range versions {
			fmt.Printf("  Version %d: %s (size: %d bytes)\n", i+1, v.VersionID, len(v.HistorySegment))
		}
	}

	// Example 5: Handle version conflicts
	fmt.Println("\n=== Demonstrating conflict resolution ===")
	// Simulate a conflict by using an old parent version
	oldParent := sdk.NilVersionID
	result, err := client.AddVersion(ctx, oldParent, []byte("conflicting version"))
	if err != nil {
		log.Printf("Failed to add version: %v", err)
	} else {
		switch result.Status {
		case sdk.AddVersionStatusOK:
			fmt.Printf("Version added: %s\n", result.VersionID)
		case sdk.AddVersionStatusExpectedParent:
			fmt.Printf("Conflict detected! Expected parent: %s\n", result.ExpectedParentID)
			fmt.Println("SyncManager would automatically handle this by pulling changes and retrying")
		}
	}

	fmt.Println("\n=== SDK Example Complete ===")
}