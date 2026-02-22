package sdk

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestPullChanges_NoNewVersions(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]struct{}{})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	result, err := sm.PullChanges(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.NewVersions) != 0 {
		t.Errorf("expected 0 versions, got %d", len(result.NewVersions))
	}
	if result.LatestVersion != uuid.Nil {
		t.Errorf("expected nil version, got %s", result.LatestVersion)
	}
}

func TestPullChanges_MultiplePages(t *testing.T) {
	// Generate 150 versions to force 2 pages (100 + 50)
	allVersions := make([]uuid.UUID, 150)
	for i := range allVersions {
		allVersions[i] = uuid.New()
	}

	var callCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := callCount.Add(1)

		type vResp struct {
			VersionID      string `json:"version_id"`
			HistorySegment []byte `json:"history_segment"`
		}

		var resp []vResp
		if call == 1 {
			// First page: 100 versions
			for _, v := range allVersions[:100] {
				resp = append(resp, vResp{VersionID: v.String(), HistorySegment: []byte("seg")})
			}
		} else {
			// Second page: 50 versions
			for _, v := range allVersions[100:] {
				resp = append(resp, vResp{VersionID: v.String(), HistorySegment: []byte("seg")})
			}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	result, err := sm.PullChanges(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.NewVersions) != 150 {
		t.Errorf("expected 150 versions, got %d", len(result.NewVersions))
	}
	if result.LatestVersion != allVersions[149] {
		t.Errorf("expected latest version %s, got %s", allVersions[149], result.LatestVersion)
	}

	// Verify lastVersionID was updated
	if sm.GetLastVersion() != allVersions[149] {
		t.Errorf("expected lastVersionID to be updated to %s", allVersions[149])
	}
}

func TestPullChanges_ErrorPropagation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "server error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client).WithRetryConfig(RetryConfig{
		MaxRetries:     0,
		InitialBackoff: time.Millisecond,
		MaxBackoff:     time.Millisecond,
		BackoffFactor:  1,
	})

	_, err := sm.PullChanges(context.Background())
	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestPushVersion_Success(t *testing.T) {
	versionID := uuid.New()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Version-Id", versionID.String())
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	result, err := sm.PushVersion(context.Background(), []byte("history"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != AddVersionStatusOK {
		t.Errorf("expected AddVersionStatusOK, got %d", result.Status)
	}
	if sm.GetLastVersion() != versionID {
		t.Errorf("expected lastVersionID to be %s, got %s", versionID, sm.GetLastVersion())
	}
}

func TestPushVersion_ConflictThenSuccess(t *testing.T) {
	expectedParent := uuid.New()
	finalVersion := uuid.New()
	var callCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := callCount.Add(1)

		if strings.Contains(r.URL.Path, "add-version") {
			if call == 1 {
				// First attempt: conflict
				w.Header().Set("X-Parent-Version-Id", expectedParent.String())
				w.WriteHeader(http.StatusConflict)
				return
			}
			// Second attempt (after pull): success
			w.Header().Set("X-Version-Id", finalVersion.String())
			w.WriteHeader(http.StatusOK)
			return
		}

		if strings.Contains(r.URL.Path, "get-versions-batch") {
			// Pull returns some versions to get in sync
			type vResp struct {
				VersionID      string `json:"version_id"`
				HistorySegment []byte `json:"history_segment"`
			}
			resp := []vResp{
				{VersionID: expectedParent.String(), HistorySegment: []byte("seg")},
			}
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(resp)
			return
		}

		http.Error(w, "unexpected request", http.StatusBadRequest)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	result, err := sm.PushVersion(context.Background(), []byte("history"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != AddVersionStatusOK {
		t.Errorf("expected AddVersionStatusOK, got %d", result.Status)
	}
	if sm.GetLastVersion() != finalVersion {
		t.Errorf("expected lastVersionID to be %s, got %s", finalVersion, sm.GetLastVersion())
	}
}

func TestPushVersion_ContextCancellation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client).WithRetryConfig(RetryConfig{
		MaxRetries:     5,
		InitialBackoff: time.Second,
		MaxBackoff:     5 * time.Second,
		BackoffFactor:  2.0,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := sm.PushVersion(ctx, []byte("history"))
	if err == nil {
		t.Fatal("expected error due to context cancellation")
	}
}

func TestPushSnapshot_Success(t *testing.T) {
	versionID := uuid.New()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}

		body, _ := io.ReadAll(r.Body)
		if string(body) != "snapshot-data" {
			t.Errorf("expected body 'snapshot-data', got %q", body)
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)
	sm.SetLastVersion(versionID)

	err := sm.PushSnapshot(context.Background(), []byte("snapshot-data"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestPushSnapshot_NoVersion(t *testing.T) {
	client := NewClient("http://unused", uuid.New())
	sm := NewSyncManager(client)

	err := sm.PushSnapshot(context.Background(), []byte("data"))
	if err == nil {
		t.Fatal("expected error for no version to snapshot")
	}
}

func TestPullSnapshot_Success(t *testing.T) {
	versionID := uuid.New()
	snapshotData := []byte("snapshot-content")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Version-Id", versionID.String())
		w.Header().Set("Content-Type", "application/vnd.taskchampion.snapshot")
		w.WriteHeader(http.StatusOK)
		w.Write(snapshotData)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	snapshot, err := sm.PullSnapshot(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if snapshot == nil {
		t.Fatal("expected snapshot, got nil")
	}
	if snapshot.VersionID != versionID {
		t.Errorf("expected version ID %s, got %s", versionID, snapshot.VersionID)
	}
}

func TestPullSnapshot_NoSnapshot(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	snapshot, err := sm.PullSnapshot(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if snapshot != nil {
		t.Errorf("expected nil snapshot, got %v", snapshot)
	}
}

func TestFullSync_SnapshotThenPull(t *testing.T) {
	snapshotVersion := uuid.New()
	newVersion := uuid.New()
	var callCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := callCount.Add(1)

		if strings.Contains(r.URL.Path, "snapshot") {
			// Return snapshot
			w.Header().Set("X-Version-Id", snapshotVersion.String())
			w.Header().Set("Content-Type", "application/vnd.taskchampion.snapshot")
			w.WriteHeader(http.StatusOK)
			w.Write([]byte("snapshot-data"))
			return
		}

		if strings.Contains(r.URL.Path, "get-versions-batch") {
			type vResp struct {
				VersionID      string `json:"version_id"`
				HistorySegment []byte `json:"history_segment"`
			}

			var resp []vResp
			if call == 2 {
				// First batch call: one new version
				resp = []vResp{
					{VersionID: newVersion.String(), HistorySegment: []byte("seg")},
				}
			}

			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode(resp)
			return
		}

		http.Error(w, "unexpected", http.StatusBadRequest)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	result, err := sm.FullSync(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.NewVersions) != 1 {
		t.Errorf("expected 1 new version, got %d", len(result.NewVersions))
	}
	if result.LatestVersion != newVersion {
		t.Errorf("expected latest version %s, got %s", newVersion, result.LatestVersion)
	}
}

func TestFullSync_NoSnapshot(t *testing.T) {
	var callCount atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount.Add(1)

		if strings.Contains(r.URL.Path, "snapshot") {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}

		if strings.Contains(r.URL.Path, "get-versions-batch") {
			w.Header().Set("Content-Type", "application/json")
			json.NewEncoder(w).Encode([]struct{}{})
			return
		}

		http.Error(w, "unexpected", http.StatusBadRequest)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	sm := NewSyncManager(client)

	result, err := sm.FullSync(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(result.NewVersions) != 0 {
		t.Errorf("expected 0 versions, got %d", len(result.NewVersions))
	}
}

func TestCalculateBackoff(t *testing.T) {
	sm := NewSyncManager(nil).WithRetryConfig(RetryConfig{
		MaxRetries:     5,
		InitialBackoff: 100 * time.Millisecond,
		MaxBackoff:     2 * time.Second,
		BackoffFactor:  2.0,
	})

	tests := []struct {
		retry    int
		expected time.Duration
	}{
		{0, 100 * time.Millisecond},
		{1, 200 * time.Millisecond},
		{2, 400 * time.Millisecond},
		{3, 800 * time.Millisecond},
		{4, 1600 * time.Millisecond},
		{5, 2 * time.Second}, // capped at MaxBackoff
	}

	for _, tt := range tests {
		got := sm.calculateBackoff(tt.retry)
		if got != tt.expected {
			t.Errorf("calculateBackoff(%d) = %v, want %v", tt.retry, got, tt.expected)
		}
	}
}

func TestSetLastVersion(t *testing.T) {
	sm := NewSyncManager(nil)

	if sm.GetLastVersion() != uuid.Nil {
		t.Errorf("expected initial version to be nil UUID")
	}

	v := uuid.New()
	sm.SetLastVersion(v)
	if sm.GetLastVersion() != v {
		t.Errorf("expected version %s, got %s", v, sm.GetLastVersion())
	}
}

func TestWithRetryConfig(t *testing.T) {
	sm := NewSyncManager(nil)
	custom := RetryConfig{
		MaxRetries:     10,
		InitialBackoff: 500 * time.Millisecond,
		MaxBackoff:     30 * time.Second,
		BackoffFactor:  3.0,
	}

	sm.WithRetryConfig(custom)

	if sm.retryConfig.MaxRetries != 10 {
		t.Errorf("expected MaxRetries 10, got %d", sm.retryConfig.MaxRetries)
	}
	if sm.retryConfig.BackoffFactor != 3.0 {
		t.Errorf("expected BackoffFactor 3.0, got %f", sm.retryConfig.BackoffFactor)
	}
}
