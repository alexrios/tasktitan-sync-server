// Application-Level Conflict Merging Example
// Demonstrates how to handle conflicts at the APPLICATION layer by:
// 1. Maintaining local application state (task list)
// 2. Encoding operations as history segments
// 3. Applying remote operations in order
// 4. Handling semantic conflicts (add/add, update/update, update/delete)
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/alexrios/tasktitan-sync-server/sdk"
	"github.com/google/uuid"
)

// Task represents a single task in our application
type Task struct {
	ID          string    `json:"id"`
	Description string    `json:"description"`
	Status      string    `json:"status"` // "pending", "done"
	Priority    int       `json:"priority"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// Operation represents a change to the task list
type Operation struct {
	Type string `json:"type"` // "create", "update", "delete", "complete"
	Task Task   `json:"task,omitzero"`
}

// TaskApp represents our application with local state
type TaskApp struct {
	clientName  string
	tasks       map[string]*Task // taskID -> Task
	syncManager *sdk.SyncManager
}

// NewTaskApp creates a new task application
func NewTaskApp(clientName string, syncManager *sdk.SyncManager) *TaskApp {
	return &TaskApp{
		clientName:  clientName,
		tasks:       make(map[string]*Task),
		syncManager: syncManager,
	}
}

// ApplyOperation applies a single operation to local state
func (app *TaskApp) ApplyOperation(op Operation) {
	switch op.Type {
	case "create":
		// Always accept creates (commutative operation)
		if _, exists := app.tasks[op.Task.ID]; !exists {
			app.tasks[op.Task.ID] = &op.Task
			fmt.Printf("  [%s] Applied CREATE: %s\n", app.clientName, op.Task.Description)
		} else {
			fmt.Printf("  [%s] Skipped CREATE (already exists): %s\n", app.clientName, op.Task.ID)
		}

	case "update":
		if existing, exists := app.tasks[op.Task.ID]; exists {
			// Last-write-wins based on timestamp
			if op.Task.UpdatedAt.After(existing.UpdatedAt) {
				app.tasks[op.Task.ID] = &op.Task
				fmt.Printf("  [%s] Applied UPDATE: %s (newer)\n", app.clientName, op.Task.Description)
			} else {
				fmt.Printf("  [%s] Skipped UPDATE: %s (older)\n", app.clientName, op.Task.Description)
			}
		} else {
			// Task was deleted, ignore update
			fmt.Printf("  [%s] Skipped UPDATE: task %s doesn't exist (may have been deleted)\n",
				app.clientName, op.Task.ID)
		}

	case "complete":
		if existing, exists := app.tasks[op.Task.ID]; exists {
			existing.Status = "done"
			existing.UpdatedAt = op.Task.UpdatedAt
			fmt.Printf("  [%s] Applied COMPLETE: %s\n", app.clientName, existing.Description)
		} else {
			fmt.Printf("  [%s] Skipped COMPLETE: task %s doesn't exist\n", app.clientName, op.Task.ID)
		}

	case "delete":
		if _, exists := app.tasks[op.Task.ID]; exists {
			delete(app.tasks, op.Task.ID)
			fmt.Printf("  [%s] Applied DELETE: %s\n", app.clientName, op.Task.ID)
		} else {
			fmt.Printf("  [%s] Skipped DELETE: task %s already deleted\n", app.clientName, op.Task.ID)
		}
	}
}

// ApplyHistorySegment decodes and applies operations from a history segment
func (app *TaskApp) ApplyHistorySegment(segment []byte) error {
	var ops []Operation
	if err := json.Unmarshal(segment, &ops); err != nil {
		return fmt.Errorf("decoding operations: %w", err)
	}

	for _, op := range ops {
		app.ApplyOperation(op)
	}
	return nil
}

// CreateTask creates a new task locally
func (app *TaskApp) CreateTask(description string, priority int) ([]byte, error) {
	task := Task{
		ID:          uuid.New().String(),
		Description: description,
		Status:      "pending",
		Priority:    priority,
		UpdatedAt:   time.Now().UTC(),
	}

	// Apply locally first (optimistic)
	app.tasks[task.ID] = &task

	// Encode as operation
	ops := []Operation{{Type: "create", Task: task}}
	return json.Marshal(ops)
}

// UpdateTask updates an existing task
func (app *TaskApp) UpdateTask(taskID string, description string, priority int) ([]byte, error) {
	existing, exists := app.tasks[taskID]
	if !exists {
		return nil, fmt.Errorf("task %s not found", taskID)
	}

	updated := *existing
	updated.Description = description
	updated.Priority = priority
	updated.UpdatedAt = time.Now().UTC()

	// Apply locally first (optimistic)
	app.tasks[taskID] = &updated

	// Encode as operation
	ops := []Operation{{Type: "update", Task: updated}}
	return json.Marshal(ops)
}

// CompleteTask marks a task as done
func (app *TaskApp) CompleteTask(taskID string) ([]byte, error) {
	existing, exists := app.tasks[taskID]
	if !exists {
		return nil, fmt.Errorf("task %s not found", taskID)
	}

	existing.Status = "done"
	existing.UpdatedAt = time.Now().UTC()

	// Encode as operation
	ops := []Operation{{Type: "complete", Task: *existing}}
	return json.Marshal(ops)
}

// DeleteTask deletes a task
func (app *TaskApp) DeleteTask(taskID string) ([]byte, error) {
	existing, exists := app.tasks[taskID]
	if !exists {
		return nil, fmt.Errorf("task %s not found", taskID)
	}

	// Apply locally first (optimistic)
	delete(app.tasks, taskID)

	// Encode as operation
	ops := []Operation{{Type: "delete", Task: *existing}}
	return json.Marshal(ops)
}

// Sync pulls remote changes and applies them, then pushes local changes
func (app *TaskApp) Sync(ctx context.Context, localChange []byte) error {
	// First, pull any remote changes
	fmt.Printf("[%s] Pulling remote changes...\n", app.clientName)
	syncResult, err := app.syncManager.PullChanges(ctx)
	if err != nil {
		return fmt.Errorf("pulling changes: %w", err)
	}

	if len(syncResult.NewVersions) > 0 {
		fmt.Printf("[%s] Received %d new version(s), applying...\n", app.clientName, len(syncResult.NewVersions))
		for i, version := range syncResult.NewVersions {
			fmt.Printf("[%s] Applying version %d/%d (ID: %s)\n",
				app.clientName, i+1, len(syncResult.NewVersions), version.VersionID)
			if err := app.ApplyHistorySegment(version.HistorySegment); err != nil {
				return fmt.Errorf("applying history segment: %w", err)
			}
		}
	} else {
		fmt.Printf("[%s] No remote changes\n", app.clientName)
	}

	// Then, push our local change
	if localChange != nil {
		fmt.Printf("[%s] Pushing local changes...\n", app.clientName)
		result, err := app.syncManager.PushVersion(ctx, localChange)
		if err != nil {
			return fmt.Errorf("pushing version: %w", err)
		}

		// If there was a conflict during push, PushVersion automatically:
		// 1. Pulled the missing versions
		// 2. Retried the push
		// But we need to apply those versions to our local state!
		if result.Status == sdk.AddVersionStatusOK {
			fmt.Printf("[%s] Successfully pushed version: %s\n", app.clientName, result.VersionID)
		}
	}

	return nil
}

// PrintState prints the current task list
func (app *TaskApp) PrintState() {
	fmt.Printf("\n[%s] Current Tasks:\n", app.clientName)
	if len(app.tasks) == 0 {
		fmt.Printf("  (no tasks)\n")
		return
	}
	for _, task := range app.tasks {
		fmt.Printf("  - [%s] %s (priority: %d, status: %s)\n",
			task.ID[:8], task.Description, task.Priority, task.Status)
	}
	fmt.Println()
}

func main() {
	serverURL := "http://localhost:8080"
	ctx := context.Background()

	fmt.Println("╔════════════════════════════════════════════════════════════════╗")
	fmt.Println("║  Application-Level Conflict Resolution Example                 ║")
	fmt.Println("║  Demonstrates state merging and semantic conflict handling     ║")
	fmt.Println("╚════════════════════════════════════════════════════════════════╝")
	fmt.Println()

	// Create two clients with their own application state
	clientA_ID := uuid.New()
	clientA := sdk.NewClient(serverURL, clientA_ID)
	syncManagerA := sdk.NewSyncManager(clientA)
	appA := NewTaskApp("Client A", syncManagerA)

	clientB_ID := uuid.New()
	clientB := sdk.NewClient(serverURL, clientB_ID)
	syncManagerB := sdk.NewSyncManager(clientB)
	appB := NewTaskApp("Client B", syncManagerB)

	// ============================================================
	// Scenario 1: Commutative Operations (Add + Add)
	// ============================================================
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("SCENARIO 1: Commutative Operations (both clients add tasks)")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()

	// Both clients start from same state
	appA.Sync(ctx, nil)
	appB.Sync(ctx, nil)

	// Client A creates a task
	fmt.Println(">>> Client A creates task: 'Write documentation'")
	changeA, _ := appA.CreateTask("Write documentation", 1)
	appA.Sync(ctx, changeA)
	appA.PrintState()

	// Client B creates a different task (without syncing first)
	fmt.Println(">>> Client B creates task: 'Review pull request' (without syncing first)")
	changeB, _ := appB.CreateTask("Review pull request", 2)

	// When B syncs, it will:
	// 1. Pull A's change and apply it
	// 2. Push its own change
	appB.Sync(ctx, changeB)
	appB.PrintState()

	// Client A syncs to get B's change
	fmt.Println(">>> Client A syncs to receive Client B's changes")
	appA.Sync(ctx, nil)
	appA.PrintState()

	fmt.Println("✅ Result: Both tasks exist on both clients (commutative operations)")
	fmt.Println()
	time.Sleep(500 * time.Millisecond)

	// ============================================================
	// Scenario 2: Update Conflict (Last-Write-Wins)
	// ============================================================
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("SCENARIO 2: Update Conflict (both clients update same task)")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()

	// Get a common task ID
	var commonTaskID string
	for id := range appA.tasks {
		commonTaskID = id
		break
	}

	// Both clients update the same task with different values
	fmt.Printf(">>> Client A updates task %s\n", commonTaskID[:8])
	changeA, _ = appA.UpdateTask(commonTaskID, "Write comprehensive documentation", 5)
	appA.Sync(ctx, changeA)
	appA.PrintState()

	// Small delay to ensure different timestamps
	time.Sleep(100 * time.Millisecond)

	fmt.Printf(">>> Client B updates same task %s (without syncing first)\n", commonTaskID[:8])
	changeB, _ = appB.UpdateTask(commonTaskID, "Write basic documentation only", 1)
	appB.Sync(ctx, changeB)
	appB.PrintState()

	// Client A syncs to get B's change
	fmt.Println(">>> Client A syncs to receive Client B's update")
	appA.Sync(ctx, nil)
	appA.PrintState()

	fmt.Println("✅ Result: Last-write-wins based on timestamp (Client B's update is newer)")
	fmt.Println()
	time.Sleep(500 * time.Millisecond)

	// ============================================================
	// Scenario 3: Delete vs Update Conflict
	// ============================================================
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("SCENARIO 3: Delete vs Update Conflict")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()

	// Get another task ID
	var taskToConflict string
	count := 0
	for id := range appA.tasks {
		if count == 1 {
			taskToConflict = id
			break
		}
		count++
	}

	// Client A deletes the task
	fmt.Printf(">>> Client A deletes task %s\n", taskToConflict[:8])
	changeA, _ = appA.DeleteTask(taskToConflict)
	appA.Sync(ctx, changeA)
	appA.PrintState()

	// Client B tries to update the same task (without syncing)
	fmt.Printf(">>> Client B tries to update deleted task %s (without syncing first)\n", taskToConflict[:8])
	// First, we need to "pretend" B still has the task (simulating stale state)
	// In reality, B hasn't synced yet, so it still has the old state

	// Actually, appB should still have the task since it hasn't synced A's delete yet
	changeB, err := appB.UpdateTask(taskToConflict, "Updated description for deleted task", 3)
	if err != nil {
		fmt.Printf("  [Client B] Error: %v\n", err)
	} else {
		appB.Sync(ctx, changeB)
		appB.PrintState()
	}

	// Client A syncs to get B's update attempt
	fmt.Println(">>> Client A syncs to receive Client B's update attempt")
	appA.Sync(ctx, nil)
	appA.PrintState()

	fmt.Println("✅ Result: Delete wins - update to deleted task is ignored")
	fmt.Println()
	time.Sleep(500 * time.Millisecond)

	// ============================================================
	// Scenario 4: Complete Operation
	// ============================================================
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println("SCENARIO 4: Complete Operation (idempotent)")
	fmt.Println("━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━")
	fmt.Println()

	// Get a remaining task
	var taskToComplete string
	for id := range appA.tasks {
		taskToComplete = id
		break
	}

	fmt.Printf(">>> Client A marks task %s as complete\n", taskToComplete[:8])
	changeA, _ = appA.CompleteTask(taskToComplete)
	appA.Sync(ctx, changeA)
	appA.PrintState()

	fmt.Println(">>> Client B syncs and receives the completion")
	appB.Sync(ctx, nil)
	appB.PrintState()

	fmt.Println("✅ Result: Task marked complete on both clients")
	fmt.Println()

	// ============================================================
	// Final Summary
	// ============================================================
	fmt.Println("╔════════════════════════════════════════════════════════════════╗")
	fmt.Println("║  SUMMARY: Key Conflict Resolution Patterns                     ║")
	fmt.Println("╚════════════════════════════════════════════════════════════════╝")
	fmt.Println("\n1. CREATE operations are commutative (order doesn't matter)")
	fmt.Println("2. UPDATE conflicts use Last-Write-Wins based on timestamp")
	fmt.Println("3. DELETE vs UPDATE: Delete wins (updates to deleted items ignored)")
	fmt.Println("4. COMPLETE is idempotent (safe to apply multiple times)")
	fmt.Println()
	fmt.Println("The sync protocol ensures operations arrive in chronological order,")
	fmt.Println("but YOUR APPLICATION decides how to merge conflicting changes!")
	fmt.Println()
}
