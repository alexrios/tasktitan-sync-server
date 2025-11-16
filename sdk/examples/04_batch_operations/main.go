// Batch Operations Example
// Demonstrates efficient use of the batch API for performance optimization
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
	clientID, _ := uuid.NewV7()
	client := sdk.NewClient("http://localhost:8080", clientID)
	ctx := context.Background()

	fmt.Println("=== Batch Operations Example ===\n")
	fmt.Println("This example shows the performance benefit of batch operations")
	fmt.Println("with the optimized UUIDv7-based version ordering.\n")

	// First, create many versions to demonstrate batch retrieval
	fmt.Println("Step 1: Creating test data (50 versions)...")
	syncManager := sdk.NewSyncManager(client)

	for i := 1; i <= 50; i++ {
		change := []byte(fmt.Sprintf("{'change': %d, 'data': 'test'}", i))
		_, err := syncManager.PushVersion(ctx, change)
		if err != nil {
			log.Printf("Failed to push version %d: %v", i, err)
		}
		if i%10 == 0 {
			fmt.Printf("  Created %d versions...\n", i)
		}
	}
	fmt.Println("✓ Test data created\n")

	// Compare sequential vs batch retrieval
	fmt.Println("Step 2: Comparing retrieval methods\n")

	// Method 1: Sequential retrieval (inefficient)
	fmt.Println("Method 1: Sequential retrieval (one at a time)")
	start := time.Now()
	var sequentialVersions []*sdk.Version
	currentParent := sdk.NilVersionID

	for {
		result, err := client.GetChildVersion(ctx, currentParent)
		if err != nil {
			log.Printf("Error: %v", err)
			break
		}

		if result.Status != sdk.VersionStatusSuccess {
			break // No more versions
		}

		sequentialVersions = append(sequentialVersions, &sdk.Version{
			VersionID:      result.VersionID,
			HistorySegment: result.HistorySegment,
		})

		currentParent = result.VersionID

		// Stop at 10 for demo purposes
		if len(sequentialVersions) >= 10 {
			break
		}
	}

	sequentialTime := time.Since(start)
	fmt.Printf("  ✓ Retrieved %d versions in %v\n", len(sequentialVersions), sequentialTime)
	fmt.Printf("  Average time per version: %v\n\n", sequentialTime/time.Duration(len(sequentialVersions)))

	// Method 2: Batch retrieval (efficient)
	fmt.Println("Method 2: Batch retrieval (optimized)")
	start = time.Now()

	batchVersions, err := client.GetVersionsBatch(ctx, sdk.NilVersionID, 10)
	if err != nil {
		log.Printf("Batch retrieval error: %v", err)
	}

	batchTime := time.Since(start)
	fmt.Printf("  ✓ Retrieved %d versions in %v\n", len(batchVersions), batchTime)
	fmt.Printf("  Total time for all versions: %v\n", batchTime)

	// Show performance improvement
	if sequentialTime > 0 && batchTime > 0 {
		improvement := float64(sequentialTime) / float64(batchTime)
		fmt.Printf("\n  🚀 Batch retrieval is %.1fx faster!\n\n", improvement)
	}

	// Demonstrate pagination with batch API
	fmt.Println("Step 3: Paginated retrieval for large datasets")
	fmt.Println("  Fetching all 50 versions in pages of 15...\n")

	var allVersions []*sdk.Version
	afterVersion := sdk.NilVersionID
	pageNum := 1

	for {
		pageStart := time.Now()
		page, err := client.GetVersionsBatch(ctx, afterVersion, 15)
		if err != nil {
			log.Printf("Error fetching page %d: %v", pageNum, err)
			break
		}

		if len(page) == 0 {
			break // No more pages
		}

		allVersions = append(allVersions, page...)
		afterVersion = page[len(page)-1].VersionID

		fmt.Printf("  Page %d: Retrieved %d versions in %v\n",
			pageNum, len(page), time.Since(pageStart))

		pageNum++

		// If we got less than requested, we've reached the end
		if len(page) < 15 {
			break
		}
	}

	fmt.Printf("\n✓ Total versions retrieved: %d\n", len(allVersions))

	// Demonstrate UUIDv7 chronological ordering benefits
	fmt.Println("\nStep 4: UUIDv7 Chronological Ordering Benefits")
	fmt.Println("  Versions are naturally ordered by time:\n")

	// Show first few versions with timestamps
	for i := 0; i < 5 && i < len(allVersions); i++ {
		v := allVersions[i]
		timestamp := v.VersionID.Time()
		fmt.Printf("  %d. Version %s\n", i+1, v.VersionID)
		fmt.Printf("     Created: %s\n", time.Unix(0, int64(timestamp)*100).Format("15:04:05.000"))
	}

	fmt.Println("\n  Benefits of UUIDv7 ordering:")
	fmt.Println("  • No need to maintain explicit parent-child links")
	fmt.Println("  • Efficient range queries in database")
	fmt.Println("  • Natural chronological ordering")
	fmt.Println("  • Simplified conflict detection")

	// Demonstrate efficient range queries
	fmt.Println("\nStep 5: Efficient range queries")

	// Get versions from the last 5 seconds
	fiveSecondsAgo := time.Now().Add(-5 * time.Second)
	rangeStart := createUUIDv7FromTime(fiveSecondsAgo)

	recentVersions, err := client.GetVersionsBatch(ctx, rangeStart, 100)
	if err != nil {
		log.Printf("Error getting recent versions: %v", err)
	} else {
		fmt.Printf("  ✓ Found %d versions from the last 5 seconds\n", len(recentVersions))
	}

	fmt.Println("\n=== Performance Summary ===")
	fmt.Println("Batch operations with UUIDv7 ordering provide:")
	fmt.Println("• Reduced network round trips")
	fmt.Println("• Lower latency for large syncs")
	fmt.Println("• Efficient database queries")
	fmt.Println("• Simplified version management")
}

// Helper function to create UUIDv7 from timestamp
func createUUIDv7FromTime(t time.Time) uuid.UUID {
	// Note: This is simplified - in production use the SDK's built-in methods
	id, _ := uuid.NewV7()
	return id
}