package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/alexrios/tasktitan-sync-server/internal/core"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
)

// Content types
const (
	HistorySegmentContentType = "application/vnd.taskchampion.history-segment"
	SnapshotContentType       = "application/vnd.taskchampion.snapshot"
)

// Headers
const (
	ClientIDHeader        = "X-Client-Id"
	VersionIDHeader       = "X-Version-Id"
	ParentVersionIDHeader = "X-Parent-Version-Id"
	SnapshotRequestHeader = "X-Snapshot-Request"
)

// Config holds server configuration
type Config struct {
	// CreateClients enables automatic client creation on first request
	CreateClients bool

	// ClientIDAllowlist restricts access to specific client UUIDs
	// If nil, all clients are allowed
	ClientIDAllowlist map[uuid.UUID]bool

	// MaxBodySize is the maximum request body size in bytes
	MaxBodySize int64

	// RequestTimeout is the HTTP handler timeout
	RequestTimeout time.Duration

	// BatchDefaultLimit is the default number of versions returned per batch request
	BatchDefaultLimit int

	// BatchMaxLimit is the maximum number of versions returned per batch request
	BatchMaxLimit int
}

// DefaultConfig returns the default server configuration
func DefaultConfig() Config {
	return Config{
		CreateClients:     true,
		ClientIDAllowlist: nil,
		MaxBodySize:       100 * 1024 * 1024, // 100MB
		RequestTimeout:    60 * time.Second,
		BatchDefaultLimit: 100,
		BatchMaxLimit:     1000,
	}
}

// Server is the HTTP server
type Server struct {
	config     Config
	coreServer *core.Server
	storage    core.Storage
	router     chi.Router
}

// New creates a new HTTP server
func New(config Config, coreServer *core.Server, opts ...Option) *Server {
	s := &Server{
		config:     config,
		coreServer: coreServer,
	}
	for _, opt := range opts {
		opt(s)
	}
	s.router = s.setupRouter()
	return s
}

// Option configures the HTTP server.
type Option func(*Server)

// WithStorage sets the storage backend, enabling the /health endpoint
// to check database connectivity.
func WithStorage(storage core.Storage) Option {
	return func(s *Server) {
		s.storage = storage
	}
}

// setupRouter configures the router with all middleware and routes
func (s *Server) setupRouter() chi.Router {
	r := chi.NewRouter()

	// Middleware stack
	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(s.structuredLogger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(s.config.RequestTimeout))
	r.Use(s.noCacheMiddleware)
	r.Use(s.securityHeadersMiddleware)

	// Health check endpoints
	r.Get("/", s.handleIndex)
	r.Get("/health", s.handleHealth)

	// API routes (v1)
	r.Route("/v1/client", func(r chi.Router) {
		r.Get("/get-child-version/{parent_version_id}", s.handleGetChildVersion)
		r.Get("/get-versions-batch/{after_version_id}", s.handleGetVersionsBatch)
		r.Post("/add-version/{parent_version_id}", s.handleAddVersion)
		r.Post("/add-snapshot/{version_id}", s.handleAddSnapshot)
		r.Get("/snapshot", s.handleGetSnapshot)
	})

	return r
}

// ServeHTTP implements http.Handler
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.router.ServeHTTP(w, r)
}

// noCacheMiddleware adds headers to prevent caching
func (s *Server) noCacheMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate")
		w.Header().Set("Pragma", "no-cache")
		w.Header().Set("Expires", "0")
		next.ServeHTTP(w, r)
	})
}

// structuredLogger logs each request with slog
func (s *Server) structuredLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(rec, r)

		slog.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.statusCode,
			"latency_ms", time.Since(start).Milliseconds(),
			"client_id", r.Header.Get(ClientIDHeader),
			"request_id", middleware.GetReqID(r.Context()),
		)
	})
}

// statusRecorder wraps http.ResponseWriter to capture the status code.
type statusRecorder struct {
	http.ResponseWriter
	statusCode int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.statusCode = code
	r.ResponseWriter.WriteHeader(code)
}

// securityHeadersMiddleware adds standard security headers
func (s *Server) securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// getClientID extracts and validates the client ID from headers
func (s *Server) getClientID(r *http.Request) (core.ClientID, error) {
	clientIDStr := r.Header.Get(ClientIDHeader)
	if clientIDStr == "" {
		return core.ClientID{}, fmt.Errorf("missing %s header", ClientIDHeader)
	}

	clientID, err := uuid.Parse(clientIDStr)
	if err != nil {
		return core.ClientID{}, fmt.Errorf("invalid %s header: %w", ClientIDHeader, err)
	}

	// Check allowlist if configured
	if s.config.ClientIDAllowlist != nil {
		if !s.config.ClientIDAllowlist[clientID] {
			return core.ClientID{}, fmt.Errorf("client ID not in allowlist")
		}
	}

	return core.ClientID(clientID), nil
}

// handleIndex returns basic server information
func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, "TaskChampion Sync Server\n")
}

// handleHealth checks server and storage health
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	status := struct {
		Status  string `json:"status"`
		Storage string `json:"storage"`
	}{
		Status:  "ok",
		Storage: "ok",
	}

	if s.storage == nil {
		status.Storage = "not configured"
	} else if checker, ok := s.storage.(core.HealthChecker); ok {
		if err := checker.Ping(r.Context()); err != nil {
			status.Status = "degraded"
			status.Storage = "unreachable"
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			if err := json.NewEncoder(w).Encode(status); err != nil {
				slog.Error("error encoding health response", "error", err)
			}
			return
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(status); err != nil {
		slog.Error("error encoding health response", "error", err)
	}
}

// handleGetChildVersion handles GET /v1/client/get-child-version/{parent_version_id}
func (s *Server) handleGetChildVersion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Extract client ID
	clientID, err := s.getClientID(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Extract parent version ID from URL
	parentVersionIDStr := chi.URLParam(r, "parent_version_id")
	parentVersionID, err := uuid.Parse(parentVersionIDStr)
	if err != nil {
		http.Error(w, "invalid parent_version_id", http.StatusBadRequest)
		return
	}

	// Call core server
	result, err := s.coreServer.GetChildVersion(ctx, clientID, core.VersionID(parentVersionID))
	if err != nil {
		s.handleError(w, err)
		return
	}

	// Handle result
	switch result.Status {
	case core.GetVersionNotFound:
		http.Error(w, "not found", http.StatusNotFound)
	case core.GetVersionGone:
		http.Error(w, "gone", http.StatusGone)
	case core.GetVersionSuccess:
		w.Header().Set("Content-Type", HistorySegmentContentType)
		w.Header().Set(VersionIDHeader, result.VersionID.String())
		w.Header().Set(ParentVersionIDHeader, result.ParentVersionID.String())
		w.WriteHeader(http.StatusOK)
		if _, err := w.Write(result.HistorySegment); err != nil {
			slog.Error("error writing response", "error", err)
		}
	}
}

// handleGetVersionsBatch handles GET /v1/client/get-versions-batch/{after_version_id}
func (s *Server) handleGetVersionsBatch(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Extract client ID
	clientID, err := s.getClientID(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Extract after_version_id from URL
	afterVersionIDStr := chi.URLParam(r, "after_version_id")
	afterVersionID, err := uuid.Parse(afterVersionIDStr)
	if err != nil {
		http.Error(w, "invalid after_version_id", http.StatusBadRequest)
		return
	}

	// Get limit from query param
	limit := s.config.BatchDefaultLimit
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err == nil {
			limit = parsedLimit
			if limit > s.config.BatchMaxLimit {
				limit = s.config.BatchMaxLimit
			}
			if limit < 1 {
				limit = 1
			}
		}
	}

	// Get versions using the batch method
	versions, err := s.coreServer.GetVersionsBatch(ctx, clientID, core.VersionID(afterVersionID), limit)
	if err != nil {
		s.handleError(w, err)
		return
	}

	// Convert to JSON response format
	type versionResponse struct {
		VersionID      string `json:"version_id"`
		HistorySegment []byte `json:"history_segment"`
	}

	var response []versionResponse
	for _, v := range versions {
		response = append(response, versionResponse{
			VersionID:      v.VersionID.String(),
			HistorySegment: v.HistorySegment,
		})
	}

	// Return JSON response
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		slog.Error("error encoding response", "error", err)
	}
}

// handleAddVersion handles POST /v1/client/add-version/{parent_version_id}
func (s *Server) handleAddVersion(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Check content type
	if r.Header.Get("Content-Type") != HistorySegmentContentType {
		http.Error(w, "invalid content-type", http.StatusBadRequest)
		return
	}

	// Extract client ID
	clientID, err := s.getClientID(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Extract parent version ID from URL
	parentVersionIDStr := chi.URLParam(r, "parent_version_id")
	parentVersionID, err := uuid.Parse(parentVersionIDStr)
	if err != nil {
		http.Error(w, "invalid parent_version_id", http.StatusBadRequest)
		return
	}

	// Read body with size limit
	limitedReader := http.MaxBytesReader(w, r.Body, s.config.MaxBodySize)
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}

	if len(body) == 0 {
		http.Error(w, "empty body", http.StatusBadRequest)
		return
	}

	// Try to add version (with auto-create client if enabled)
	const maxCreateRetries = 1
	createRetries := 0
	for {
		result, urgency, err := s.coreServer.AddVersion(ctx, clientID, core.VersionID(parentVersionID), body)

		// Handle auto-create client
		if errors.Is(err, core.ErrNoSuchClient) && s.config.CreateClients {
			if createRetries >= maxCreateRetries {
				s.handleError(w, err)
				return
			}
			createRetries++
			// Create client and retry
			if err := s.createClient(ctx, clientID); err != nil {
				s.handleError(w, err)
				return
			}
			continue
		}

		if err != nil {
			s.handleError(w, err)
			return
		}

		// Handle result
		switch result.Status {
		case core.AddVersionOk:
			w.Header().Set(VersionIDHeader, result.VersionID.String())

			// Add snapshot urgency header if needed
			switch urgency {
			case core.SnapshotLow:
				w.Header().Set(SnapshotRequestHeader, "urgency=low")
			case core.SnapshotHigh:
				w.Header().Set(SnapshotRequestHeader, "urgency=high")
			case core.SnapshotNone:
			}

			w.WriteHeader(http.StatusOK)
			return

		case core.AddVersionExpectedParent:
			w.Header().Set(ParentVersionIDHeader, result.ExpectedParentID.String())
			w.WriteHeader(http.StatusConflict)
			return
		}
	}
}

// handleAddSnapshot handles POST /v1/client/add-snapshot/{version_id}
func (s *Server) handleAddSnapshot(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Check content type
	if r.Header.Get("Content-Type") != SnapshotContentType {
		http.Error(w, "invalid content-type", http.StatusBadRequest)
		return
	}

	// Extract client ID
	clientID, err := s.getClientID(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Extract version ID from URL
	versionIDStr := chi.URLParam(r, "version_id")
	versionID, err := uuid.Parse(versionIDStr)
	if err != nil {
		http.Error(w, "invalid version_id", http.StatusBadRequest)
		return
	}

	// Read body with size limit
	limitedReader := http.MaxBytesReader(w, r.Body, s.config.MaxBodySize)
	body, err := io.ReadAll(limitedReader)
	if err != nil {
		http.Error(w, "request too large", http.StatusRequestEntityTooLarge)
		return
	}

	if len(body) == 0 {
		http.Error(w, "empty body", http.StatusBadRequest)
		return
	}

	// Add snapshot
	err = s.coreServer.AddSnapshot(ctx, clientID, core.VersionID(versionID), body)
	if err != nil {
		s.handleError(w, err)
		return
	}

	w.WriteHeader(http.StatusOK)
}

// handleGetSnapshot handles GET /v1/client/snapshot
func (s *Server) handleGetSnapshot(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Extract client ID
	clientID, err := s.getClientID(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Get snapshot
	versionID, data, err := s.coreServer.GetSnapshot(ctx, clientID)
	if err != nil {
		s.handleError(w, err)
		return
	}

	if versionID == nil || data == nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}

	// Return snapshot
	w.Header().Set("Content-Type", SnapshotContentType)
	w.Header().Set(VersionIDHeader, versionID.String())
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(data); err != nil {
		slog.Error("error writing response", "error", err)
	}
}

// createClient creates a new client with NIL version
func (s *Server) createClient(ctx context.Context, clientID core.ClientID) error {
	return s.coreServer.CreateClient(ctx, clientID)
}

// handleError converts core errors to appropriate HTTP responses
func (s *Server) handleError(w http.ResponseWriter, err error) {
	slog.Error("handler error", "error", err)

	switch {
	case errors.Is(err, core.ErrNoSuchClient):
		http.Error(w, "client not found", http.StatusNotFound)
	case errors.Is(err, core.ErrVersionMismatch):
		http.Error(w, "version conflict", http.StatusConflict)
	default:
		http.Error(w, "internal server error", http.StatusInternalServerError)
	}
}
