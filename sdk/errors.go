package sdk

import (
	"errors"
	"fmt"
	"net/http"
)

// Sentinel errors for programmatic error handling via errors.Is().
var (
	// ErrConflict indicates a version conflict (HTTP 409).
	ErrConflict = errors.New("conflict")

	// ErrNotFound indicates the requested resource was not found (HTTP 404).
	ErrNotFound = errors.New("not found")

	// ErrGone indicates the requested resource is no longer available (HTTP 410).
	ErrGone = errors.New("gone")

	// ErrServerError indicates a server-side error (HTTP 5xx).
	ErrServerError = errors.New("server error")

	// ErrRequestFailed indicates a client-side request failure (HTTP 4xx, excluding 404/409/410).
	ErrRequestFailed = errors.New("request failed")
)

// APIError wraps an HTTP error response with status code and body.
type APIError struct {
	StatusCode int
	Body       string
	Err        error
}

func (e *APIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, e.Body)
}

func (e *APIError) Unwrap() error {
	return e.Err
}

// newAPIError creates an APIError that wraps the appropriate sentinel error.
func newAPIError(statusCode int, body string) *APIError {
	var sentinel error
	switch {
	case statusCode == http.StatusNotFound:
		sentinel = ErrNotFound
	case statusCode == http.StatusConflict:
		sentinel = ErrConflict
	case statusCode == http.StatusGone:
		sentinel = ErrGone
	case statusCode >= http.StatusInternalServerError:
		sentinel = ErrServerError
	default:
		sentinel = ErrRequestFailed
	}

	return &APIError{
		StatusCode: statusCode,
		Body:       body,
		Err:        sentinel,
	}
}
