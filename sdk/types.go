package sdk

import "github.com/google/uuid"

// VersionStatus represents the status of a version retrieval
type VersionStatus int

const (
	// VersionStatusSuccess indicates the version was found
	VersionStatusSuccess VersionStatus = iota
	// VersionStatusNotFound indicates no child version exists yet
	VersionStatusNotFound
	// VersionStatusGone indicates versions exist but not with the given parent
	VersionStatusGone
)

// VersionResult represents the result of GetChildVersion
type VersionResult struct {
	Status         VersionStatus
	VersionID      uuid.UUID
	HistorySegment []byte
}

// Version represents a version in the chain
type Version struct {
	VersionID      uuid.UUID
	HistorySegment []byte
}

// AddVersionStatus represents the status of an AddVersion operation
type AddVersionStatus int

const (
	// AddVersionStatusOK indicates the version was added successfully
	AddVersionStatusOK AddVersionStatus = iota
	// AddVersionStatusExpectedParent indicates a different parent was expected
	AddVersionStatusExpectedParent
)

// SnapshotUrgency indicates how urgently a snapshot is needed
type SnapshotUrgency int

const (
	// SnapshotUrgencyNone indicates no snapshot is needed
	SnapshotUrgencyNone SnapshotUrgency = iota
	// SnapshotUrgencyLow indicates a snapshot would be helpful
	SnapshotUrgencyLow
	// SnapshotUrgencyHigh indicates a snapshot is urgently needed
	SnapshotUrgencyHigh
)

// AddVersionResult represents the result of AddVersion
type AddVersionResult struct {
	Status           AddVersionStatus
	VersionID        uuid.UUID
	ExpectedParentID uuid.UUID // Only set when Status == AddVersionStatusExpectedParent
	SnapshotUrgency  SnapshotUrgency
}

// Snapshot represents a snapshot
type Snapshot struct {
	VersionID uuid.UUID
	Data      []byte
}

// NilVersionID represents the initial version ID (all zeros)
var NilVersionID = uuid.Nil