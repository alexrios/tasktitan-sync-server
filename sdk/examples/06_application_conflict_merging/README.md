# Application-Level Conflict Merging

This example demonstrates how to handle conflicts at the **application layer** when using the TaskTitan sync server. While the sync protocol ensures that version history arrives in chronological order, **your application** is responsible for merging conflicting operations.

## The Problem

When multiple clients modify the same data offline and then sync:

```
Time:     10:00          10:01          10:02
Client A: [Creates Task] [Syncs] ──────────────→
Client B: [Creates Task] ────────── [Syncs] ───→
                                    (Conflict!)
```

The sync protocol detects the conflict and ensures both operations are preserved in the correct temporal order, but **your application must decide what the final state should be**.

## Running This Example

```bash
# Start the sync server first (in another terminal)
cd /path/to/tasktitan-sync-server
go run cmd/server/main.go

# Run this example
cd sdk/examples/06_application_conflict_merging
go run main.go
```

## What This Example Shows

### 1. Application State Management

The example includes a `TaskApp` that maintains local state:

```go
type TaskApp struct {
    tasks       map[string]*Task  // Local state
    syncManager *sdk.SyncManager  // Sync protocol
}
```

### 2. Operation-Based History

Changes are encoded as **operations** in the history segment:

```go
type Operation struct {
    Type string // "create", "update", "delete", "complete"
    Task Task
}
```

This is similar to:
- **Event Sourcing**: Each operation is an immutable event
- **Operation-based CRDTs**: Operations are replicated and applied

### 3. Four Conflict Scenarios

#### Scenario 1: Commutative Operations (Add + Add)

**Setup**: Both clients create different tasks without syncing first

```
Client A: create("Write docs")
Client B: create("Review PR")
```

**Merge Strategy**: Both operations apply independently

**Result**: Both tasks exist ✅

**Why it works**: CREATE operations are **commutative** - order doesn't matter

---

#### Scenario 2: Update Conflict (Last-Write-Wins)

**Setup**: Both clients update the same task

```
Client A (10:00): update(task1, priority=5)
Client B (10:01): update(task1, priority=1)
```

**Merge Strategy**: Compare timestamps, keep the newer update

```go
if op.Task.UpdatedAt.After(existing.UpdatedAt) {
    app.tasks[op.Task.ID] = &op.Task  // Apply newer update
}
```

**Result**: Client B's update wins (it's newer) ✅

**Trade-offs**:
- ✅ Simple and deterministic
- ❌ May lose valuable changes
- 💡 Alternative: Merge fields individually or prompt user

---

#### Scenario 3: Delete vs Update Conflict

**Setup**: One client deletes a task, another updates it

```
Client A: delete(task1)
Client B: update(task1, description="New desc")
```

**Merge Strategy**: Delete wins, ignore updates to deleted tasks

```go
case "update":
    if existing, exists := app.tasks[op.Task.ID]; exists {
        // Apply update
    } else {
        // Task deleted, ignore update
    }
```

**Result**: Task remains deleted ✅

**Trade-offs**:
- ✅ Prevents resurrecting deleted data
- ❌ Silently drops updates
- 💡 Alternative: Track tombstones, show "restore?" prompt

---

#### Scenario 4: Complete Operation (Idempotent)

**Setup**: Mark task as complete

```
Client A: complete(task1)
Client B: complete(task1)  // Duplicate
```

**Merge Strategy**: Idempotent - safe to apply multiple times

```go
existing.Status = "done"  // Always safe
```

**Result**: Task is complete, duplicate is harmless ✅

## Conflict Resolution Patterns

### Pattern 1: Commutative Operations

Design operations so order doesn't matter:

```go
✅ Good: create(id, data)     // Different IDs don't conflict
✅ Good: increment(counter)   // Addition is commutative
❌ Bad:  set(counter, 5)      // Two SETs conflict
```

### Pattern 2: Last-Write-Wins (LWW)

Use timestamps to resolve conflicts:

```go
type Task struct {
    UpdatedAt time.Time  // Include timestamp
}

func (app *TaskApp) ApplyUpdate(op Operation) {
    if op.Task.UpdatedAt.After(existing.UpdatedAt) {
        app.tasks[op.Task.ID] = &op.Task
    }
}
```

**Pros**: Simple, deterministic, no user interaction
**Cons**: Can lose concurrent edits

### Pattern 3: Delete Wins

Deletes take precedence over updates:

```go
func (app *TaskApp) ApplyUpdate(op Operation) {
    if _, exists := app.tasks[op.Task.ID]; !exists {
        // Task was deleted, ignore update
        return
    }
    // Apply update
}
```

**Pros**: Prevents zombie data
**Cons**: Can lose important updates

### Pattern 4: Field-Level Merging

Merge individual fields instead of whole objects:

```go
func (app *TaskApp) MergeTask(local, remote Task) Task {
    merged := local

    // Merge each field independently
    if remote.Description != "" && remote.UpdatedAt.After(local.UpdatedAt) {
        merged.Description = remote.Description
    }
    if remote.Priority != local.Priority && remote.UpdatedAt.After(local.UpdatedAt) {
        merged.Priority = remote.Priority
    }

    return merged
}
```

**Pros**: Preserves more data
**Cons**: More complex, requires per-field timestamps

### Pattern 5: Three-Way Merge

Track the common ancestor to detect true conflicts:

```go
type TaskApp struct {
    tasks        map[string]*Task  // Current state
    baseVersions map[string]*Task  // State at last sync
}

func (app *TaskApp) ThreeWayMerge(base, local, remote Task) (Task, bool) {
    // If only one side changed a field, use that change
    // If both changed, flag as conflict

    conflict := false
    merged := base

    if local.Description != base.Description && remote.Description != base.Description {
        if local.Description != remote.Description {
            conflict = true  // True conflict!
        }
    }

    return merged, conflict
}
```

**Pros**: Detects true conflicts, similar to Git
**Cons**: Requires storing base versions, more complex

## Recommendations for Your Application

### 1. Choose Your Merge Strategy

Consider your use case:

| Use Case | Recommended Strategy |
|----------|---------------------|
| Collaborative editing | Field-level merge or Three-way merge |
| Mobile app with occasional sync | Last-Write-Wins |
| Append-only data (logs, events) | Commutative operations |
| Critical data (medical, financial) | Manual conflict resolution |

### 2. Design Operations for Commutativity

Try to make operations independent:

```go
// ❌ Bad: Depends on order
operations = ["set_status(pending)", "set_status(done)"]

// ✅ Good: Independent
operations = ["add_tag(urgent)", "set_priority(high)"]
```

### 3. Include Metadata

Always include:
- **Timestamps**: For Last-Write-Wins
- **Operation ID**: For deduplication
- **Client ID**: For debugging

```go
type Operation struct {
    ID        string    // Unique operation ID
    Type      string
    Timestamp time.Time // When created
    ClientID  string    // Who created it
    Task      Task
}
```

### 4. Handle Conflicts Gracefully

Don't crash on conflicts:

```go
func (app *TaskApp) ApplyOperation(op Operation) error {
    defer func() {
        if r := recover(); r != nil {
            log.Printf("Error applying operation: %v", r)
            // Log conflict for manual resolution
        }
    }()

    // Apply operation...
}
```

### 5. Test Conflict Scenarios

Test common conflict patterns:

```go
func TestUpdateDeleteConflict(t *testing.T) {
    app := NewTaskApp()

    // Simulate conflict
    deleteOp := Operation{Type: "delete", Task: task1}
    updateOp := Operation{Type: "update", Task: task1}

    app.ApplyOperation(deleteOp)
    app.ApplyOperation(updateOp)

    // Verify task remains deleted
    _, exists := app.tasks[task1.ID]
    assert.False(t, exists)
}
```

## Architecture: Operation-Based Sync

This system follows the **Operation-Based CRDT** pattern:

```
┌─────────────────────────────────────────────────────────┐
│  Application Layer (Your Code)                          │
│  - Maintains local state                                │
│  - Encodes changes as operations                        │
│  - Applies remote operations with merge logic           │
├─────────────────────────────────────────────────────────┤
│  Sync Protocol (TaskTitan)                              │
│  - Ensures operations arrive in order (UUIDv7)          │
│  - Detects version conflicts (optimistic locking)       │
│  - Retries with correct parent                          │
├─────────────────────────────────────────────────────────┤
│  Storage Layer                                          │
│  - Stores version chain                                 │
│  - Stores history segments (opaque to server)           │
└─────────────────────────────────────────────────────────┘
```

## Key Takeaways

1. **Protocol ≠ Merge Logic**: The sync protocol ensures ordered delivery, but YOU decide how to merge conflicts

2. **Operation-Based Design**: Encode changes as operations, not just state snapshots

3. **Choose Your Strategy**: Pick a merge strategy that fits your use case (LWW, commutative, three-way, etc.)

4. **Test Conflicts**: Don't wait for production to discover conflict bugs

5. **Fail Gracefully**: Handle conflicts without crashing or corrupting data

## Further Reading

- [CRDTs (Conflict-free Replicated Data Types)](https://crdt.tech/)
- [Event Sourcing Pattern](https://martinfowler.com/eaaDev/EventSourcing.html)
- [Operational Transformation](https://en.wikipedia.org/wiki/Operational_transformation)
- [Git Three-Way Merge](https://git-scm.com/docs/git-merge)

## Questions?

This is just one approach to conflict resolution. Your application may need different strategies based on your requirements. The important thing is to **think about conflicts early** and design your operations and merge logic intentionally!
