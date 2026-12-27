package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
	"wiredeck/services/webview-engine/internal/engine"
)

// registerMemberRoutes adds the live workspace, register writes, WebSocket tickets and history queries (Site Member).
func registerMemberRoutes(memberGroup huma.API, svc *engine.Service, cache *sitecache.Cache) {
	type WorkspaceOutput struct {
		Body struct {
			Dashboards []DashboardDTO `json:"dashboards"`
			Mappings   []MappingDTO   `json:"mappings"`
			Devices    []DeviceDTO    `json:"devices"`
		}
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewGetWorkspace",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/workspace",
		Summary:     "Fetch site or sub-site portal dashboards, widgets, mappings, and write capability (Site Member)",
		Tags:        []string{"WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*WorkspaceOutput, error) {
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)

		if authz != nil && authz.ScopeType == "PORTAL" && authz.PortalID != nil {
			dashboards, mappings, err := svc.PortalWorkspaceData(ctx, authz)
			if err != nil {
				return nil, mapError(err)
			}
			isOp := authz.Role == "SITE_OPERATOR" || authz.IsPlatformAdmin
			out := &WorkspaceOutput{}
			out.Body.Dashboards = make([]DashboardDTO, len(dashboards))
			for i, d := range dashboards {
				out.Body.Dashboards[i] = toDashboardDTO(d)
			}
			out.Body.Mappings = make([]MappingDTO, len(mappings))
			for i, m := range mappings {
				if isOp {
					out.Body.Mappings[i] = toMappingDTO(m)
				} else {
					out.Body.Mappings[i] = toSanitizedPortalMappingDTO(m, *authz.PortalID)
				}
			}
			out.Body.Devices = []DeviceDTO{}
			return out, nil
		}

		dashboards, err := svc.ListDashboards(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		mappings, err := svc.ListMappings(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		devices, err := svc.ListDevices(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}

		out := &WorkspaceOutput{}
		out.Body.Dashboards = make([]DashboardDTO, len(dashboards))
		for i, d := range dashboards {
			out.Body.Dashboards[i] = toDashboardDTO(d)
		}
		out.Body.Mappings = make([]MappingDTO, len(mappings))
		for i, m := range mappings {
			out.Body.Mappings[i] = toMappingDTO(m)
		}
		out.Body.Devices = make([]DeviceDTO, len(devices))
		for i, d := range devices {
			out.Body.Devices[i] = toDeviceDTO(d)
		}
		return out, nil
	})

	type WriteInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			MappingID uuid.UUID `json:"mappingId" format:"uuid"`
			Value     float64   `json:"value"`
			PulseMs   int       `json:"pulseMs,omitempty" minimum:"0" maximum:"60000"`
		}
	}
	type WriteOutput struct {
		Body struct {
			Status string `json:"status"`
		}
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewWriteRegister",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/write",
		Summary:     "Write a value (or timed pulse) to a writable register via its protocol provider",
		Tags:        []string{"WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *WriteInput) (*WriteOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		userID, _ := uuid.Parse(claims.Subject)
		var err error
		if authz != nil && authz.ScopeType == "PORTAL" {
			err = svc.WritePortalRegister(ctx, userID, authz, in.Body.MappingID, in.Body.Value, in.Body.PulseMs)
		} else {
			err = svc.WriteRegister(ctx, in.SiteID, userID, authz, in.Body.MappingID, in.Body.Value, in.Body.PulseMs)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &WriteOutput{}
		out.Body.Status = "ok"
		return out, nil
	})

	type WSTicketOutput struct {
		Body struct {
			Ticket    string    `json:"ticket"`
			ExpiresAt time.Time `json:"expiresAt"`
		}
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewCreateWSTicket",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/ws-ticket",
		Summary:     "Mint a single-use 30s WebSocket ticket for live WebView telemetry",
		Tags:        []string{"WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*WSTicketOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		userID, _ := uuid.Parse(claims.Subject)
		tok, exp, err := svc.IssueWSTicket(in.SiteID, userID, authz)
		if err != nil {
			return nil, mapError(err)
		}
		out := &WSTicketOutput{}
		out.Body.Ticket = tok
		out.Body.ExpiresAt = exp
		return out, nil
	})

	// History query and configured keys (Site Member+)
	type HistoryKeysOutput struct {
		Body struct {
			Keys []engine.HistoryKeyInfo `json:"keys"`
		}
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewListHistoryKeys",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/history/keys",
		Summary:     "List register keys enabled for history archival on a site or sub-site portal (Site Member)",
		Tags:        []string{"WebView History"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*HistoryKeysOutput, error) {
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		var keys []engine.HistoryKeyInfo
		var err error
		if authz != nil && authz.ScopeType == "PORTAL" {
			keys, err = svc.ListPortalHistoryKeys(ctx, authz)
		} else {
			keys, err = svc.ListHistoryKeys(ctx, in.SiteID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &HistoryKeysOutput{}
		out.Body.Keys = keys
		return out, nil
	})

	type QueryHistoryInput struct {
		SiteID     uuid.UUID `path:"siteId" format:"uuid"`
		MappingIDs string    `query:"mappingIds" doc:"Comma-separated registerMappingId UUIDs"`
		From       string    `query:"from" doc:"Start timestamp (RFC3339)"`
		To         string    `query:"to" doc:"End timestamp (RFC3339)"`
	}
	type QueryHistoryOutput struct {
		Body engine.HistoryQueryResponse
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewQueryHistory",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/history",
		Summary:     "Query TimescaleDB register history with automatic resolution selection (raw / 1m / 5m / 1h / 6h)",
		Tags:        []string{"WebView History"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *QueryHistoryInput) (*QueryHistoryOutput, error) {
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		ids, from, to, err := parseHistoryQueryParams(in.MappingIDs, in.From, in.To)
		if err != nil {
			return nil, huma.Error400BadRequest(err.Error())
		}
		var res *engine.HistoryQueryResponse
		if authz != nil && authz.ScopeType == "PORTAL" {
			res, err = svc.QueryPortalHistory(ctx, authz, ids, from, to)
		} else {
			res, err = svc.QueryHistory(ctx, in.SiteID, ids, from, to)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return &QueryHistoryOutput{Body: *res}, nil
	})
}
