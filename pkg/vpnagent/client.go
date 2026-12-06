package vpnagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// PeerSpec describes one WireGuard peer applied to kernel wg0 inside WireGate.
type PeerSpec struct {
	PublicKey    string   `json:"publicKey"`
	PresharedKey string   `json:"presharedKey,omitempty"`
	AllowedIPs   []string `json:"allowedIps"`
}

// ConfigureServerRequest configures the wg0 interface, firewall isolation rules, and full peer list.
type ConfigureServerRequest struct {
	PrivateKey    string     `json:"privateKey"`
	ListenPort    int        `json:"listenPort"` // Container internal UDP port (default 51820)
	SubnetCIDR    string     `json:"subnetCidr"` // e.g. 172.22.0.0/16
	ServerIP      string     `json:"serverIp"`   // e.g. 172.22.0.1
	SystemRelayIP string     `json:"systemRelayIp"`
	MTU           int        `json:"mtu"`
	Peers         []PeerSpec `json:"peers"`
}

// ConfigureServerResponse is returned by POST /v1/configure.
type ConfigureServerResponse struct {
	Applied   bool   `json:"applied"`
	Interface string `json:"interface"`
	PublicKey string `json:"publicKey"`
	PeerCount int    `json:"peerCount"`
}

// UpsertPeerRequest live-adds, updates, or atomically rotates a single WireGuard peer.
type UpsertPeerRequest struct {
	Peer             PeerSpec `json:"peer"`
	ReplacePublicKey string   `json:"replacePublicKey,omitempty"`
}

// PeerStatus captures live kernel WireGuard peer telemetry from `wg show wg0 dump`.
type PeerStatus struct {
	PublicKey           string     `json:"publicKey"`
	Endpoint            string     `json:"endpoint,omitempty"`
	AllowedIPs          []string   `json:"allowedIps,omitempty"`
	LastHandshakeAt     *time.Time `json:"lastHandshakeAt,omitempty"`
	HandshakeAgeSeconds *int64     `json:"handshakeAgeSeconds,omitempty"`
	Connected           bool       `json:"connected"`
	RxBytes             uint64     `json:"rxBytes"`
	TxBytes             uint64     `json:"txBytes"`
}

// ServerStatusResponse is returned by GET /v1/status.
type ServerStatusResponse struct {
	Configured    bool         `json:"configured"`
	Interface     string       `json:"interface"`
	PublicKey     string       `json:"publicKey,omitempty"`
	ListenPort    int          `json:"listenPort,omitempty"`
	UptimeSeconds int64        `json:"uptimeSeconds"`
	RxBytes       uint64       `json:"rxBytes"`
	TxBytes       uint64       `json:"txBytes"`
	Peers         []PeerStatus `json:"peers"`
}

// AgentAddress returns the canonical HTTP base URL for a site's WireGate container on Docker bridge.
func AgentAddress(containerName string) string {
	return fmt.Sprintf("http://%s:9100", containerName)
}

// Client is a lightweight authenticated HTTP client for communicating with a WireGate container.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

func NewClient(baseURL, token string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    &http.Client{Timeout: timeout},
	}
}

// HTTPStatusError is returned when WireGate responds with a non-2xx HTTP status.
type HTTPStatusError struct {
	Method     string
	Path       string
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("WireGate %s %s returned %d: %s", e.Method, e.Path, e.StatusCode, e.Body)
}

func (c *Client) do(ctx context.Context, method, path string, in any, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return &HTTPStatusError{
			Method:     method,
			Path:       path,
			StatusCode: resp.StatusCode,
			Body:       strings.TrimSpace(string(msg)),
		}
	}
	if out != nil && resp.StatusCode != http.StatusNoContent {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func (c *Client) ConfigureServer(ctx context.Context, req ConfigureServerRequest) (*ConfigureServerResponse, error) {
	var resp ConfigureServerResponse
	if err := c.do(ctx, http.MethodPost, "/v1/configure", req, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

func (c *Client) UpsertPeer(ctx context.Context, req UpsertPeerRequest) error {
	return c.do(ctx, http.MethodPost, "/v1/peers", req, nil)
}

func (c *Client) RemovePeer(ctx context.Context, publicKey string) error {
	return c.do(ctx, http.MethodDelete, "/v1/peers", map[string]string{"publicKey": publicKey}, nil)
}

func (c *Client) GetStatus(ctx context.Context) (*ServerStatusResponse, error) {
	var resp ServerStatusResponse
	if err := c.do(ctx, http.MethodGet, "/v1/status", nil, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
