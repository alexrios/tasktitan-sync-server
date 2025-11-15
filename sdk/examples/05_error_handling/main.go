// Error Handling and Retry Example
// Shows how to handle various error scenarios and configure retry behavior
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/alexrios/tasktitan-sync-server/sdk"
	"github.com/google/uuid"
)

func main() {
	fmt.Println("=== Error Handling and Retry Example ===\n")

	// Example 1: Network errors and automatic retries
	fmt.Println("Example 1: Handling network errors with retries")

	clientID, _ := uuid.NewV7()

	// Create client with custom HTTP client for timeout simulation
	httpClient := &http.Client{
		Timeout: 2 * time.Second, // Short timeout for demonstration
	}

	client := sdk.NewClient("http://localhost:8080", clientID).
		WithHTTPClient(httpClient)

	// Configure aggressive retry for demonstration
	retryConfig := sdk.RetryConfig{
		MaxRetries:     5,
		InitialBackoff: 100 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		BackoffFactor:  1.5,
	}

	syncManager := sdk.NewSyncManager(client).
		WithRetryConfig(retryConfig)

	ctx := context.Background()

	// Attempt operation that might fail
	fmt.Println("  Attempting to push version (with retry on failure)...")
	result, err := syncManager.PushVersion(ctx, []byte("test data"))

	if err != nil {
		fmt.Printf("  ✗ Failed after retries: %v\n", err)

		// Check error type
		if errors.Is(err, context.DeadlineExceeded) {
			fmt.Println("  Error type: Timeout")
		} else {
			fmt.Println("  Error type: Connection/Network")
		}
	} else {
		fmt.Printf("  ✓ Success: %s\n\n", result.VersionID)
	}

	// Example 2: Handling server errors
	fmt.Println("Example 2: Server error responses")

	// Try to get versions for non-existent client
	nonExistentClient, _ := uuid.NewV7()
	badClient := sdk.NewClient("http://localhost:8080", nonExistentClient)

	_, err = badClient.GetVersionsBatch(ctx, sdk.NilVersionID, 10)
	if err != nil {
		fmt.Printf("  Expected error for non-existent client: %v\n\n", err)
	}

	// Example 3: Conflict resolution with exponential backoff
	fmt.Println("Example 3: Conflict resolution with exponential backoff")

	// Create two managers simulating concurrent clients
	client1ID, _ := uuid.NewV7()
	client1 := sdk.NewClient("http://localhost:8080", client1ID)
	manager1 := sdk.NewSyncManager(client1)

	client2ID, _ := uuid.NewV7()
	client2 := sdk.NewClient("http://localhost:8080", client2ID)
	manager2 := sdk.NewSyncManager(client2)

	// Both sync to same point
	manager1.FullSync(ctx)
	manager2.FullSync(ctx)

	// Create conflicting changes
	fmt.Println("  Creating concurrent changes...")

	// Push from client1
	manager1.PushVersion(ctx, []byte("change from client 1"))

	// Client2 tries to push without syncing (will retry)
	start := time.Now()
	result2, err := manager2.PushVersion(ctx, []byte("change from client 2"))
	elapsed := time.Since(start)

	if err != nil {
		fmt.Printf("  ✗ Client 2 failed: %v\n", err)
	} else {
		fmt.Printf("  ✓ Client 2 succeeded after %.2f seconds\n", elapsed.Seconds())
		fmt.Printf("    Final version: %s\n\n", result2.VersionID)
	}

	// Example 4: Context cancellation
	fmt.Println("Example 4: Context cancellation handling")

	// Create a context with timeout
	shortCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()

	fmt.Println("  Starting operation with 50ms timeout...")
	_, err = syncManager.PullChanges(shortCtx)

	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			fmt.Println("  ✓ Operation correctly cancelled on timeout\n")
		} else {
			fmt.Printf("  Other error: %v\n\n", err)
		}
	}

	// Example 5: Graceful degradation
	fmt.Println("Example 5: Graceful degradation strategies")

	// Create a robust sync function
	robustSync := func(ctx context.Context, manager *sdk.SyncManager) error {
		// Try full sync first
		fmt.Println("  Attempting full sync...")
		result, err := manager.FullSync(ctx)
		if err == nil {
			fmt.Printf("  ✓ Full sync successful (%d versions)\n", len(result.NewVersions))
			return nil
		}

		fmt.Printf("  ⚠ Full sync failed: %v\n", err)

		// Fallback: Try to at least get snapshot
		fmt.Println("  Fallback: Trying snapshot only...")
		snapshot, err := manager.PullSnapshot(ctx)
		if err == nil && snapshot != nil {
			fmt.Printf("  ✓ Got snapshot at version %s\n", snapshot.VersionID)
			return nil
		}

		if err != nil {
			fmt.Printf("  ⚠ Snapshot failed: %v\n", err)
		}

		// Last resort: Try incremental sync
		fmt.Println("  Fallback: Trying incremental sync...")
		changes, err := manager.PullChanges(ctx)
		if err == nil {
			fmt.Printf("  ✓ Got %d incremental changes\n", len(changes.NewVersions))
			return nil
		}

		return fmt.Errorf("all sync methods failed: %w", err)
	}

	// Execute robust sync
	if err := robustSync(ctx, syncManager); err != nil {
		log.Printf("Failed to sync with any method: %v", err)
	}

	// Example 6: Custom error handling
	fmt.Println("\nExample 6: Custom error handling patterns")

	// Wrapper for operations with logging
	safeOperation := func(name string, operation func() error) {
		fmt.Printf("  Executing: %s\n", name)

		defer func() {
			if r := recover(); r != nil {
				fmt.Printf("    ✗ Panic recovered: %v\n", r)
			}
		}()

		start := time.Now()
		err := operation()
		elapsed := time.Since(start)

		if err != nil {
			fmt.Printf("    ✗ Failed after %v: %v\n", elapsed, err)

			// Log error details
			switch {
			case errors.Is(err, context.Canceled):
				fmt.Println("      Type: Cancelled by user")
			case errors.Is(err, context.DeadlineExceeded):
				fmt.Println("      Type: Timeout")
			default:
				fmt.Println("      Type: General error")
			}
		} else {
			fmt.Printf("    ✓ Success in %v\n", elapsed)
		}
	}

	// Use the safe wrapper
	safeOperation("Push test version", func() error {
		_, err := syncManager.PushVersion(ctx, []byte("safe test"))
		return err
	})

	safeOperation("Pull latest changes", func() error {
		_, err := syncManager.PullChanges(ctx)
		return err
	})

	fmt.Println("\n=== Error Handling Best Practices ===")
	fmt.Println("1. Always check errors returned from SDK methods")
	fmt.Println("2. Use context for cancellation and timeouts")
	fmt.Println("3. Configure appropriate retry settings for your use case")
	fmt.Println("4. Implement graceful degradation for critical paths")
	fmt.Println("5. Log errors with context for debugging")
	fmt.Println("6. Use SyncManager for automatic retry and conflict resolution")
}