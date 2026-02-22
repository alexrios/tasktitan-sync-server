package sdk

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
)

// Client is the TaskChampion sync server client
type Client struct {
	baseURL    string
	clientID   uuid.UUID
	httpClient *http.Client
}

// NewClient creates a new sync server client
func NewClient(serverURL string, clientID uuid.UUID) *Client {
	return &Client{
		baseURL:  serverURL,
		clientID: clientID,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// WithHTTPClient sets a custom HTTP client
func (c *Client) WithHTTPClient(httpClient *http.Client) *Client {
	c.httpClient = httpClient
	return c
}

// GetChildVersion retrieves the next version after the given parent version
func (c *Client) GetChildVersion(ctx context.Context, parentVersionID uuid.UUID) (*VersionResult, error) {
	url := fmt.Sprintf("%s/v1/client/get-child-version/%s", c.baseURL, parentVersionID.String())

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	c.setHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		versionID := resp.Header.Get("X-Version-Id")
		vid, err := uuid.Parse(versionID)
		if err != nil {
			return nil, fmt.Errorf("parsing version ID: %w", err)
		}

		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("reading response body: %w", err)
		}

		return &VersionResult{
			Status:         VersionStatusSuccess,
			VersionID:      vid,
			HistorySegment: data,
		}, nil

	case http.StatusNotFound:
		drainBody(resp)
		return &VersionResult{
			Status: VersionStatusNotFound,
		}, nil

	case http.StatusGone:
		drainBody(resp)
		return &VersionResult{
			Status: VersionStatusGone,
		}, nil

	default:
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(body))
	}
}

// GetVersionsBatch retrieves multiple versions after the given version ID
func (c *Client) GetVersionsBatch(ctx context.Context, afterVersionID uuid.UUID, limit int) ([]*Version, error) {
	baseURL := fmt.Sprintf("%s/v1/client/get-versions-batch/%s", c.baseURL, afterVersionID.String())

	// Add limit query parameter
	if limit > 0 {
		parsedURL, err := url.Parse(baseURL)
		if err != nil {
			return nil, fmt.Errorf("parsing URL: %w", err)
		}
		q := parsedURL.Query()
		q.Set("limit", fmt.Sprintf("%d", limit))
		parsedURL.RawQuery = q.Encode()
		baseURL = parsedURL.String()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	c.setHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(body))
	}

	// Parse JSON response
	var jsonResp []struct {
		VersionID      string `json:"version_id"`
		HistorySegment []byte `json:"history_segment"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		return nil, fmt.Errorf("decoding response: %w", err)
	}

	// Convert to Version structs
	versions := make([]*Version, 0, len(jsonResp))
	for _, v := range jsonResp {
		vid, err := uuid.Parse(v.VersionID)
		if err != nil {
			return nil, fmt.Errorf("parsing version ID %s: %w", v.VersionID, err)
		}

		versions = append(versions, &Version{
			VersionID:      vid,
			HistorySegment: v.HistorySegment,
		})
	}

	return versions, nil
}

// AddVersion adds a new version to the version chain
func (c *Client) AddVersion(ctx context.Context, parentVersionID uuid.UUID, historySegment []byte) (*AddVersionResult, error) {
	url := fmt.Sprintf("%s/v1/client/add-version/%s", c.baseURL, parentVersionID.String())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(historySegment))
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	c.setHeaders(req)
	req.Header.Set("Content-Type", "application/vnd.taskchampion.history-segment")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		drainBody(resp)
		versionID := resp.Header.Get("X-Version-Id")
		vid, err := uuid.Parse(versionID)
		if err != nil {
			return nil, fmt.Errorf("parsing version ID: %w", err)
		}

		// Parse snapshot urgency
		urgency := SnapshotUrgencyNone
		if snapshotHeader := resp.Header.Get("X-Snapshot-Request"); snapshotHeader != "" {
			switch snapshotHeader {
			case "urgency=low":
				urgency = SnapshotUrgencyLow
			case "urgency=high":
				urgency = SnapshotUrgencyHigh
			}
		}

		return &AddVersionResult{
			Status:          AddVersionStatusOK,
			VersionID:       vid,
			SnapshotUrgency: urgency,
		}, nil

	case http.StatusConflict:
		drainBody(resp)
		expectedParentID := resp.Header.Get("X-Parent-Version-Id")
		epid, err := uuid.Parse(expectedParentID)
		if err != nil {
			return nil, fmt.Errorf("parsing expected parent ID: %w", err)
		}

		return &AddVersionResult{
			Status:           AddVersionStatusExpectedParent,
			ExpectedParentID: epid,
		}, nil

	default:
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(body))
	}
}

// AddSnapshot stores a snapshot for the given version
func (c *Client) AddSnapshot(ctx context.Context, versionID uuid.UUID, snapshotData []byte) error {
	url := fmt.Sprintf("%s/v1/client/add-snapshot/%s", c.baseURL, versionID.String())

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(snapshotData))
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}

	c.setHeaders(req)
	req.Header.Set("Content-Type", "application/vnd.taskchampion.snapshot")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(body))
	}

	drainBody(resp)
	return nil
}

// GetSnapshot retrieves the latest snapshot
func (c *Client) GetSnapshot(ctx context.Context) (*Snapshot, error) {
	url := fmt.Sprintf("%s/v1/client/snapshot", c.baseURL)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("creating request: %w", err)
	}

	c.setHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing request: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		versionID := resp.Header.Get("X-Version-Id")
		vid, err := uuid.Parse(versionID)
		if err != nil {
			return nil, fmt.Errorf("parsing version ID: %w", err)
		}

		data, err := io.ReadAll(resp.Body)
		if err != nil {
			return nil, fmt.Errorf("reading response body: %w", err)
		}

		return &Snapshot{
			VersionID: vid,
			Data:      data,
		}, nil

	case http.StatusNotFound:
		drainBody(resp)
		return nil, nil // No snapshot available

	default:
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("unexpected status %d: %s", resp.StatusCode, string(body))
	}
}

// setHeaders sets common headers for all requests
func (c *Client) setHeaders(req *http.Request) {
	req.Header.Set("X-Client-Id", c.clientID.String())
	req.Header.Set("User-Agent", "TaskTitan-SDK-Go/1.0")
}

// drainBody reads and discards the response body to enable HTTP connection reuse.
func drainBody(resp *http.Response) {
	_, _ = io.Copy(io.Discard, resp.Body)
}