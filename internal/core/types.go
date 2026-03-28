package core

import (
	"bytes"
	"encoding/binary"
	"time"

	"github.com/google/uuid"
)

// NilVersionID represents the nil UUID (00000000-0000-0000-0000-000000000000)
var NilVersionID = uuid.Nil

// ClientID is a UUID identifying a client
type ClientID uuid.UUID

// String returns the string representation of the ClientID
func (c ClientID) String() string {
	return uuid.UUID(c).String()
}

// VersionID is a UUID identifying a version
type VersionID uuid.UUID

// String returns the string representation of the VersionID
func (v VersionID) String() string {
	return uuid.UUID(v).String()
}

// IsNil returns true if this is the nil version ID
func (v VersionID) IsNil() bool {
	return uuid.UUID(v) == uuid.Nil
}

// Compare compares two VersionIDs using byte ordering.
// Returns -1 if v < other, 0 if v == other, 1 if v > other.
// UUIDv7 bytes are naturally ordered chronologically.
func (v VersionID) Compare(other VersionID) int {
	a := uuid.UUID(v)
	b := uuid.UUID(other)
	return bytes.Compare(a[:], b[:])
}

// GetTimestamp extracts the Unix timestamp from a UUIDv7.
// UUIDv7 stores a 48-bit Unix timestamp in milliseconds in its first 6 bytes.
// This function returns the embedded timestamp as a time.Time value.
// If the UUID is nil or not a valid UUIDv7, it returns the zero time.
func (v VersionID) GetTimestamp() time.Time {
	if v.IsNil() {
		return time.Time{}
	}

	u := uuid.UUID(v)
	// The first 48 bits (6 bytes) contain the Unix timestamp in milliseconds
	// We need to extract these bits and convert to int64
	var timestampMs int64

	// Create a byte slice with leading zeros for the full 64-bit value
	timestampBytes := make([]byte, 8)
	copy(timestampBytes[2:], u[0:6]) // Copy the 6 timestamp bytes

	// Convert to uint64 and then to int64
	timestampMs = int64(binary.BigEndian.Uint64(timestampBytes))

	return time.UnixMilli(timestampMs)
}

// CreateUUIDv7LowerBound creates a UUIDv7 lower bound for a given time.
// This is useful for range queries to find all versions created after a specific time.
// The returned UUID has the timestamp set to the given time, with all random bits set to zero.
func CreateUUIDv7LowerBound(t time.Time) uuid.UUID {
	timestampMs := uint64(t.UnixMilli())
	var u [16]byte

	// Set first 48 bits to timestamp (6 bytes)
	// We need to put the 48-bit timestamp in the first 6 bytes
	timestampBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(timestampBytes, timestampMs)
	copy(u[0:6], timestampBytes[2:]) // Skip the first 2 bytes (they're zeros for a 48-bit value)

	// Set version bits (0111 = version 7) at bits 48-51
	// This is the high nibble of byte 6
	u[6] = (u[6] & 0x0F) | 0x70

	// Set variant bits (10 = RFC 4122 variant) at bits 64-65
	// This is bits 6-7 of byte 8
	u[8] = (u[8] & 0x3F) | 0x80

	// Rest of the bytes remain zero (lower bound)

	return uuid.UUID(u)
}

// HistorySegment is an opaque binary blob representing task changes
type HistorySegment []byte

// Client represents a sync client
type Client struct {
	LatestVersionID VersionID
	Snapshot        *Snapshot
}

// Snapshot represents a point-in-time snapshot of client data
type Snapshot struct {
	VersionID     VersionID
	Timestamp     time.Time
	VersionsSince uint32
}

// Version represents a version in the version chain
// With UUIDv7, ordering is implicit in VersionID, so ParentVersionID is not needed
type Version struct {
	VersionID      VersionID
	HistorySegment HistorySegment
}

// GetVersionStatus represents the status of a GetChildVersion operation
type GetVersionStatus int

const (
	// GetVersionNotFound indicates the requested version does not exist
	GetVersionNotFound GetVersionStatus = iota
	// GetVersionGone indicates the version existed but has been expired/deleted
	GetVersionGone
	// GetVersionSuccess indicates the version was found
	GetVersionSuccess
)

// GetVersionResult is the result of a GetChildVersion operation
type GetVersionResult struct {
	Status          GetVersionStatus
	VersionID       VersionID      // Only valid when Status == GetVersionSuccess
	ParentVersionID VersionID      // Only valid when Status == GetVersionSuccess
	HistorySegment  HistorySegment // Only valid when Status == GetVersionSuccess
}

// AddVersionStatus represents the status of an AddVersion operation
type AddVersionStatus int

const (
	// AddVersionOk indicates the version was successfully added
	AddVersionOk AddVersionStatus = iota
	// AddVersionExpectedParent indicates a conflict - parent doesn't match
	AddVersionExpectedParent
)

// AddVersionResult is the result of an AddVersion operation
type AddVersionResult struct {
	Status           AddVersionStatus
	VersionID        VersionID // The added version ID (valid when Status == AddVersionOk)
	ExpectedParentID VersionID // The expected parent (valid when Status == AddVersionExpectedParent)
}

// SnapshotUrgency represents how urgently a snapshot is needed
type SnapshotUrgency int

const (
	// SnapshotNone indicates no snapshot is needed
	SnapshotNone SnapshotUrgency = iota
	// SnapshotLow indicates a snapshot would be helpful
	SnapshotLow
	// SnapshotHigh indicates a snapshot is urgently needed
	SnapshotHigh
)

// String returns the string representation of SnapshotUrgency
func (u SnapshotUrgency) String() string {
	switch u {
	case SnapshotNone:
		return "none"
	case SnapshotLow:
		return "low"
	case SnapshotHigh:
		return "high"
	default:
		return "none"
	}
}

// ForDays calculates snapshot urgency based on days elapsed
func (u SnapshotUrgency) ForDays(config ServerConfig, days int64) SnapshotUrgency {
	if days >= config.SnapshotDays*3/2 {
		return SnapshotHigh
	} else if days >= config.SnapshotDays {
		return SnapshotLow
	}
	return SnapshotNone
}

// ForVersions calculates snapshot urgency based on versions elapsed
func (u SnapshotUrgency) ForVersions(config ServerConfig, versions uint32) SnapshotUrgency {
	if versions >= config.SnapshotVersions*3/2 {
		return SnapshotHigh
	} else if versions >= config.SnapshotVersions {
		return SnapshotLow
	}
	return SnapshotNone
}

// Max returns the higher urgency of the two
func (u SnapshotUrgency) Max(other SnapshotUrgency) SnapshotUrgency {
	return max(u, other)
}

// ServerConfig holds server configuration
type ServerConfig struct {
	SnapshotDays     int64  // Number of days before requesting a snapshot
	SnapshotVersions uint32 // Number of versions before requesting a snapshot
}

// DefaultServerConfig returns the default server configuration
func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		SnapshotDays:     14,
		SnapshotVersions: 100,
	}
}
