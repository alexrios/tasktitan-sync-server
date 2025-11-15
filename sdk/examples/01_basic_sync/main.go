// Basic Synchronization Example
// This example demonstrates the most common use case: syncing data between client and server
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/alexrios/tasktitan-sync-server/sdk"
	"github.com/google/uuid"
)

func main() {
	// Create a new client with a unique ID
	clientID, _ := uuid.NewV7()
	client := sdk.NewClient("http://localhost:8080", clientID)

	// Create a sync manager for high-level operations
	syncManager := sdk.NewSyncManager(client)

	ctx := context.Background()

	// Step 1: Initial sync to get all existing data
	fmt.Println("Performing initial sync...")
	syncResult, err := syncManager.FullSync(ctx)
	if err != nil {
		log.Fatalf("Initial sync failed: %v", err)
	}

	fmt.Printf("✓ Synced %d versions\n", len(syncResult.NewVersions))
	fmt.Printf("✓ Latest version: %s\n", syncResult.LatestVersion)

	// Step 2: Make local changes and push them
	fmt.Println("\nPushing local changes...")
	localChanges := []byte("{'task': 'Buy groceries', 'completed': false}")

	addResult, err := syncManager.PushVersion(ctx, localChanges)
	if err != nil {
		log.Fatalf("Failed to push changes: %v", err)
	}

	fmt.Printf("✓ Pushed version: %s\n", addResult.VersionID)

	// Step 3: Check if snapshot is needed
	if addResult.SnapshotUrgency == sdk.SnapshotUrgencyHigh {
		fmt.Println("\n⚠ Server requests snapshot upload")
		// In a real application, you would serialize your current state here
		snapshot := []byte("{'tasks': [...], 'metadata': {...}}")

		err = syncManager.PushSnapshot(ctx, snapshot)
		if err != nil {
			log.Printf("Warning: Failed to push snapshot: %v", err)
		} else {
			fmt.Println("✓ Snapshot uploaded")
		}
	}

	// Step 4: Pull any new changes from other clients
	fmt.Println("\nChecking for updates from other clients...")
	syncResult, err = syncManager.PullChanges(ctx)
	if err != nil {
		log.Printf("Failed to pull changes: %v", err)
	} else if len(syncResult.NewVersions) > 0 {
		fmt.Printf("✓ Received %d new versions\n", len(syncResult.NewVersions))
		for _, v := range syncResult.NewVersions {
			fmt.Printf("  - Version %s: %d bytes\n", v.VersionID, len(v.HistorySegment))
		}
	} else {
		fmt.Println("✓ Already up to date")
	}
}