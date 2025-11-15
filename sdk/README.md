# TaskTitan Sync Server Go SDK

A Go SDK for interacting with the TaskTitan sync server, providing efficient synchronization using UUIDv7-based chronological ordering.

## Features

- **Efficient Batch Operations**: Leverages UUIDv7 ordering for optimized batch retrieval
- **Automatic Conflict Resolution**: Built-in retry logic with exponential backoff
- **Snapshot Management**: Support for incremental and snapshot-based synchronization
- **High-Level Sync Manager**: Simplified API for common synchronization patterns
- **Low-Level Client Access**: Direct protocol access for advanced use cases
- **Optimized Performance**: Buffer pooling and appropriate transaction isolation levels

## Installation

```bash
go get github.com/alexrios/tasktitan-sync-server/sdk
```

## Quick Start

```go
package main

import (
    "context"
    "log"

    "github.com/alexrios/tasktitan-sync-server/sdk"
    "github.com/google/uuid"
)

func main() {
    // Create a client with a unique ID
    clientID, _ := uuid.NewV7()
    client := sdk.NewClient("http://localhost:8080", clientID)

    // Use the SyncManager for high-level operations
    syncManager := sdk.NewSyncManager(client)

    ctx := context.Background()

    // Perform initial sync
    result, err := syncManager.FullSync(ctx)
    if err != nil {
        log.Fatal(err)
    }

    // Push changes
    data := []byte("your change data")
    _, err = syncManager.PushVersion(ctx, data)
    if err != nil {
        log.Fatal(err)
    }
}
```

## Core Components

### Client

The `Client` provides low-level access to the sync protocol:

```go
client := sdk.NewClient(serverURL, clientID)

// Optionally configure HTTP client
httpClient := &http.Client{Timeout: 30 * time.Second}
client = client.WithHTTPClient(httpClient)
```

#### Available Methods:

- `GetChildVersion(ctx, parentVersionID)` - Get the next version in the chain
- `GetVersionsBatch(ctx, afterVersionID, limit)` - Batch retrieve versions (optimized)
- `AddVersion(ctx, parentVersionID, historySegment)` - Add a new version
- `AddSnapshot(ctx, versionID, data)` - Upload a snapshot
- `GetSnapshot(ctx)` - Retrieve the latest snapshot

### SyncManager

The `SyncManager` provides high-level synchronization operations with automatic retry and conflict resolution:

```go
syncManager := sdk.NewSyncManager(client)

// Configure retry behavior
retryConfig := sdk.RetryConfig{
    MaxRetries:     3,
    InitialBackoff: 100 * time.Millisecond,
    MaxBackoff:     5 * time.Second,
    BackoffFactor:  2.0,
}
syncManager = syncManager.WithRetryConfig(retryConfig)
```

#### Key Methods:

- `FullSync(ctx)` - Complete synchronization (snapshot + incremental)
- `PullChanges(ctx)` - Pull all new versions since last sync
- `PushVersion(ctx, data)` - Push a new version with automatic conflict resolution
- `PushSnapshot(ctx, data)` - Upload a snapshot
- `PullSnapshot(ctx)` - Download the latest snapshot

## Examples

The `examples/` directory contains comprehensive examples:

### 1. Basic Synchronization (`01_basic_sync/`)
Shows the standard sync workflow: pull, modify, push, and handle snapshots.

### 2. Conflict Resolution (`02_conflict_resolution/`)
Demonstrates automatic and manual conflict handling when multiple clients modify data.

### 3. Snapshot Management (`03_snapshot_management/`)
Explains how to work with snapshots for efficient synchronization of large datasets.

### 4. Batch Operations (`04_batch_operations/`)
Shows the performance benefits of batch API with UUIDv7 ordering.

### 5. Error Handling (`05_error_handling/`)
Covers retry strategies, timeout handling, and graceful degradation.

## Running Examples

```bash
# Start the server
cd ..
go run cmd/server/main.go

# Run an example
cd sdk/examples/01_basic_sync
go run main.go
```

## UUIDv7 Optimization Benefits

This SDK leverages UUIDv7's chronological ordering for:

1. **Efficient Batch Retrieval**: Fetch multiple versions in a single request
2. **Natural Ordering**: No need for explicit parent-child relationships
3. **Range Queries**: Efficiently query versions within time ranges
4. **Simplified Conflicts**: Detect conflicts using simple UUID comparison

## Best Practices

1. **Use SyncManager for Most Cases**: It handles retries and conflicts automatically
2. **Batch Operations**: Use `GetVersionsBatch` for retrieving multiple versions
3. **Handle Snapshot Requests**: Respond to high urgency snapshot requests promptly
4. **Configure Timeouts**: Set appropriate timeouts based on your network conditions
5. **Error Handling**: Always check errors and implement graceful degradation

## Performance Tips

- **Batch Size**: Use batch sizes of 100-1000 versions for optimal performance
- **Snapshot Frequency**: Balance between snapshot size and incremental changes
- **Connection Pooling**: Reuse HTTP clients across requests
- **Concurrent Syncs**: Use separate client IDs for independent data streams

## API Reference

### Types

```go
// Version status codes
type VersionStatus int
const (
    VersionStatusSuccess
    VersionStatusNotFound
    VersionStatusGone
)

// Add version status codes
type AddVersionStatus int
const (
    AddVersionStatusOK
    AddVersionStatusExpectedParent
)

// Snapshot urgency levels
type SnapshotUrgency int
const (
    SnapshotUrgencyNone
    SnapshotUrgencyLow
    SnapshotUrgencyHigh
)
```

### Error Handling

The SDK returns standard Go errors. Common error scenarios:

- Network errors (connection refused, timeout)
- Server errors (404 Not Found, 409 Conflict)
- Context cancellation (`context.Canceled`)
- Timeout (`context.DeadlineExceeded`)

## Contributing

Contributions are welcome! Please ensure:

1. Tests pass: `go test ./...`
2. Code is formatted: `go fmt ./...`
3. Examples are updated if adding features

## License

See the main repository LICENSE file.