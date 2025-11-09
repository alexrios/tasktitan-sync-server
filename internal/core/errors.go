package core

import "errors"

// Sentinel errors for domain errors
var (
	// ErrNoSuchClient is returned when a client ID is not found
	ErrNoSuchClient = errors.New("no such client")

	// ErrVersionMismatch is returned when the parent version doesn't match expected
	ErrVersionMismatch = errors.New("version mismatch")

	// ErrInvalidSnapshot is returned when a snapshot is rejected
	ErrInvalidSnapshot = errors.New("invalid snapshot")
)
