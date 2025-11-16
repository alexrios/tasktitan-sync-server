// Snapshot Management Example
// Shows how to work with snapshots for efficient synchronization
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/alexrios/tasktitan-sync-server/sdk"
	"github.com/google/uuid"
)

// Example data structure for tasks
type TaskData struct {
	Tasks []Task `json:"tasks"`
	Meta  Meta   `json:"meta"`
}

type Task struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Completed bool   `json:"completed"`
}

type Meta struct {
	Version   string `json:"version"`
	Timestamp int64  `json:"timestamp"`
	TaskCount int    `json:"task_count"`
}

func main() {
	clientID, _ := uuid.NewV7()
	client := sdk.NewClient("http://localhost:8080", clientID)
	syncManager := sdk.NewSyncManager(client)
	ctx := context.Background()

	fmt.Println("=== Snapshot Management Example ===\n")

	// Step 1: Check if a snapshot exists
	fmt.Println("Step 1: Checking for existing snapshot...")
	snapshot, err := syncManager.PullSnapshot(ctx)
	if err != nil {
		log.Printf("Error pulling snapshot: %v", err)
	}

	if snapshot == nil {
		fmt.Println("✓ No snapshot found (fresh start)\n")

		// Initialize with empty data
		initialData := TaskData{
			Tasks: []Task{},
			Meta: Meta{
				Version:   "1.0",
				Timestamp: 0,
				TaskCount: 0,
			},
		}

		// Push initial version
		fmt.Println("Step 2: Creating initial data...")
		change := []byte("{'action': 'initialize', 'data': 'empty'}")
		result, err := syncManager.PushVersion(ctx, change)
		if err != nil {
			log.Fatalf("Failed to push initial version: %v", err)
		}
		fmt.Printf("✓ Initial version created: %s\n", result.VersionID)

		// If server requests a snapshot, provide one
		if result.SnapshotUrgency != sdk.SnapshotUrgencyNone {
			fmt.Println("\nStep 3: Server requests initial snapshot")
			snapshotData, _ := json.Marshal(initialData)
			err = syncManager.PushSnapshot(ctx, snapshotData)
			if err != nil {
				log.Printf("Failed to push snapshot: %v", err)
			} else {
				fmt.Println("✓ Initial snapshot uploaded")
			}
		}
	} else {
		fmt.Printf("✓ Found snapshot at version: %s\n", snapshot.VersionID)
		fmt.Printf("  Snapshot size: %d bytes\n", len(snapshot.Data))

		// Deserialize snapshot
		var taskData TaskData
		err = json.Unmarshal(snapshot.Data, &taskData)
		if err != nil {
			fmt.Printf("  Warning: Could not parse snapshot: %v\n", err)
		} else {
			fmt.Printf("  Tasks in snapshot: %d\n", taskData.Meta.TaskCount)
			for _, task := range taskData.Tasks {
				status := "pending"
				if task.Completed {
					status = "completed"
				}
				fmt.Printf("    - %s [%s]\n", task.Title, status)
			}
		}
	}

	// Step 4: Simulate adding changes that trigger snapshot requests
	fmt.Println("\nStep 4: Adding multiple changes...")

	changes := []struct {
		description string
		data        []byte
	}{
		{"Add task 1", []byte("{'action': 'add', 'task': 'Review PR #123'}")},
		{"Add task 2", []byte("{'action': 'add', 'task': 'Update documentation'}")},
		{"Complete task", []byte("{'action': 'complete', 'task_id': '1'}")},
		{"Add task 3", []byte("{'action': 'add', 'task': 'Deploy to staging'}")},
		{"Add task 4", []byte("{'action': 'add', 'task': 'Write tests'}")},
	}

	var lastUrgency sdk.SnapshotUrgency
	for _, change := range changes {
		result, err := syncManager.PushVersion(ctx, change.data)
		if err != nil {
			log.Printf("Failed to push '%s': %v", change.description, err)
			continue
		}

		fmt.Printf("✓ %s (version: %s)\n", change.description, result.VersionID)

		// Track snapshot urgency
		if result.SnapshotUrgency != lastUrgency {
			lastUrgency = result.SnapshotUrgency
			switch result.SnapshotUrgency {
			case sdk.SnapshotUrgencyLow:
				fmt.Println("  ⚠ Server suggests snapshot (low urgency)")
			case sdk.SnapshotUrgencyHigh:
				fmt.Println("  ⚠ Server urgently requests snapshot!")

				// Create and upload snapshot
				currentData := TaskData{
					Tasks: []Task{
						{ID: "1", Title: "Review PR #123", Completed: true},
						{ID: "2", Title: "Update documentation", Completed: false},
						{ID: "3", Title: "Deploy to staging", Completed: false},
						{ID: "4", Title: "Write tests", Completed: false},
					},
					Meta: Meta{
						Version:   "1.0",
						Timestamp: int64(result.VersionID.Time()) * 100 / 1e9,
						TaskCount: 4,
					},
				}

				snapshotData, _ := json.Marshal(currentData)
				err = syncManager.PushSnapshot(ctx, snapshotData)
				if err != nil {
					log.Printf("Failed to push snapshot: %v", err)
				} else {
					fmt.Println("  ✓ Snapshot uploaded successfully")
				}
			}
		}
	}

	// Step 5: Demonstrate snapshot-based recovery
	fmt.Println("\nStep 5: Simulating recovery from snapshot...")

	// Create a new client that needs to sync
	newClientID, _ := uuid.NewV7()
	newClient := sdk.NewClient("http://localhost:8080", newClientID)
	newSyncManager := sdk.NewSyncManager(newClient)

	// Full sync will first get snapshot, then any newer versions
	syncResult, err := newSyncManager.FullSync(ctx)
	if err != nil {
		log.Printf("Failed to sync new client: %v", err)
	} else {
		fmt.Printf("✓ New client synchronized\n")
		fmt.Printf("  Started from snapshot: %s\n", newSyncManager.GetLastVersion())
		fmt.Printf("  Additional versions after snapshot: %d\n", len(syncResult.NewVersions))
		fmt.Println("\nNew client is now fully synchronized using snapshot + incremental updates!")
	}

	// Show snapshot statistics
	fmt.Println("\n=== Snapshot Benefits ===")
	fmt.Println("Without snapshot: New client would need to replay ALL versions")
	fmt.Println("With snapshot: New client gets latest snapshot + only recent changes")
	fmt.Println("This dramatically reduces sync time and bandwidth usage!")
}