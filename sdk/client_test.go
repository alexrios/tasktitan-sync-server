package sdk

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
)

func TestGetChildVersion_Success(t *testing.T) {
	versionID := uuid.New()
	body := []byte("history-segment-data")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}
		if r.Header.Get("X-Client-Id") == "" {
			t.Error("missing X-Client-Id header")
		}

		w.Header().Set("X-Version-Id", versionID.String())
		w.Header().Set("Content-Type", "application/vnd.taskchampion.history-segment")
		w.WriteHeader(http.StatusOK)
		w.Write(body)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	result, err := client.GetChildVersion(t.Context(), uuid.Nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != VersionStatusSuccess {
		t.Errorf("expected VersionStatusSuccess, got %d", result.Status)
	}
	if result.VersionID != versionID {
		t.Errorf("expected version ID %s, got %s", versionID, result.VersionID)
	}
	if string(result.HistorySegment) != string(body) {
		t.Errorf("expected body %q, got %q", body, result.HistorySegment)
	}
}

func TestGetChildVersion_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	result, err := client.GetChildVersion(t.Context(), uuid.Nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != VersionStatusNotFound {
		t.Errorf("expected VersionStatusNotFound, got %d", result.Status)
	}
}

func TestGetChildVersion_Gone(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "gone", http.StatusGone)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	result, err := client.GetChildVersion(t.Context(), uuid.Nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != VersionStatusGone {
		t.Errorf("expected VersionStatusGone, got %d", result.Status)
	}
}

func TestGetChildVersion_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "internal error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	_, err := client.GetChildVersion(t.Context(), uuid.Nil)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, ErrServerError) {
		t.Errorf("expected ErrServerError, got %v", err)
	}

	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatal("expected APIError type")
	}
	if apiErr.StatusCode != http.StatusInternalServerError {
		t.Errorf("expected status 500, got %d", apiErr.StatusCode)
	}
}

func TestGetChildVersion_InvalidVersionIDHeader(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Version-Id", "not-a-uuid")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte("data"))
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	_, err := client.GetChildVersion(t.Context(), uuid.Nil)
	if err == nil {
		t.Fatal("expected error for invalid version ID header")
	}
}

func TestGetVersionsBatch_Success(t *testing.T) {
	v1 := uuid.New()
	v2 := uuid.New()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}

		// Verify limit param
		if r.URL.Query().Get("limit") != "50" {
			t.Errorf("expected limit=50, got %s", r.URL.Query().Get("limit"))
		}

		resp := []struct {
			VersionID      string `json:"version_id"`
			HistorySegment []byte `json:"history_segment"`
		}{
			{VersionID: v1.String(), HistorySegment: []byte("seg1")},
			{VersionID: v2.String(), HistorySegment: []byte("seg2")},
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	versions, err := client.GetVersionsBatch(t.Context(), uuid.Nil, 50)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(versions) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(versions))
	}
	if versions[0].VersionID != v1 {
		t.Errorf("expected version[0] ID %s, got %s", v1, versions[0].VersionID)
	}
	if versions[1].VersionID != v2 {
		t.Errorf("expected version[1] ID %s, got %s", v2, versions[1].VersionID)
	}
}

func TestGetVersionsBatch_Empty(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]struct{}{})
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	versions, err := client.GetVersionsBatch(t.Context(), uuid.Nil, 100)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(versions) != 0 {
		t.Errorf("expected 0 versions, got %d", len(versions))
	}
}

func TestGetVersionsBatch_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	_, err := client.GetVersionsBatch(t.Context(), uuid.Nil, 100)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, ErrServerError) {
		t.Errorf("expected ErrServerError, got %v", err)
	}
}

func TestGetVersionsBatch_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	_, err := client.GetVersionsBatch(t.Context(), uuid.Nil, 100)
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, ErrNotFound) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestAddVersion_Success(t *testing.T) {
	versionID := uuid.New()

	tests := []struct {
		name            string
		snapshotHeader  string
		expectedUrgency SnapshotUrgency
	}{
		{"no urgency", "", SnapshotUrgencyNone},
		{"low urgency", "urgency=low", SnapshotUrgencyLow},
		{"high urgency", "urgency=high", SnapshotUrgencyHigh},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					t.Errorf("expected POST, got %s", r.Method)
				}
				if r.Header.Get("Content-Type") != "application/vnd.taskchampion.history-segment" {
					t.Errorf("expected history-segment content type, got %s", r.Header.Get("Content-Type"))
				}
				if r.Header.Get("X-Client-Id") == "" {
					t.Error("missing X-Client-Id header")
				}

				// Read and verify body was sent
				body, _ := io.ReadAll(r.Body)
				if len(body) == 0 {
					t.Error("expected non-empty body")
				}

				w.Header().Set("X-Version-Id", versionID.String())
				if tt.snapshotHeader != "" {
					w.Header().Set("X-Snapshot-Request", tt.snapshotHeader)
				}
				w.WriteHeader(http.StatusOK)
			}))
			defer srv.Close()

			client := NewClient(srv.URL, uuid.New())
			result, err := client.AddVersion(t.Context(), uuid.Nil, []byte("history-data"))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if result.Status != AddVersionStatusOK {
				t.Errorf("expected AddVersionStatusOK, got %d", result.Status)
			}
			if result.VersionID != versionID {
				t.Errorf("expected version ID %s, got %s", versionID, result.VersionID)
			}
			if result.SnapshotUrgency != tt.expectedUrgency {
				t.Errorf("expected urgency %d, got %d", tt.expectedUrgency, result.SnapshotUrgency)
			}
		})
	}
}

func TestAddVersion_Conflict(t *testing.T) {
	expectedParent := uuid.New()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Parent-Version-Id", expectedParent.String())
		w.WriteHeader(http.StatusConflict)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	result, err := client.AddVersion(t.Context(), uuid.Nil, []byte("data"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if result.Status != AddVersionStatusExpectedParent {
		t.Errorf("expected AddVersionStatusExpectedParent, got %d", result.Status)
	}
	if result.ExpectedParentID != expectedParent {
		t.Errorf("expected parent ID %s, got %s", expectedParent, result.ExpectedParentID)
	}
}

func TestAddVersion_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	_, err := client.AddVersion(t.Context(), uuid.Nil, []byte("data"))
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, ErrServerError) {
		t.Errorf("expected ErrServerError, got %v", err)
	}
}

func TestAddSnapshot_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/vnd.taskchampion.snapshot" {
			t.Errorf("expected snapshot content type, got %s", r.Header.Get("Content-Type"))
		}

		body, _ := io.ReadAll(r.Body)
		if string(body) != "snapshot-data" {
			t.Errorf("expected body 'snapshot-data', got %q", body)
		}

		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	err := client.AddSnapshot(t.Context(), uuid.New(), []byte("snapshot-data"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestAddSnapshot_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	err := client.AddSnapshot(t.Context(), uuid.New(), []byte("data"))
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, ErrServerError) {
		t.Errorf("expected ErrServerError, got %v", err)
	}
}

func TestGetSnapshot_Success(t *testing.T) {
	versionID := uuid.New()
	snapshotData := []byte("snapshot-content")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("expected GET, got %s", r.Method)
		}

		w.Header().Set("Content-Type", "application/vnd.taskchampion.snapshot")
		w.Header().Set("X-Version-Id", versionID.String())
		w.WriteHeader(http.StatusOK)
		w.Write(snapshotData)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	snapshot, err := client.GetSnapshot(t.Context())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if snapshot == nil {
		t.Fatal("expected snapshot, got nil")
	}
	if snapshot.VersionID != versionID {
		t.Errorf("expected version ID %s, got %s", versionID, snapshot.VersionID)
	}
	if string(snapshot.Data) != string(snapshotData) {
		t.Errorf("expected data %q, got %q", snapshotData, snapshot.Data)
	}
}

func TestGetSnapshot_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	snapshot, err := client.GetSnapshot(t.Context())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if snapshot != nil {
		t.Errorf("expected nil snapshot, got %v", snapshot)
	}
}

func TestGetSnapshot_ServerError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "error", http.StatusInternalServerError)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	_, err := client.GetSnapshot(t.Context())
	if err == nil {
		t.Fatal("expected error, got nil")
	}

	if !errors.Is(err, ErrServerError) {
		t.Errorf("expected ErrServerError, got %v", err)
	}
}

func TestWithHTTPClient(t *testing.T) {
	called := false
	customTransport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		called = true
		return http.DefaultTransport.RoundTrip(r)
	})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	customClient := &http.Client{Transport: customTransport}
	client := NewClient(srv.URL, uuid.New()).WithHTTPClient(customClient)

	client.GetChildVersion(t.Context(), uuid.Nil)

	if !called {
		t.Error("custom HTTP client transport was not used")
	}
}

func TestSetHeaders(t *testing.T) {
	clientID := uuid.New()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("X-Client-Id"); got != clientID.String() {
			t.Errorf("expected X-Client-Id %s, got %s", clientID, got)
		}
		if got := r.Header.Get("User-Agent"); got != "TaskTitan-SDK-Go/1.0" {
			t.Errorf("expected User-Agent TaskTitan-SDK-Go/1.0, got %s", got)
		}
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, clientID)
	client.GetChildVersion(t.Context(), uuid.Nil)
}

func TestGetChildVersion_URLPath(t *testing.T) {
	parentID := uuid.New()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected := fmt.Sprintf("/v1/client/get-child-version/%s", parentID.String())
		if r.URL.Path != expected {
			t.Errorf("expected path %s, got %s", expected, r.URL.Path)
		}
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer srv.Close()

	client := NewClient(srv.URL, uuid.New())
	client.GetChildVersion(t.Context(), parentID)
}

// roundTripFunc allows using a function as an http.RoundTripper
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
