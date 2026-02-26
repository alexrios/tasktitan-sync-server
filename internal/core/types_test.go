package core

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestVersionID_GetTimestamp(t *testing.T) {
	t.Run("newly created UUIDv7", func(t *testing.T) {
		// Create a new UUIDv7 and test that its timestamp is close to now
		before := time.Now()
		uuidv7, err := uuid.NewV7()
		require.NoError(t, err)
		after := time.Now()

		vid := VersionID(uuidv7)
		extractedTime := vid.GetTimestamp()

		// The extracted time should be approximately between before and after
		// Note: UUIDv7 has millisecond precision, so we need to account for that
		beforeMs := before.UnixMilli()
		afterMs := after.UnixMilli()
		extractedMs := extractedTime.UnixMilli()

		assert.True(t, extractedMs >= beforeMs-1, // Allow 1ms tolerance for timing
			"extracted time %v should be after or equal to %v (with tolerance)", extractedTime, before)
		assert.True(t, extractedMs <= afterMs+1, // Allow 1ms tolerance for timing
			"extracted time %v should be before or equal to %v (with tolerance)", extractedTime, after)

		// Should be within 1 second of current time
		diff := time.Since(extractedTime).Abs()
		assert.Less(t, diff, time.Second, "extracted time should be within 1 second of now")
	})

	t.Run("nil version ID", func(t *testing.T) {
		vid := VersionID(uuid.Nil)
		extractedTime := vid.GetTimestamp()

		// Should return zero time for nil UUID
		assert.True(t, extractedTime.IsZero(), "nil UUID should return zero time")
	})

	t.Run("multiple UUIDs in sequence", func(t *testing.T) {
		// Create multiple UUIDv7s and verify they have increasing timestamps
		var vids []VersionID
		var timestamps []time.Time

		for range 5 {
			uuidv7, err := uuid.NewV7()
			require.NoError(t, err)

			vid := VersionID(uuidv7)
			vids = append(vids, vid)
			timestamps = append(timestamps, vid.GetTimestamp())

			// Small delay to ensure different timestamps
			time.Sleep(2 * time.Millisecond)
		}

		// Verify timestamps are in increasing order
		for i := 1; i < len(timestamps); i++ {
			assert.True(t, timestamps[i].After(timestamps[i-1]) || timestamps[i].Equal(timestamps[i-1]),
				"timestamp %d (%v) should be >= timestamp %d (%v)",
				i, timestamps[i], i-1, timestamps[i-1])
		}
	})

	t.Run("timestamp roundtrip", func(t *testing.T) {
		// Test that we can create a UUID with a specific time and extract it back
		testTime := time.Unix(1736938800, 0) // 2025-01-15 10:00:00 UTC

		// Create a UUID with this timestamp using our helper
		u := CreateUUIDv7LowerBound(testTime)
		vid := VersionID(u)
		extractedTime := vid.GetTimestamp()

		// Should match at millisecond precision
		assert.Equal(t, testTime.UnixMilli(), extractedTime.UnixMilli(),
			"roundtrip timestamp should match original")
	})
}

func TestCreateUUIDv7LowerBound(t *testing.T) {
	t.Run("creates valid UUIDv7 structure", func(t *testing.T) {
		testTime := time.Unix(1736938800, 0) // 2025-01-15 10:00:00 UTC
		u := CreateUUIDv7LowerBound(testTime)

		// Verify version bits (should be 0x7 at bits 48-51)
		version := (u[6] & 0xF0) >> 4
		assert.Equal(t, uint8(0x7), version, "version should be 7")

		// Verify variant bits (should be 10 binary at bits 64-65)
		variant := (u[8] & 0xC0) >> 6
		assert.Equal(t, uint8(0x2), variant, "variant should be 0x2 (10 in binary)")
	})

	t.Run("timestamp extraction matches input", func(t *testing.T) {
		testTime := time.Unix(1736938800, 0) // 2025-01-15 10:00:00 UTC
		u := CreateUUIDv7LowerBound(testTime)

		// Extract timestamp using our GetTimestamp method
		vid := VersionID(u)
		extractedTime := vid.GetTimestamp()

		// Should match the input time (at millisecond precision)
		assert.Equal(t, testTime.UnixMilli(), extractedTime.UnixMilli(),
			"extracted timestamp should match input")
	})

	t.Run("creates proper lower bound", func(t *testing.T) {
		testTime := time.Unix(1736938800, 0) // 2025-01-15 10:00:00 UTC
		lowerBound := CreateUUIDv7LowerBound(testTime)

		// Create a real UUIDv7 slightly after
		time.Sleep(10 * time.Millisecond)
		realUUID, err := uuid.NewV7()
		require.NoError(t, err)

		// The lower bound should be less than any UUID created after that time
		assert.True(t, lowerBound.String() < realUUID.String(),
			"lower bound %s should be less than real UUID %s",
			lowerBound, realUUID)
	})

	t.Run("ordering works correctly", func(t *testing.T) {
		time1 := time.Unix(1736938800, 0)   // 2025-01-15 10:00:00 UTC
		time2 := time.Unix(1736938860, 0)   // 2025-01-15 10:01:00 UTC
		time3 := time.Unix(1736938920, 0)   // 2025-01-15 10:02:00 UTC

		uuid1 := CreateUUIDv7LowerBound(time1)
		uuid2 := CreateUUIDv7LowerBound(time2)
		uuid3 := CreateUUIDv7LowerBound(time3)

		// UUIDs should be in chronological order
		assert.True(t, uuid1.String() < uuid2.String(),
			"uuid1 %s should be less than uuid2 %s", uuid1, uuid2)
		assert.True(t, uuid2.String() < uuid3.String(),
			"uuid2 %s should be less than uuid3 %s", uuid2, uuid3)
	})
}

func TestVersionIDCompare(t *testing.T) {
	earlier := VersionID(CreateUUIDv7LowerBound(time.Unix(1736938800, 0)))
	later := VersionID(CreateUUIDv7LowerBound(time.Unix(1736938860, 0)))

	tests := []struct {
		name string
		a    VersionID
		b    VersionID
		want int
	}{
		{"equal", earlier, earlier, 0},
		{"less than", earlier, later, -1},
		{"greater than", later, earlier, 1},
		{"nil vs non-nil", VersionID(uuid.Nil), earlier, -1},
		{"non-nil vs nil", earlier, VersionID(uuid.Nil), 1},
		{"both nil", VersionID(uuid.Nil), VersionID(uuid.Nil), 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.a.Compare(tt.b)
			assert.Equal(t, tt.want, got)
		})
	}
}

func TestUUIDv7Ordering(t *testing.T) {
	t.Run("UUIDv7s maintain chronological order", func(t *testing.T) {
		var uuids []uuid.UUID
		var vids []VersionID

		// Create several UUIDv7s with small delays
		for range 10 {
			u, err := uuid.NewV7()
			require.NoError(t, err)

			uuids = append(uuids, u)
			vids = append(vids, VersionID(u))

			// Small delay to ensure different timestamps
			time.Sleep(2 * time.Millisecond)
		}

		// Verify string ordering matches chronological order
		for i := 1; i < len(uuids); i++ {
			assert.True(t, uuids[i].String() > uuids[i-1].String(),
				"UUID %d should be greater than UUID %d", i, i-1)

			// Also verify timestamp ordering
			t1 := vids[i-1].GetTimestamp()
			t2 := vids[i].GetTimestamp()
			assert.True(t, t2.After(t1) || t2.Equal(t1),
				"timestamp %d should be >= timestamp %d", i, i-1)
		}
	})

	t.Run("can use UUIDv7 for range queries", func(t *testing.T) {
		// Create UUIDs at different times
		startTime := time.Now()
		time.Sleep(10 * time.Millisecond)

		var middleUUIDs []uuid.UUID
		for range 5 {
			u, err := uuid.NewV7()
			require.NoError(t, err)
			middleUUIDs = append(middleUUIDs, u)
			time.Sleep(2 * time.Millisecond)
		}

		time.Sleep(10 * time.Millisecond)
		endTime := time.Now()

		// Create bounds
		lowerBound := CreateUUIDv7LowerBound(startTime)
		upperBound := CreateUUIDv7LowerBound(endTime)

		// All middle UUIDs should be between bounds
		for _, u := range middleUUIDs {
			assert.True(t, u.String() > lowerBound.String(),
				"UUID %s should be greater than lower bound %s", u, lowerBound)
			assert.True(t, u.String() < upperBound.String(),
				"UUID %s should be less than upper bound %s", u, upperBound)
		}
	})
}