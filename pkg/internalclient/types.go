package internalclient

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/valkey"
)

// PortalCapabilities defines extensible per-module limits for a 3rd-party sub-site portal.
type PortalCapabilities struct {
	Vnc     VncCapability     `json:"vnc"`
	Webview WebviewCapability `json:"webview"`
	History HistoryCapability `json:"history"`
	Alarms  AlarmsCapability  `json:"alarms"`
}

type VncCapability struct {
	Enabled               bool `json:"enabled"`
	MaxConcurrentSessions int  `json:"maxConcurrentSessions,omitempty"`
	MaxSessionMinutes     int  `json:"maxSessionMinutes,omitempty"`
}

type WebviewCapability struct {
	Enabled bool `json:"enabled"`
}

type HistoryCapability struct {
	Enabled         bool `json:"enabled"`
	MaxLookbackDays int  `json:"maxLookbackDays"`
	AllowCsvExport  bool `json:"allowCsvExport"`
}

type AlarmsCapability struct {
	Enabled              bool `json:"enabled"`
	AllowAcknowledge     bool `json:"allowAcknowledge"`
	HideOperatorIdentity bool `json:"hideOperatorIdentity"`
}

const (
	DefaultMaxSubSites             = 1
	DefaultMinHistoryPollSeconds   = 60
	DefaultMaxHistoryRetentionDays = 365
)

// SiteLimits defines optional tier-agnostic per-site resource limits (nil = platform default/ceiling unless noted).
type SiteLimits struct {
	MaxRouters              *int   `json:"maxRouters,omitempty"`              // Per-type cap applied separately to primary SITE (<=500) and MANAGEMENT (<=250) routers (nil = platform ceiling, 0 = none)
	MaxChildPeersPerRouter  *int   `json:"maxChildPeersPerRouter,omitempty"`  // Extra child wgN peers per router (<=5; nil = default 3, 0 = none)
	MaxVpnUsers             *int   `json:"maxVpnUsers,omitempty"`             // USER VPN client configs (<=200; nil = platform ceiling, 0 = none)
	MaxSubSites             *int   `json:"maxSubSites,omitempty"`             // Sub-site portals (nil = default 1, 0 = disabled)
	MaxDevices              *int   `json:"maxDevices,omitempty"`              // Modbus devices per site (nil = default 100, 0 = none)
	MaxRegisters            *int   `json:"maxRegisters,omitempty"`            // Site-wide aggregated register mappings cap across all devices (nil = default 2000, 0 = none)
	MaxHistoryEntries       *int   `json:"maxHistoryEntries,omitempty"`       // Site-wide aggregated history entries cap across all devices (nil = default 100, 0 = none)
	MinHistoryPollSeconds   *int   `json:"minHistoryPollSeconds,omitempty"`   // Minimum history poll interval in seconds (nil = default 60s / 1m)
	MaxHistoryRetentionDays *int   `json:"maxHistoryRetentionDays,omitempty"` // Maximum history retention & lookback days (nil = default 365d)
	MaxStorageMB            *int64 `json:"maxStorageMb,omitempty"`            // Soft TSDB storage budget in MB (nil = unlimited)
}

func (l SiteLimits) EffectiveMaxSubSites() int {
	if l.MaxSubSites != nil {
		return *l.MaxSubSites
	}
	return DefaultMaxSubSites
}

func (l SiteLimits) EffectiveMinHistoryPollSeconds() int {
	if l.MinHistoryPollSeconds != nil && *l.MinHistoryPollSeconds > 0 {
		return *l.MinHistoryPollSeconds
	}
	return DefaultMinHistoryPollSeconds
}

func (l SiteLimits) EffectiveMaxHistoryRetentionDays() int {
	if l.MaxHistoryRetentionDays != nil && *l.MaxHistoryRetentionDays > 0 {
		return *l.MaxHistoryRetentionDays
	}
	return DefaultMaxHistoryRetentionDays
}

// WithNewSiteDefaults populates any unset (nil) limit field with the default limits assigned to newly created sites.
// Explicitly provided values (including 0) are preserved.
func (l SiteLimits) WithNewSiteDefaults() SiteLimits {
	setInt := func(cur *int, def int) *int {
		if cur != nil {
			v := *cur
			return &v
		}
		v := def
		return &v
	}
	setInt64 := func(cur *int64, def int64) *int64 {
		if cur != nil {
			v := *cur
			return &v
		}
		v := def
		return &v
	}
	return SiteLimits{
		MaxRouters:              setInt(l.MaxRouters, 5),
		MaxChildPeersPerRouter:  setInt(l.MaxChildPeersPerRouter, 3),
		MaxVpnUsers:             setInt(l.MaxVpnUsers, 1),
		MaxSubSites:             setInt(l.MaxSubSites, 1),
		MaxDevices:              setInt(l.MaxDevices, 100),
		MaxRegisters:            setInt(l.MaxRegisters, 2000),
		MaxHistoryEntries:       setInt(l.MaxHistoryEntries, 100),
		MinHistoryPollSeconds:   setInt(l.MinHistoryPollSeconds, 60),
		MaxHistoryRetentionDays: setInt(l.MaxHistoryRetentionDays, 30),
		MaxStorageMB:            setInt64(l.MaxStorageMB, 500),
	}
}

// Validate checks that every configured limit falls within safe platform bounds.
func (l SiteLimits) Validate() error {
	if l.MaxRouters != nil && (*l.MaxRouters < 0 || *l.MaxRouters > 500) {
		return fmt.Errorf("maxRouters must be between 0 and 500")
	}
	if l.MaxChildPeersPerRouter != nil && (*l.MaxChildPeersPerRouter < 0 || *l.MaxChildPeersPerRouter > 5) {
		return fmt.Errorf("maxChildPeersPerRouter must be between 0 and 5")
	}
	if l.MaxVpnUsers != nil && (*l.MaxVpnUsers < 0 || *l.MaxVpnUsers > 200) {
		return fmt.Errorf("maxVpnUsers must be between 0 and 200")
	}
	if l.MaxSubSites != nil && (*l.MaxSubSites < 0 || *l.MaxSubSites > 1000) {
		return fmt.Errorf("maxSubSites must be between 0 and 1000")
	}
	if l.MaxDevices != nil && (*l.MaxDevices < 0 || *l.MaxDevices > 1000) {
		return fmt.Errorf("maxDevices must be between 0 and 1000")
	}
	if l.MaxRegisters != nil && (*l.MaxRegisters < 0 || *l.MaxRegisters > 100000) {
		return fmt.Errorf("maxRegisters must be between 0 and 100000")
	}
	if l.MaxHistoryEntries != nil && (*l.MaxHistoryEntries < 0 || *l.MaxHistoryEntries > 100000) {
		return fmt.Errorf("maxHistoryEntries must be between 0 and 100000")
	}
	if l.MinHistoryPollSeconds != nil && (*l.MinHistoryPollSeconds < 1 || *l.MinHistoryPollSeconds > 86400) {
		return fmt.Errorf("minHistoryPollSeconds must be between 1 and 86400")
	}
	if l.MaxHistoryRetentionDays != nil && (*l.MaxHistoryRetentionDays < 1 || *l.MaxHistoryRetentionDays > 365) {
		return fmt.Errorf("maxHistoryRetentionDays must be between 1 and 365")
	}
	if l.MaxStorageMB != nil && (*l.MaxStorageMB < 1 || *l.MaxStorageMB > 10485760) {
		return fmt.Errorf("maxStorageMb must be between 1 and 10485760")
	}
	return nil
}

// SiteAuthzResponse is returned by core-iam GET /internal/sites/{scopeId}/authz?user_id=.
// Resolves both physical sites (ScopeType="SITE") and sub-site portals (ScopeType="PORTAL").
type SiteAuthzResponse struct {
	Allowed          bool                `json:"allowed"`
	ScopeType        string              `json:"scopeType,omitempty"`   // SITE | PORTAL (empty treated as SITE)
	SiteID           uuid.UUID           `json:"siteId,omitempty"`      // Always the physical site ID
	PortalID         *uuid.UUID          `json:"portalId,omitempty"`    // Non-nil when ScopeType == PORTAL
	TransportID      uuid.UUID           `json:"transportId,omitempty"` // Scope ID passed to runner-auth (portalID or siteID)
	DisplayName      string              `json:"displayName,omitempty"` // Portal display name when ScopeType == PORTAL
	Role             string              `json:"role"`                  // SITE_OPERATOR | SITE_MEMBER
	IsPlatformAdmin  bool                `json:"isPlatformAdmin"`
	IsActive         bool                `json:"isActive"`
	Status           string              `json:"status"`
	VncEnabled       bool                `json:"vncEnabled"`
	WebviewEnabled   bool                `json:"webviewEnabled"`
	VPNMode          string              `json:"vpnMode,omitempty"` // EXTERNAL | MANAGED
	LanSubnets       []string            `json:"lanSubnets"`
	ManagedEndpoints []string            `json:"managedEndpoints,omitempty"` // Existing enabled SITE/MANAGEMENT peer /32 CIDRs for MANAGED VPN sites
	AllowedEndpoints []string            `json:"allowedEndpoints,omitempty"` // Attached VPN Endpoint CIDRs for PORTAL scope
	Capabilities     *PortalCapabilities `json:"capabilities,omitempty"`
	Limits           SiteLimits          `json:"limits,omitzero"`
	ExpiresAt        *time.Time          `json:"expiresAt,omitempty"`
}

// AuditRole normalizes the caller's effective site role for audit records without exposing
// internal platform-admin status to site operators.
func (a *SiteAuthzResponse) AuditRole() string {
	if a == nil {
		return ""
	}
	if a.IsPlatformAdmin || a.Role == "SITE_OPERATOR" {
		return "SITE_OPERATOR"
	}
	if a.Role == "SITE_MEMBER" {
		return "SITE_MEMBER"
	}
	return strings.TrimSpace(a.Role)
}

// ExtractUserIDSearchPrefix returns a lowercase hex prefix to match against the start of a user_id
// only when the query explicitly targets a user reference: either prefixed with '#' (e.g. "#A3F8")
// or an exact 8-character hex reference / full UUID. Returns "" for ordinary text searches so short
// strings like "b" or "12" never accidentally match unrelated UUIDs.
func ExtractUserIDSearchPrefix(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	explicitHash := strings.HasPrefix(s, "#")
	if explicitHash {
		s = strings.TrimPrefix(s, "#")
	}
	stripped := strings.ReplaceAll(s, "-", "")
	if stripped == "" || len(stripped) > 32 {
		return ""
	}
	for i := 0; i < len(stripped); i++ {
		c := stripped[i]
		isHex := (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
		if !isHex {
			return ""
		}
	}
	if explicitHash {
		return strings.ToLower(stripped)
	}
	if len(stripped) == 8 || len(stripped) == 32 {
		return strings.ToLower(stripped)
	}
	return ""
}

// SiteRuntimeState is returned by core-iam GET /internal/sites/runtime-state.
type SiteRuntimeState struct {
	SiteID         uuid.UUID  `json:"siteId"`
	Name           string     `json:"name,omitempty"`
	IsActive       bool       `json:"isActive"`
	Status         string     `json:"status"`
	VncEnabled     bool       `json:"vncEnabled"`
	WebviewEnabled bool       `json:"webviewEnabled"`
	LanSubnets     []string   `json:"lanSubnets"`
	Limits         SiteLimits `json:"limits,omitzero"`
}

// UserPortalScope describes one active sub-site portal accessible to a user for cross-service listing (e.g. Global Alarms).
type UserPortalScope struct {
	PortalID             uuid.UUID  `json:"portalId"`
	SiteID               uuid.UUID  `json:"siteId"`
	DisplayName          string     `json:"displayName"`
	WebviewEnabled       bool       `json:"webviewEnabled"`
	AlarmsEnabled        bool       `json:"alarmsEnabled"`
	AllowAcknowledge     bool       `json:"allowAcknowledge"`
	HideOperatorIdentity bool       `json:"hideOperatorIdentity"`
	AllowedEndpoints     []string   `json:"allowedEndpoints,omitempty"`
	ExpiresAt            *time.Time `json:"expiresAt,omitempty"`
}

// UserSitesResponse is returned by core-iam GET /internal/users/{userId}/sites.
type UserSitesResponse struct {
	Active          bool              `json:"active"`
	IsPlatformAdmin bool              `json:"isPlatformAdmin"`
	SiteIDs         []uuid.UUID       `json:"siteIds"`
	PortalScopes    []UserPortalScope `json:"portalScopes,omitempty"`
}

// UserLookupRequest resolves user UUIDs to their current email addresses from core-iam,
// or searches active user IDs whose email matches Query (case-insensitive substring).
type UserLookupRequest struct {
	UserIDs []uuid.UUID `json:"userIds,omitempty"`
	Query   string      `json:"query,omitempty"`
}

// UserLookupResponse maps each existing user UUID string to their current email address.
// Deleted users are omitted so downstream services render an anonymized reference without storing PII.
// When Query is provided in UserLookupRequest, MatchingUserIDs holds up to 200 matching user UUIDs.
type UserLookupResponse struct {
	Emails          map[string]string `json:"emails"`
	MatchingUserIDs []uuid.UUID       `json:"matchingUserIds,omitempty"`
}

// ScrubUserEmailRequest removes a deleted user's email from downstream notification recipient lists.
type ScrubUserEmailRequest struct {
	Email string `json:"email"`
}

// RunnerTokenPolicySpec describes one scoped data-plane token policy synced to a site's WireRelay container.
type RunnerTokenPolicySpec struct {
	TokenID              string   `json:"tokenId"`              // "site-data" or portal UUID
	ScopeType            string   `json:"scopeType"`            // SITE_DATA | PORTAL
	AllowedCIDRs         []string `json:"allowedCidrs"`         // Literal IP/CIDR allowlist
	DeniedPorts          []uint32 `json:"deniedPorts"`          // Blocked ports (e.g. [80, 8291])
	MaxConcurrentStreams uint32   `json:"maxConcurrentStreams"` // Per-token stream cap
	MaxBps               uint64   `json:"maxBps,omitempty"`     // Optional bandwidth cap (bytes/sec)
	AllowPing            bool     `json:"allowPing"`
	AllowTunnel          bool     `json:"allowTunnel"`
	IsReservedPool       bool     `json:"isReservedPool,omitempty"`
}

// UpsertRunnerTokenRequest pushes one token policy update to runner-orchestrator PUT /runners/{siteId}/tokens/{tokenId}.
type UpsertRunnerTokenRequest struct {
	Policy            RunnerTokenPolicySpec `json:"policy"`
	TokensFingerprint string                `json:"tokensFingerprint,omitempty"`
}

// DeleteRunnerTokenRequest removes one token policy on runner-orchestrator DELETE /runners/{siteId}/tokens/{tokenId}.
type DeleteRunnerTokenRequest struct {
	TokensFingerprint string `json:"tokensFingerprint,omitempty"`
}

// ComputeTokensFingerprint returns a deterministic SHA-256 fingerprint over a set of token policies
// so runner-orchestrator detects policy drift without restarting WireRelay containers.
func ComputeTokensFingerprint(specs []RunnerTokenPolicySpec) string {
	norm := make([]RunnerTokenPolicySpec, len(specs))
	for i, s := range specs {
		c := s
		c.AllowedCIDRs = append([]string(nil), s.AllowedCIDRs...)
		sort.Strings(c.AllowedCIDRs)
		c.DeniedPorts = append([]uint32(nil), s.DeniedPorts...)
		sort.Slice(c.DeniedPorts, func(a, b int) bool { return c.DeniedPorts[a] < c.DeniedPorts[b] })
		norm[i] = c
	}
	sort.Slice(norm, func(i, j int) bool { return norm[i].TokenID < norm[j].TokenID })
	b, _ := json.Marshal(norm)
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// DesiredRunnerSpec is returned by Main Server GET /internal/nodes/{nodeName}/runners/desired.
type DesiredRunnerSpec struct {
	SiteID            uuid.UUID `json:"siteId"`
	DesiredState      string    `json:"desiredState"` // RUNNING | STOPPED
	ConfFingerprint   string    `json:"confFingerprint"`
	TokensFingerprint string    `json:"tokensFingerprint,omitempty"`
	GRPCPort          int       `json:"grpcPort,omitempty"`
}

// RunnerConfResponse is returned by Main Server GET /internal/sites/{siteId}/runner-conf.
type RunnerConfResponse struct {
	SiteID            uuid.UUID               `json:"siteId"`
	Conf              string                  `json:"conf"`
	ConfFingerprint   string                  `json:"confFingerprint"`
	TokensFingerprint string                  `json:"tokensFingerprint,omitempty"`
	Tokens            []RunnerTokenPolicySpec `json:"tokens,omitempty"`
	DesiredState      string                  `json:"desiredState,omitempty"` // RUNNING | STOPPED
	GRPCPort          int                     `json:"grpcPort,omitempty"`
}

// EnsureRunnerRequest is sent to an orchestrator PUT /runners/{siteId}.
type EnsureRunnerRequest struct {
	Conf              string                  `json:"conf"`
	ConfFingerprint   string                  `json:"confFingerprint"`
	TokensFingerprint string                  `json:"tokensFingerprint,omitempty"`
	Tokens            []RunnerTokenPolicySpec `json:"tokens,omitempty"`
	DesiredState      string                  `json:"desiredState"` // RUNNING | STOPPED
	GRPCPort          int                     `json:"grpcPort,omitempty"`
}

// PortalEndpointsChangedRequest notifies downstream services when a portal's attached VPN endpoints change.
type PortalEndpointsChangedRequest struct {
	AllowedEndpoints []string `json:"allowedEndpoints"`
}

// RunnerRecord represents a runner's desired config + live observed status/stats from Valkey.
type RunnerRecord struct {
	ID                  uuid.UUID           `json:"id"`
	SiteID              uuid.UUID           `json:"siteId"`
	NodeID              *uuid.UUID          `json:"nodeId,omitempty"`
	NodeName            string              `json:"nodeName,omitempty"`
	NodeLabel           string              `json:"nodeLabel,omitempty"`
	GRPCPort            int                 `json:"grpcPort,omitempty"`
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

// RouterRESTCall is one HTTP request sent to a router's REST API (RouterOS: /rest/...).
type RouterRESTCall struct {
	Method string          `json:"method"`
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body,omitempty"`
}

// RouterRESTRequest asks a tunnel node (POST /runners/{siteId}/routeros/rest) to send REST calls
// with HTTP basic auth to a router behind the site's tunnel. Calls run in order and stop at the
// first transport failure.
type RouterRESTRequest struct {
	Host           string           `json:"host"`
	Port           int              `json:"port"`
	Username       string           `json:"username"`
	Password       string           `json:"password"`
	Calls          []RouterRESTCall `json:"calls"`
	TimeoutSeconds int              `json:"timeoutSeconds"`
}

// RouterRESTResult carries the router's own HTTP status and body for one call.
// Error is set instead when the exchange itself failed (truncated or unparsable response).
type RouterRESTResult struct {
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body,omitempty"`
	Error  string          `json:"error,omitempty"`
}

type RouterRESTResponse struct {
	Results []RouterRESTResult `json:"results"`
}

// VPNNodeHeartbeatRequest is sent by every orchestrator agent to Main Server
// POST /internal/nodes/heartbeat to self-register env-defined properties and report liveness.
type VPNNodeHeartbeatRequest struct {
	Name              string `json:"name"`
	Label             string `json:"label"`
	AccessHost        string `json:"accessHost"`
	PublicHost        string `json:"publicHost"`
	APIURL            string `json:"apiUrl"`
	EnableVPNServers  bool   `json:"enableVpnServers"`
	EnableTunnels     bool   `json:"enableTunnels"`
	PortMin           int    `json:"portMin"`
	PortMax           int    `json:"portMax"`
	TunnelPortMin     int    `json:"tunnelPortMin"`
	TunnelPortMax     int    `json:"tunnelPortMax"`
	Version           string `json:"version,omitempty"`
	ActiveVPNCount    int    `json:"activeVpnCount"`
	ActiveTunnelCount int    `json:"activeTunnelCount"`
	UptimeSeconds     int64  `json:"uptimeSeconds"`
}

// DesiredVPNServerSpec is returned by core-iam GET /internal/vpn-nodes/{nodeName}/desired.
type DesiredVPNServerSpec struct {
	SiteID       uuid.UUID `json:"siteId"`
	DesiredState string    `json:"desiredState"` // RUNNING | STOPPED
	DesiredHash  string    `json:"desiredHash"`
	ListenPort   int       `json:"listenPort"`
}

// VPNPeerSyncSpec describes an enabled WireGuard peer pushed to a VPN node / WireGate.
type VPNPeerSyncSpec struct {
	PublicKey    string   `json:"publicKey"`
	PresharedKey string   `json:"presharedKey,omitempty"`
	AllowedIPs   []string `json:"allowedIps"`
}

// VPNServerConfPayload is the full desired WireGuard server configuration for a managed site,
// returned by core-iam GET /internal/vpn-nodes/{nodeName}/sites/{siteId}/vpn-conf and
// pushed to node PUT /vpn-servers/{siteId}.
type VPNServerConfPayload struct {
	SiteID        uuid.UUID         `json:"siteId"`
	DesiredState  string            `json:"desiredState"` // RUNNING | STOPPED
	DesiredHash   string            `json:"desiredHash"`
	ListenPort    int               `json:"listenPort"`
	SubnetCIDR    string            `json:"subnetCidr"`
	ServerIP      string            `json:"serverIp"`
	SystemRelayIP string            `json:"systemRelayIp"`
	MTU           int               `json:"mtu"`
	PrivateKey    string            `json:"privateKey"`
	PublicKey     string            `json:"publicKey"`
	Peers         []VPNPeerSyncSpec `json:"peers"`
}

// VPNUpsertPeerRequest is sent by core-iam to node POST /vpn-servers/{siteId}/peers
// for live <10ms peer add/update/rotate without restarting site-vpn.
type VPNUpsertPeerRequest struct {
	Peer             VPNPeerSyncSpec      `json:"peer"`
	ReplacePublicKey string               `json:"replacePublicKey,omitempty"`
	UpdatedServer    VPNServerConfPayload `json:"updatedServer"` // Full snapshot persisted to node's local Postgres
}

// VPNRemovePeerRequest is sent by core-iam to node POST /vpn-servers/{siteId}/peers/remove.
type VPNRemovePeerRequest struct {
	PublicKey     string               `json:"publicKey"`
	UpdatedServer VPNServerConfPayload `json:"updatedServer"` // Full snapshot persisted to node's local Postgres
}

// VPNServerRecord is returned by node GET /vpn-servers and GET /vpn-servers/{siteId}.
type VPNServerRecord struct {
	SiteID           uuid.UUID               `json:"siteId"`
	ContainerName    string                  `json:"containerName"`
	ContainerID      string                  `json:"containerId,omitempty"`
	Image            string                  `json:"image"`
	ListenPort       int                     `json:"listenPort"`
	DesiredState     string                  `json:"desiredState"`
	ObservedState    string                  `json:"observedState,omitempty"`
	Configured       bool                    `json:"configured"`
	Status           string                  `json:"status"`
	UptimeSeconds    int64                   `json:"uptimeSeconds"`
	RxBytes          uint64                  `json:"rxBytes"`
	TxBytes          uint64                  `json:"txBytes"`
	ConnectedPeers   int                     `json:"connectedPeers"`
	TotalPeers       int                     `json:"totalPeers"`
	Peers            []valkey.VPNPeerRuntime `json:"peers,omitempty"`
	LastCheckedAt    *time.Time              `json:"lastCheckedAt,omitempty"`
	LastReconciledAt *time.Time              `json:"lastReconciledAt,omitempty"`
	LastError        string                  `json:"lastError,omitempty"`
}

// VPNNodeTelemetryBatch is pushed by orchestrator agents to Main Server POST /internal/nodes/{nodeName}/telemetry.
type VPNNodeTelemetryBatch struct {
	NodeName string                    `json:"nodeName"`
	Servers  []valkey.VPNServerRuntime `json:"servers,omitempty"`
	Runners  []valkey.RunnerRuntime    `json:"runners,omitempty"`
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

// StatusError is returned by HTTPClient.DoJSON when an internal endpoint responds with HTTP >= 400.
type StatusError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("internal %s %s returned %d: %s", e.Method, e.Path, e.StatusCode, e.Body)
}

// IsStatus reports whether err wraps a *StatusError with the given HTTP status code.
func IsStatus(err error, code int) bool {
	var se *StatusError
	return errors.As(err, &se) && se.StatusCode == code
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
		return resp.StatusCode, &StatusError{
			Method:     method,
			Path:       path,
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(msg)),
		}
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode response from %s %s: %w", method, path, err)
		}
	}
	return resp.StatusCode, nil
}
