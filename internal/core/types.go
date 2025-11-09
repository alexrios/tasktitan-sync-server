package core

import (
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
type Version struct {
	VersionID       VersionID
	ParentVersionID VersionID
	HistorySegment  HistorySegment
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
	if u > other {
		return u
	}
	return other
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
