// Conflict Resolution Example
// Demonstrates how the SDK handles version conflicts when multiple clients modify data
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/alexrios/tasktitan-sync-server/sdk"
	"github.com/google/uuid"
)

func main() {
	serverURL := "http://localhost:8080"
	ctx := context.Background()

	// Simulate two clients working with the same data
	fmt.Println("=== Simulating Multi-Client Conflict Resolution ===")

	// Client A
	clientA_ID, _ := uuid.NewV7()
	clientA := sdk.NewClient(serverURL, clientA_ID)
	syncManagerA := sdk.NewSyncManager(clientA)

	// Client B
	clientB_ID, _ := uuid.NewV7()
	clientB := sdk.NewClient(serverURL, clientB_ID)
	syncManagerB := sdk.NewSyncManager(clientB)

	// Both clients sync to get the same starting point
	fmt.Println("Step 1: Both clients sync to same starting point")
	syncManagerA.FullSync(ctx)
	syncManagerB.FullSync(ctx)
	fmt.Println("✓ Both clients synchronized")

	// Client A makes a change
	fmt.Println("Step 2: Client A makes a change")
	changeA := []byte("{'action': 'add_task', 'task': 'Meeting at 3pm'}")
	resultA, err := syncManagerA.PushVersion(ctx, changeA)
	if err != nil {
		log.Fatalf("Client A failed to push: %v", err)
	}
	fmt.Printf("✓ Client A pushed version: %s\n\n", resultA.VersionID)

	// Client B makes a change WITHOUT syncing first (creates conflict)
	fmt.Println("Step 3: Client B makes change without syncing (creates conflict)")
	changeB := []byte("{'action': 'add_task', 'task': 'Call dentist'}")

	// First attempt will fail with conflict
	fmt.Println("  First attempt...")
	resultB, err := syncManagerB.PushVersion(ctx, changeB)

	// The SyncManager automatically handles the conflict by:
	// 1. Detecting the conflict
	// 2. Pulling the latest changes
	// 3. Retrying the push
	if err != nil {
		fmt.Printf("✗ Error (handled automatically): %v\n", err)
	} else {
		fmt.Printf("✓ Client B pushed version: %s\n", resultB.VersionID)
		fmt.Println("  (Conflict was automatically resolved by SyncManager)")
	}

	// Demonstrate manual conflict handling with low-level client
	fmt.Println("\n=== Manual Conflict Handling (Low-Level) ===\n")

	// Get current state
	syncManagerA.PullChanges(ctx)
	lastVersion := syncManagerA.GetLastVersion()

	// Client A pushes another change
	changeA2 := []byte("{'action': 'complete_task', 'id': 1}")
	syncManagerA.PushVersion(ctx, changeA2)
	fmt.Println("✓ Client A pushed another change")

	// Client B tries to push with old parent (manual API)
	fmt.Println("\nClient B attempts push with outdated parent version:")
	changeBManual := []byte("{'action': 'add_task', 'task': 'Buy milk'}")
	result, err := clientB.AddVersion(ctx, lastVersion, changeBManual)

	if err != nil {
		log.Printf("Error: %v", err)
	} else {
		switch result.Status {
		case sdk.AddVersionStatusExpectedParent:
			fmt.Printf("✗ Conflict detected!\n")
			fmt.Printf("  Current version: %s\n", lastVersion)
			fmt.Printf("  Expected parent: %s\n", result.ExpectedParentID)

			// Resolution: Pull changes and retry
			fmt.Println("\nResolving conflict:")
			fmt.Println("  1. Pulling latest changes...")

			versions, _ := clientB.GetVersionsBatch(ctx, lastVersion, 10)
			fmt.Printf("  2. Found %d new versions\n", len(versions))

			if len(versions) > 0 {
				newParent := versions[len(versions)-1].VersionID
				fmt.Printf("  3. Retrying with correct parent: %s\n", newParent)

				retryResult, err := clientB.AddVersion(ctx, newParent, changeBManual)
				if err != nil {
					log.Printf("Retry failed: %v", err)
				} else if retryResult.Status == sdk.AddVersionStatusOK {
					fmt.Printf("✓ Successfully pushed after conflict resolution: %s\n", retryResult.VersionID)
				}
			}

		case sdk.AddVersionStatusOK:
			fmt.Printf("✓ Version added: %s\n", result.VersionID)
		}
	}

	// Show final state
	fmt.Println("\n=== Final State ===")
	allVersions, _ := clientA.GetVersionsBatch(ctx, sdk.NilVersionID, 100)
	fmt.Printf("Total versions in system: %d\n", len(allVersions))

	for i, v := range allVersions {
		timestamp := v.VersionID.Time()
		fmt.Printf("  %d. Version %s (created: %s)\n",
			i+1, v.VersionID, time.Unix(0, int64(timestamp)*100).Format(time.RFC3339))
	}
}
