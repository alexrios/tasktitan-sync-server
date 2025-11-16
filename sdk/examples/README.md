# TaskTitan Go SDK Examples

This directory contains runnable examples demonstrating how to use the TaskTitan sync server with the Go SDK. Examples range from basic synchronization to advanced conflict resolution patterns.

## Prerequisites

Before running any examples, make sure you have:

1. **Go 1.21 or higher** installed
2. **TaskTitan sync server** running locally

### Starting the Sync Server

```bash
# From the project root
cd /path/to/tasktitan-sync-server
go run cmd/server/main.go
```

The server will start on `http://localhost:8080` by default.

## Examples Overview

### 📚 Learning Path

We recommend reading the examples in this order:

```
1. Basic Sync              → Understand the fundamentals
2. Conflict Resolution     → See protocol-level conflicts
3. Application Merging     → Learn to handle semantic conflicts ⭐
4. Snapshot Management     → Optimize with snapshots
5. Batch Operations        → Efficient data retrieval
6. Error Handling          → Production-ready code
```

---

## 01_basic_sync

**What it teaches**: Core sync operations and the version chain model

**Key concepts**:
- Creating a sync client
- Pushing versions (PushVersion)
- Pulling versions (PullChanges)
- Full synchronization (FullSync)

**Run it**:
```bash
cd 01_basic_sync
go run main.go
```

**You'll learn**:
- How the version chain works
- Parent-child version relationships
- Basic sync workflow

---

## 02_conflict_resolution

**What it teaches**: Protocol-level conflict detection and resolution

**Key concepts**:
- What happens when two clients push concurrently
- HTTP 409 Conflict response
- Automatic retry with exponential backoff
- Manual conflict handling with low-level client

**Run it**:
```bash
cd 02_conflict_resolution
go run main.go
```

**You'll learn**:
- How conflicts are detected (parent version mismatch)
- How SyncManager automatically resolves conflicts
- The difference between automatic and manual handling

**Important**: This shows the sync protocol conflict resolution, NOT application-level merging. See example 06 for that!

---

## 06_application_conflict_merging ⭐

**What it teaches**: Application-level state management and semantic conflict resolution

**Key concepts**:
- Maintaining local application state
- Encoding operations as history segments
- Applying remote operations with merge logic
- Handling semantic conflicts (add/add, update/update, delete/update)

**Run it**:
```bash
cd 06_application_conflict_merging
go run main.go
```

**You'll learn**:
- **How to design operations** for your application
- **Merge strategies**: Last-Write-Wins, Commutative Ops, Delete Wins
- **The critical difference** between protocol conflicts and semantic conflicts
- How to structure your application for synchronization

**This is the most important example** for real-world applications! Read the detailed [README](./06_application_conflict_merging/README.md) for conflict resolution patterns and best practices.

---

## 03_snapshot_management

**What it teaches**: Using snapshots to optimize sync performance

**Key concepts**:
- Creating snapshots at specific versions
- Pulling snapshots as a sync starting point
- Snapshot urgency levels
- When to create snapshots

**Run it**:
```bash
cd 03_snapshot_management
go run main.go
```

**You'll learn**:
- How snapshots avoid replaying entire history
- When the server requests snapshots
- Best practices for snapshot frequency

---

## 04_batch_operations

**What it teaches**: Efficient data retrieval using UUIDv7 ordering

**Key concepts**:
- Batch version retrieval (GetVersionsBatch)
- UUIDv7 temporal ordering
- Pagination for large datasets

**Run it**:
```bash
cd 04_batch_operations
go run main.go
```

**You'll learn**:
- Why UUIDv7 enables efficient range queries
- How to fetch multiple versions in one request
- Performance optimization techniques

---

## 05_error_handling

**What it teaches**: Handling errors gracefully in production

**Key concepts**:
- Network error handling
- Retry strategies
- Context cancellation
- Graceful degradation

**Run it**:
```bash
cd 05_error_handling
go run main.go
```

**You'll learn**:
- How to handle transient failures
- Using context for timeouts
- When to retry vs. when to fail

---

## Quick Start Guide

### Minimal Example

```go
package main

import (
    "context"
    "github.com/alexrios/tasktitan-sync-server/sdk"
    "github.com/google/uuid"
)

func main() {
    // 1. Create a client
    clientID := uuid.New()
    client := sdk.NewClient("http://localhost:8080", clientID)
    syncManager := sdk.NewSyncManager(client)

    ctx := context.Background()

    // 2. Pull remote changes
    syncResult, _ := syncManager.PullChanges(ctx)

    // 3. Apply remote changes to your app state
    for _, version := range syncResult.NewVersions {
        applyToYourAppState(version.HistorySegment)
    }

    // 4. Push your local changes
    localChange := encodeYourAppChanges()
    syncManager.PushVersion(ctx, localChange)
}
```

---

## Common Patterns

### Pattern 1: Simple Sync Loop

```go
func syncLoop(app *YourApp) {
    ticker := time.NewTicker(5 * time.Minute)
    for range ticker.C {
        // Pull changes
        result, _ := app.syncManager.PullChanges(ctx)
        for _, v := range result.NewVersions {
            app.applyChanges(v.HistorySegment)
        }

        // Push changes if any
        if app.hasLocalChanges() {
            app.syncManager.PushVersion(ctx, app.getLocalChanges())
        }
    }
}
```

### Pattern 2: Conflict-Aware Sync

```go
func syncWithConflictHandling(app *YourApp) error {
    // Create operation with local state
    operation := app.createOperation()

    // Sync with automatic conflict resolution
    return app.Sync(ctx, operation)
}

func (app *YourApp) Sync(ctx context.Context, op []byte) error {
    // Pull first
    result, err := app.syncManager.PullChanges(ctx)
    if err != nil {
        return err
    }

    // Apply remote operations
    for _, version := range result.NewVersions {
        app.applyOperation(version.HistorySegment)
    }

    // Then push local operation
    _, err = app.syncManager.PushVersion(ctx, op)
    return err
}
```

### Pattern 3: Snapshot-Accelerated Sync

```go
func fastSync(app *YourApp) error {
    // Get latest snapshot
    snapshot, _ := app.syncManager.PullSnapshot(ctx)
    if snapshot != nil {
        app.loadFromSnapshot(snapshot.Data)
    }

    // Then pull only recent changes
    result, _ := app.syncManager.PullChanges(ctx)
    for _, v := range result.NewVersions {
        app.applyChanges(v.HistorySegment)
    }

    return nil
}
```

---

## Understanding the Architecture

### The Sync Stack

```
┌──────────────────────────────────────────────────────┐
│  Your Application                                    │
│  - UI, business logic, local storage                 │
│  - Decides WHAT to sync and HOW to merge conflicts   │
└──────────────┬───────────────────────────────────────┘
               │ Uses
┌──────────────▼───────────────────────────────────────┐
│  SyncManager (High-level API)                        │
│  - PullChanges(), PushVersion(), FullSync()          │
│  - Automatic conflict retry with backoff             │
└──────────────┬───────────────────────────────────────┘
               │ Uses
┌──────────────▼───────────────────────────────────────┐
│  Client (Low-level API)                              │
│  - HTTP requests to sync server                      │
│  - AddVersion(), GetVersionsBatch(), etc.            │
└──────────────┬───────────────────────────────────────┘
               │ Talks to
┌──────────────▼───────────────────────────────────────┐
│  TaskTitan Sync Server                               │
│  - Stores version chain (UUIDv7 ordered)             │
│  - Detects conflicts (parent version check)          │
│  - Manages snapshots                                 │
└──────────────────────────────────────────────────────┘
```

### Key Concepts

#### Version Chain

Every client maintains a linear chain of versions:

```
NIL → v1 → v2 → v3 → v4
                      ↑
                  (latest)
```

Each new version extends from the latest version (its "parent").

#### UUIDv7 Ordering

Versions use UUIDv7 which embeds a timestamp, enabling:
- Natural chronological ordering
- Fast timestamp-based queries
- Conflict detection via string comparison

#### History Segments

Each version contains a **history segment** (opaque binary data):
- The server doesn't parse it
- Your application defines the format
- Typically contains operations or events

#### Two Types of Conflicts

1. **Protocol Conflict**: Parent version mismatch
   - Detected by: Sync server
   - Resolved by: Automatic retry after pulling changes
   - See: Example 02

2. **Semantic Conflict**: Overlapping operations on same data
   - Detected by: Your application
   - Resolved by: Your merge logic
   - See: Example 06 ⭐

---

## Troubleshooting

### "No such client" error

**Problem**: Trying to sync before creating the client on the server

**Solution**: The server auto-creates clients on first request. Ensure the server is running and accessible.

### Sync seems slow

**Problem**: Replaying entire history on every sync

**Solution**: Use snapshots (see example 03)

### Conflicts keep happening

**Problem**: Multiple clients editing the same data

**Solution**:
1. Ensure you call `PullChanges()` before `PushVersion()`
2. Implement proper merge logic (see example 06)
3. Consider conflict-free operation design

### Lost updates

**Problem**: Local changes disappearing after sync

**Solution**: You must apply remote changes AND re-apply local changes after pulling. See the "Conflict-Aware Sync" pattern above and example 06.

---

## Best Practices

### ✅ Do

- **Pull before push**: Always sync remote changes before pushing local ones
- **Apply operations in order**: Process versions in the order received
- **Design commutative operations**: Make operations work in any order when possible
- **Include timestamps**: Enable Last-Write-Wins conflict resolution
- **Use snapshots**: For faster initial sync
- **Handle errors gracefully**: Network failures are common

### ❌ Don't

- **Don't assume server understands your data**: History segments are opaque
- **Don't skip conflict handling**: You WILL have conflicts in production
- **Don't store only deltas**: Snapshots should contain full state
- **Don't block UI on sync**: Use background goroutines
- **Don't ignore the application layer**: The protocol alone isn't enough!

---

## Additional Resources

- [Go SDK Documentation](../README.md)
- [TaskTitan Protocol Specification](../../docs/protocol.md)
- [Server API Reference](../../docs/api.md)

## Need Help?

- Open an issue: [GitHub Issues](https://github.com/alexrios/tasktitan-sync-server/issues)
- Read the main README: [Project README](../../README.md)

---

**Happy syncing! 🚀**
