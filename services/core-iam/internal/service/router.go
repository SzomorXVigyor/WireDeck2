package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
)

// RouterInfoView is what a MikroTik router reports about itself over its REST API.
// Every field is optional: RouterOS versions differ in which keys they return.
type RouterInfoView struct {
	Identity         string `json:"identity"`
	Version          string `json:"version"`
	BoardName        string `json:"boardName"`
	Architecture     string `json:"architecture"`
	Uptime           string `json:"uptime"`
	FreeHddSpace     int64  `json:"freeHddSpace"`
	TotalHddSpace    int64  `json:"totalHddSpace"`
	Channel          string `json:"channel"`
	InstalledVersion string `json:"installedVersion"`
	LatestVersion    string `json:"latestVersion"`
	UpdateStatus     string `json:"updateStatus"`
	UpdateAvailable  bool   `json:"updateAvailable"`
	// UpdateIsDowngrade: the selected channel's latest version is OLDER than the installed one.
	// RouterOS still reports "New version is available" and installing really downgrades.
	UpdateIsDowngrade bool `json:"updateIsDowngrade"`
}

// RouterUpdateChannels are the RouterOS release channels an admin may select for a router.
// long-term is the default the generated script sets (mikrotik_templates/02-base-common.txt).
// RouterOS also has testing and development; those are deliberately not selectable here.
var RouterUpdateChannels = []string{"long-term", "stable"}

const (
	routerInfoTimeoutSeconds    = 10
	routerCheckTimeoutSeconds   = 20
	routerInstallTimeoutSeconds = 10

	// Shown whenever the router refuses the service login, including before the section was ever applied.
	routerServiceRemedy = "the router rejected the WireDeck service login - download the router .rsc and apply its last section (WireDeck service access) in a RouterOS terminal"
)

var routerInfoCalls = []internalclient.RouterRESTCall{
	{Method: http.MethodGet, Path: "/rest/system/resource"},
	{Method: http.MethodGet, Path: "/rest/system/identity"},
	{Method: http.MethodGet, Path: "/rest/system/package/update"},
}

// GetRouterInfo reads version, hardware and update state from a primary MikroTik router peer.
func (s *IAMService) GetRouterInfo(ctx context.Context, siteID, peerID uuid.UUID) (*RouterInfoView, error) {
	results, err := s.routerREST(ctx, siteID, peerID, routerInfoTimeoutSeconds, routerInfoCalls)
	if err != nil {
		return nil, err
	}
	for _, res := range results {
		if err := routerCallError(res); err != nil {
			return nil, err
		}
	}
	info := buildRouterInfo(results)
	return &info, nil
}

// CheckRouterUpdates asks the router to look for a newer RouterOS version, then returns fresh info.
func (s *IAMService) CheckRouterUpdates(ctx context.Context, siteID, peerID uuid.UUID) (*RouterInfoView, error) {
	// The body of the check call's reply is not relied on (a list of progress snapshots); the update
	// menu read by GetRouterInfo afterwards is the source of truth. A slow or cut-off check is
	// tolerated for the same reason, but a refusal by the router (for example a service user
	// without the needed policies) must be shown, not hidden behind "not checked yet".
	results, err := s.routerREST(ctx, siteID, peerID, routerCheckTimeoutSeconds, []internalclient.RouterRESTCall{
		{Method: http.MethodPost, Path: "/rest/system/package/update/check-for-updates", Body: json.RawMessage(`{}`)},
	})
	switch {
	case err == nil:
		if err := routerCallError(results[0]); err != nil {
			return nil, err
		}
	case !errors.Is(err, errRouterCallInterrupted) && !errors.Is(err, errRouterTimeout):
		return nil, err
	}
	return s.GetRouterInfo(ctx, siteID, peerID)
}

// SetRouterUpdateChannel changes the router's release channel, then checks that channel so the
// reported latest version never belongs to the previous one (RouterOS clears it on a change).
func (s *IAMService) SetRouterUpdateChannel(ctx context.Context, siteID, peerID, actorID uuid.UUID, channel string) (*RouterInfoView, error) {
	if !slices.Contains(RouterUpdateChannels, channel) {
		return nil, api.ValidationErrorf("update channel must be one of: %s", strings.Join(RouterUpdateChannels, ", "))
	}
	body, _ := json.Marshal(map[string]string{"channel": channel})
	results, err := s.routerREST(ctx, siteID, peerID, routerInfoTimeoutSeconds, []internalclient.RouterRESTCall{
		{Method: http.MethodPost, Path: "/rest/system/package/update/set", Body: body},
	})
	if err != nil {
		return nil, err
	}
	if err := routerCallError(results[0]); err != nil {
		return nil, err
	}
	slog.Info("router_update_channel_changed", "actor_user_id", actorID, "site_id", siteID, "peer_id", peerID, "channel", channel)
	return s.CheckRouterUpdates(ctx, siteID, peerID)
}

// InstallRouterUpdate starts the standard RouterOS package update. The router downloads the
// package over its own uplink and reboots, so the site drops for a few minutes.
func (s *IAMService) InstallRouterUpdate(ctx context.Context, siteID, peerID, actorID uuid.UUID) error {
	info, err := s.GetRouterInfo(ctx, siteID, peerID)
	if err != nil {
		return err
	}
	if routerUpdateInProgress(info.UpdateStatus) {
		return fmt.Errorf("%w: an update is already in progress on this router", ErrConflict)
	}
	if !info.UpdateAvailable {
		return fmt.Errorf("%w: no newer RouterOS version is known for this router - run Check for updates first", ErrConflict)
	}
	// /execute runs the install as a detached job, so it survives this HTTP request ending.
	results, err := s.routerREST(ctx, siteID, peerID, routerInstallTimeoutSeconds, []internalclient.RouterRESTCall{
		{Method: http.MethodPost, Path: "/rest/execute", Body: json.RawMessage(`{"script":"/system package update install"}`)},
	})
	if err != nil {
		return err
	}
	if err := routerCallError(results[0]); err != nil {
		return err
	}
	slog.Info("router_update_install_started",
		"actor_user_id", actorID, "site_id", siteID, "peer_id", peerID, "channel", info.Channel,
		"installed_version", info.InstalledVersion, "target_version", info.LatestVersion, "downgrade", info.UpdateIsDowngrade)
	return nil
}

// routerUpdateInProgress reads RouterOS's free-text update status. Seen on 7.20: "calculating
// download size...", "Downloaded 45% (12.3MiB)". "Downloaded, please reboot router to upgrade it"
// is a finished manual download, not a running one, and must not block an install.
func routerUpdateInProgress(status string) bool {
	st := strings.ToLower(status)
	return strings.Contains(st, "download") && !strings.Contains(st, "reboot")
}

// errRouterCallInterrupted marks a call whose HTTP exchange broke off (or ran out of time) after
// the router was reached; errRouterTimeout one that never got as far as an answer.
var (
	errRouterCallInterrupted = fmt.Errorf("%w: the connection to the router was interrupted or timed out", ErrRouterUnavailable)
	errRouterTimeout         = fmt.Errorf("%w: no answer in time - the site tunnel or the router is not responding", ErrRouterUnavailable)
)

// routerREST checks that the peer is a manageable router, then sends the REST calls through the
// orchestrator node that hosts the site's tunnel. A returned error is always safe to show to an admin.
func (s *IAMService) routerREST(ctx context.Context, siteID, peerID uuid.UUID, timeoutSeconds int, calls []internalclient.RouterRESTCall) ([]internalclient.RouterRESTResult, error) {
	site := new(models.Site)
	if err := s.db.NewSelect().Model(site).Where("id = ?", siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	srv, _, err := s.loadSiteVPNServerWithNode(ctx, siteID)
	if err != nil {
		return nil, err
	}
	peer := new(models.SiteVPNPeer)
	if err := s.db.NewSelect().Model(peer).Where("id = ? AND site_id = ?", peerID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !peerUsesMikrotikRSC(*peer) || peer.ParentPeerID != nil {
		return nil, api.NewValidationError("router management is only available for primary MikroTik router endpoints")
	}
	switch {
	case !peer.IsEnabled:
		return nil, fmt.Errorf("%w: this endpoint is disabled", ErrConflict)
	case !srv.IsActive:
		return nil, fmt.Errorf("%w: the site VPN server is stopped", ErrConflict)
	case !site.IsActive:
		return nil, fmt.Errorf("%w: the site is not active, so its tunnel is stopped", ErrConflict)
	}
	secrets, err := s.decryptPeerSecrets(peer.SecretsEncrypted)
	if err != nil {
		return nil, err
	}
	if secrets.ServicePassword == "" {
		return nil, api.NewValidationError(routerServiceRemedy)
	}

	// The runner lives on the site's tunnel node, which can differ from the VPN server's node.
	tunnelNode := new(models.VPNNode)
	if err := s.db.NewSelect().Model(tunnelNode).Where("id = ?", site.TunnelNodeID).Scan(ctx); err != nil {
		return nil, fmt.Errorf("%w: the site's tunnel node is not registered", ErrRouterUnavailable)
	}
	client := internalclient.NewHTTPClient(tunnelNode.APIURL, s.cfg.InternalAPIToken, time.Duration(timeoutSeconds+10)*time.Second)

	var resp internalclient.RouterRESTResponse
	code, err := client.DoJSON(ctx, http.MethodPost, "/runners/"+siteID.String()+"/routeros/rest", internalclient.RouterRESTRequest{
		Host:           peer.AssignedIP,
		Port:           wireguard.MikrotikRESTPort,
		Username:       wireguard.MikrotikServiceUser,
		Password:       secrets.ServicePassword,
		Calls:          calls,
		TimeoutSeconds: timeoutSeconds,
	}, &resp)
	if err != nil {
		slog.Warn("router_rest_node_call_failed", "site_id", siteID, "peer_id", peerID, "node", tunnelNode.Name, "status", code, "error", err)
		switch code {
		case http.StatusServiceUnavailable:
			return nil, fmt.Errorf("%w: the site tunnel is not running", ErrRouterUnavailable)
		case http.StatusBadGateway:
			return nil, fmt.Errorf("%w: the router did not answer on %s:%d over the site VPN", ErrRouterUnavailable, peer.AssignedIP, wireguard.MikrotikRESTPort)
		case http.StatusGatewayTimeout:
			return nil, errRouterTimeout
		case http.StatusNotFound:
			return nil, fmt.Errorf("%w: the site tunnel is not provisioned on its node (or the node needs an update)", ErrRouterUnavailable)
		case 0:
			return nil, fmt.Errorf("%w: the orchestrator node %s is not reachable", ErrRouterUnavailable, tunnelNode.Name)
		default:
			return nil, fmt.Errorf("%w: the orchestrator node %s rejected the request", ErrRouterUnavailable, tunnelNode.Name)
		}
	}
	if len(resp.Results) == 0 {
		return nil, errRouterCallInterrupted
	}
	for _, res := range resp.Results {
		if res.Error != "" {
			slog.Warn("router_rest_call_interrupted", "site_id", siteID, "peer_id", peerID, "error", res.Error)
			return nil, errRouterCallInterrupted
		}
		// Never pass a router 401 through: the SPA would treat it as an expired session.
		if res.Status == http.StatusUnauthorized {
			return nil, api.NewValidationError(routerServiceRemedy)
		}
	}
	if len(resp.Results) < len(calls) {
		return nil, errRouterCallInterrupted
	}
	return resp.Results, nil
}

// routerCallError turns a non-2xx answer from the router into a message an admin can act on.
func routerCallError(res internalclient.RouterRESTResult) error {
	if res.Status >= 200 && res.Status < 300 {
		return nil
	}
	obj := restObject(res.Body)
	msg := strings.TrimSpace(strings.TrimSpace(obj["message"]) + " " + strings.TrimSpace(obj["detail"]))
	if msg == "" {
		msg = http.StatusText(res.Status)
	}
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return api.ValidationErrorf("the router refused the request (%d): %s", res.Status, msg)
}

// buildRouterInfo maps the three info calls (resource, identity, package update) to the view.
// Missing results or keys simply leave fields empty.
func buildRouterInfo(results []internalclient.RouterRESTResult) RouterInfoView {
	var resource, identity, update map[string]string
	if len(results) > 0 {
		resource = restObject(results[0].Body)
	}
	if len(results) > 1 {
		identity = restObject(results[1].Body)
	}
	if len(results) > 2 {
		update = restObject(results[2].Body)
	}
	info := RouterInfoView{
		Identity:         identity["name"],
		Version:          resource["version"],
		BoardName:        resource["board-name"],
		Architecture:     resource["architecture-name"],
		Uptime:           resource["uptime"],
		Channel:          update["channel"],
		InstalledVersion: update["installed-version"],
		LatestVersion:    update["latest-version"],
		UpdateStatus:     update["status"],
	}
	info.FreeHddSpace, _ = strconv.ParseInt(resource["free-hdd-space"], 10, 64)
	info.TotalHddSpace, _ = strconv.ParseInt(resource["total-hdd-space"], 10, 64)
	info.UpdateAvailable = info.LatestVersion != "" && info.LatestVersion != info.InstalledVersion
	if cmp, ok := compareRouterVersions(info.LatestVersion, info.InstalledVersion); ok {
		info.UpdateIsDowngrade = info.UpdateAvailable && cmp < 0
	}
	return info
}

// RouterOS versions look like 7.25.2, 7.21 or 7.26beta8 (alpha < beta < rc < release).
var routerVersionRe = regexp.MustCompile(`^(\d+)\.(\d+)(?:\.(\d+))?(?:(alpha|beta|rc)(\d+))?`)

// compareRouterVersions returns -1, 0 or 1 for a < b, a == b, a > b; ok is false when either
// string is not a RouterOS version, in which case the caller must not guess a direction.
func compareRouterVersions(a, b string) (cmp int, ok bool) {
	key := func(v string) ([]int, bool) {
		m := routerVersionRe.FindStringSubmatch(v)
		if m == nil {
			return nil, false
		}
		k := make([]int, 5)
		for i, part := range []string{m[1], m[2], m[3]} {
			k[i], _ = strconv.Atoi(part)
		}
		k[3] = map[string]int{"alpha": 0, "beta": 1, "rc": 2, "": 3}[m[4]]
		k[4], _ = strconv.Atoi(m[5])
		return k, true
	}
	ka, okA := key(a)
	kb, okB := key(b)
	if !okA || !okB {
		return 0, false
	}
	return slices.Compare(ka, kb), true
}

// restObject reads a RouterOS REST body as a flat string map. RouterOS returns either one object
// or a list of objects (the last one is the most recent state); values are normally strings.
func restObject(raw json.RawMessage) map[string]string {
	out := map[string]string{}
	if len(raw) == 0 {
		return out
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		var list []map[string]any
		if err := json.Unmarshal(raw, &list); err != nil || len(list) == 0 {
			return out
		}
		obj = list[len(list)-1]
	}
	for k, v := range obj {
		switch t := v.(type) {
		case string:
			out[k] = t
		case float64:
			out[k] = strconv.FormatFloat(t, 'f', -1, 64)
		case nil:
		default:
			out[k] = strings.Trim(fmt.Sprint(t), `"`)
		}
	}
	return out
}
