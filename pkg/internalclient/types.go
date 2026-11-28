package internalclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/valkey"
)

// SiteAuthzResponse is returned by core-iam GET /internal/sites/{siteId}/authz?user_id=.
type SiteAuthzResponse struct {
	Allowed         bool     `json:"allowed"`
	Role            string   `json:"role"` // SITE_OPERATOR | SITE_MEMBER (empty if platform admin w/o explicit row -> SITE_OPERATOR)
	IsPlatformAdmin bool     `json:"isPlatformAdmin"`
	IsActive        bool     `json:"isActive"`
	Status          string   `json:"status"`
	VncEnabled      bool     `json:"vncEnabled"`
	WebviewEnabled  bool     `json:"webviewEnabled"`
	LanSubnets      []string `json:"lanSubnets"`
}

// SiteRuntimeState is returned by core-iam GET /internal/sites/runtime-state.
type SiteRuntimeState struct {
	SiteID         uuid.UUID `json:"siteId"`
	Name           string    `json:"name,omitempty"`
	IsActive       bool      `json:"isActive"`
	Status         string    `json:"status"`
	VncEnabled     bool      `json:"vncEnabled"`
	WebviewEnabled bool      `json:"webviewEnabled"`
	LanSubnets     []string  `json:"lanSubnets"`
}

// UserSitesResponse is returned by core-iam GET /internal/users/{userId}/sites.
type UserSitesResponse struct {
	IsPlatformAdmin bool        `json:"isPlatformAdmin"`
	SiteIDs         []uuid.UUID `json:"siteIds"`
}

// DesiredRunnerSpec is returned by core-iam GET /internal/runners/desired.
type DesiredRunnerSpec struct {
	SiteID          uuid.UUID `json:"siteId"`
	DesiredState    string    `json:"desiredState"` // RUNNING | STOPPED
	ConfFingerprint string    `json:"confFingerprint"`
}

// RunnerConfResponse is returned by core-iam GET /internal/sites/{siteId}/runner-conf.
type RunnerConfResponse struct {
	SiteID          uuid.UUID `json:"siteId"`
	Conf            string    `json:"conf"`
	ConfFingerprint string    `json:"confFingerprint"`
}

// EnsureRunnerRequest is sent to runner-orchestrator PUT /runners/{siteId}.
type EnsureRunnerRequest struct {
	Conf            string `json:"conf"`
	ConfFingerprint string `json:"confFingerprint"`
	DesiredState    string `json:"desiredState"` // RUNNING | STOPPED
}

// RunnerRecord represents a runner's desired config + live observed status/stats from Valkey.
type RunnerRecord struct {
	ID                  uuid.UUID           `json:"id"`
	SiteID              uuid.UUID           `json:"siteId"`
	ContainerName       string              `json:"containerName"`
	ContainerID         string              `json:"containerId,omitempty"`
	Image               string              `json:"image"`
	ConfFingerprint     string              `json:"confFingerprint,omitempty"`
	DesiredState        string              `json:"desiredState"`
	ObservedState       string              `json:"observedState,omitempty"`
	Configured          bool                `json:"configured"`
	Status              string              `json:"status"`
	HandshakeState      string              `json:"handshakeState"`
	HandshakeAgeSeconds *int64              `json:"handshakeAgeSeconds,omitempty"`
	LastHandshakeAt     *time.Time          `json:"lastHandshakeAt,omitempty"`
	LastCheckedAt       *time.Time          `json:"lastCheckedAt,omitempty"`
	LastError           string              `json:"lastError,omitempty"`
	LastReconciledAt    *time.Time          `json:"lastReconciledAt,omitempty"`
	Stats               *valkey.RunnerStats `json:"stats,omitempty"`
}

// SiteTSDBUsage summarizes TimescaleDB storage footprint and sample volume for a single site.
type SiteTSDBUsage struct {
	SiteID              uuid.UUID  `json:"siteId"`
	ConfiguredSeries    int        `json:"configuredSeries"`
	ActiveSeries        int        `json:"activeSeries"`
	RawSamples          int64      `json:"rawSamples"`
	Agg1mBuckets        int64      `json:"agg1mBuckets"`
	Agg1hBuckets        int64      `json:"agg1hBuckets"`
	EstimatedRawBytes   int64      `json:"estimatedRawBytes"`
	EstimatedAgg1mBytes int64      `json:"estimatedAgg1mBytes"`
	EstimatedAgg1hBytes int64      `json:"estimatedAgg1hBytes"`
	EstimatedTotalBytes int64      `json:"estimatedTotalBytes"`
	SharePercent        float64    `json:"sharePercent"`
	OldestSampleAt      *time.Time `json:"oldestSampleAt,omitempty"`
	NewestSampleAt      *time.Time `json:"newestSampleAt,omitempty"`
}

// TSDBUsageReport summarizes total TimescaleDB usage and per-site attribution.
type TSDBUsageReport struct {
	Available          bool            `json:"available"`
	DatabaseBytes      int64           `json:"databaseBytes"`
	RawTableBytes      int64           `json:"rawTableBytes"`
	Agg1mTableBytes    int64           `json:"agg1mTableBytes"`
	Agg1hTableBytes    int64           `json:"agg1hTableBytes"`
	TrackedTablesBytes int64           `json:"trackedTablesBytes"`
	TotalRawSamples    int64           `json:"totalRawSamples"`
	TotalAgg1mBuckets  int64           `json:"totalAgg1mBuckets"`
	TotalAgg1hBuckets  int64           `json:"totalAgg1hBuckets"`
	Sites              []SiteTSDBUsage `json:"sites"`
	CollectedAt        time.Time       `json:"collectedAt"`
}

// RunnerAuthResponse is returned by runner-orchestrator GET /runners/{siteId}/token
// so webview-engine and webvnc-proxy can authenticate to site-runner-<site_id>:9000.
type RunnerAuthResponse struct {
	SiteID    uuid.UUID `json:"siteId"`
	Address   string    `json:"address"`
	AuthToken string    `json:"authToken"`
}

// HTTPClient is a minimal helper for authenticated internal :8081 service calls.
type HTTPClient struct {
	BaseURL string
	Token   string
	Client  *http.Client
}

func NewHTTPClient(baseURL, token string, timeout time.Duration) *HTTPClient {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &HTTPClient{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		Client:  &http.Client{Timeout: timeout},
	}
}

func (c *HTTPClient) DoJSON(ctx context.Context, method, path string, in any, out any) (int, error) {
	if c.BaseURL == "" {
		return 0, fmt.Errorf("internal client base URL is empty")
	}
	var bodyReader io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return 0, err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, bodyReader)
	if err != nil {
		return 0, err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.Client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return resp.StatusCode, fmt.Errorf("internal %s %s returned %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response from %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}
