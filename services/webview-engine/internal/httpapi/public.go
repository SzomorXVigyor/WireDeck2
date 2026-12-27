package httpapi

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
	"wiredeck/pkg/telemetry"
	"wiredeck/pkg/version"
	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/history"
	"wiredeck/services/webview-engine/internal/importer"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/vconf"
)

type authzCtxKey struct{}

// DTOs

type DeviceDTO struct {
	ID        uuid.UUID `json:"id"`
	SiteID    uuid.UUID `json:"siteId"`
	Name      string    `json:"name"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	Protocol  string    `json:"protocol"`
	IsActive  bool      `json:"isActive"`
	CreatedAt time.Time `json:"createdAt"`
}

func toDeviceDTO(d models.Device) DeviceDTO {
	return DeviceDTO{
		ID:        d.ID,
		SiteID:    d.SiteID,
		Name:      d.Name,
		Host:      d.Host,
		Port:      d.Port,
		Protocol:  d.Protocol,
		IsActive:  d.IsActive,
		CreatedAt: d.CreatedAt,
	}
}

type MappingDTO struct {
	ID                 uuid.UUID      `json:"id"`
	DeviceID           uuid.UUID      `json:"deviceId,omitempty"`
	SiteID             uuid.UUID      `json:"siteId"`
	Name               string         `json:"name"`
	ProtocolAttributes map[string]any `json:"protocolAttributes"`
	IsActive           bool           `json:"isActive"`
}

func toMappingDTO(m models.RegisterMapping) MappingDTO {
	attrs := m.ProtocolAttributes
	if attrs == nil {
		attrs = map[string]any{}
	}
	return MappingDTO{
		ID:                 m.ID,
		DeviceID:           m.DeviceID,
		SiteID:             m.SiteID,
		Name:               m.Name,
		ProtocolAttributes: attrs,
		IsActive:           m.IsActive,
	}
}

// toSanitizedPortalMappingDTO strips internal Modbus addressing (slaveAddress, functionCode,
// registerAddress, wordOrder, deviceId) while keeping logical name and UI-rendering metadata
// (unit, precision, write bounds, accessMode, dataType).
func toSanitizedPortalMappingDTO(m models.RegisterMapping, portalID uuid.UUID) MappingDTO {
	safeAttrs := map[string]any{}
	if m.ProtocolAttributes != nil {
		for _, k := range []string{"unit", "precision", "writeMin", "writeMax", "accessMode", "dataType"} {
			if v, ok := m.ProtocolAttributes[k]; ok {
				safeAttrs[k] = v
			}
		}
	}
	return MappingDTO{
		ID:                 m.ID,
		SiteID:             portalID,
		Name:               m.Name,
		ProtocolAttributes: safeAttrs,
		IsActive:           m.IsActive,
	}
}

type HistoryEntryDTO struct {
	ID                  uuid.UUID `json:"id"`
	SiteID              uuid.UUID `json:"siteId"`
	RegisterMappingID   uuid.UUID `json:"registerMappingId"`
	PollIntervalSeconds int       `json:"pollIntervalSeconds"`
	RetentionDays       int       `json:"retentionDays"`
	IsActive            bool      `json:"isActive"`
	CreatedAt           time.Time `json:"createdAt"`
}

func toHistoryEntryDTO(he models.HistoryEntry) HistoryEntryDTO {
	return HistoryEntryDTO{
		ID:                  he.ID,
		SiteID:              he.SiteID,
		RegisterMappingID:   he.RegisterMappingID,
		PollIntervalSeconds: he.PollIntervalSeconds,
		RetentionDays:       he.RetentionDays,
		IsActive:            he.IsActive,
		CreatedAt:           he.CreatedAt,
	}
}

type WidgetDTO struct {
	ID                uuid.UUID      `json:"id"`
	DashboardID       uuid.UUID      `json:"dashboardId"`
	RegisterMappingID *uuid.UUID     `json:"registerMappingId,omitempty"`
	Name              string         `json:"name"`
	WidgetType        string         `json:"widgetType"`
	SortOrder         int            `json:"sortOrder"`
	Style             map[string]any `json:"style"`
	Extra             map[string]any `json:"extra"`
}

func toWidgetDTO(w models.Widget) WidgetDTO {
	st := w.Style
	if st == nil {
		st = map[string]any{}
	}
	ex := w.Extra
	if ex == nil {
		ex = map[string]any{}
	}
	return WidgetDTO{
		ID:                w.ID,
		DashboardID:       w.DashboardID,
		RegisterMappingID: w.RegisterMappingID,
		Name:              w.Name,
		WidgetType:        w.WidgetType,
		SortOrder:         w.SortOrder,
		Style:             st,
		Extra:             ex,
	}
}

type DashboardDTO struct {
	ID             uuid.UUID      `json:"id"`
	SiteID         uuid.UUID      `json:"siteId"`
	Name           string         `json:"name"`
	Layout         map[string]any `json:"layout"`
	IsDefault      bool           `json:"isDefault"`
	SortOrder      int            `json:"sortOrder"`
	PollIntervalMs int            `json:"pollIntervalMs"`
	Widgets        []WidgetDTO    `json:"widgets"`
}

func toDashboardDTO(d models.Dashboard) DashboardDTO {
	ws := make([]WidgetDTO, len(d.Widgets))
	for i, w := range d.Widgets {
		ws[i] = toWidgetDTO(w)
	}
	ly := d.Layout
	if ly == nil {
		ly = map[string]any{}
	}
	pollMs := d.PollIntervalMs
	if pollMs < 1000 {
		pollMs = 1000
	}
	return DashboardDTO{
		ID:             d.ID,
		SiteID:         d.SiteID,
		Name:           d.Name,
		Layout:         ly,
		IsDefault:      d.IsDefault,
		SortOrder:      d.SortOrder,
		PollIntervalMs: pollMs,
		Widgets:        ws,
	}
}

// NewPublicRouter builds the Huma v2 public router (:8080) with strict
// Site Member vs Site Operator separation and pre-upgrade authenticated WebSocket streaming.
func NewPublicRouter(svc *engine.Service, hub *engine.TelemetryHub, verifier *auth.Verifier, cache *sitecache.Cache, enableDocs bool) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	// Multiplexed telemetry WebSocket authenticated via single-use 30s ticket BEFORE upgrade.
	r.Get("/api/v1/webview/stream", func(w http.ResponseWriter, req *http.Request) {
		rawTicket := req.URL.Query().Get("ticket")
		if rawTicket == "" {
			http.Error(w, "missing ticket", http.StatusUnauthorized)
			return
		}
		ticket, err := svc.PrepareWS(req.Context(), rawTicket)
		if err != nil {
			if errors.Is(err, engine.ErrInvalidTicket) {
				http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
			} else {
				http.Error(w, "site WebView access denied", http.StatusForbidden)
			}
			return
		}
		ws, err := websocket.Accept(w, req, &websocket.AcceptOptions{
			InsecureSkipVerify: true,
		})
		if err != nil {
			return
		}
		hub.ServeConn(req.Context(), ws, ticket)
	})

	// Authenticated CSV history export endpoint (raw HTTP response for file download)
	r.Get("/api/v1/webview/sites/{siteId}/history/export.csv", func(w http.ResponseWriter, req *http.Request) {
		rawAuth := req.Header.Get("Authorization")
		if len(rawAuth) < 8 || rawAuth[:7] != "Bearer " {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		claims, err := verifier.Verify(req.Context(), rawAuth[7:])
		if err != nil {
			http.Error(w, "invalid or expired token", http.StatusUnauthorized)
			return
		}
		siteID, err := uuid.Parse(chi.URLParam(req, "siteId"))
		if err != nil {
			http.Error(w, "invalid siteId", http.StatusBadRequest)
			return
		}
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			http.Error(w, "invalid token subject", http.StatusUnauthorized)
			return
		}
		authz, err := cache.CheckAuthz(req.Context(), siteID, userID)
		if err != nil || !authz.Allowed || !authz.WebviewEnabled {
			http.Error(w, "WebView access denied for this site", http.StatusForbidden)
			return
		}

		mappingIDs, from, to, err := parseHistoryQueryParams(req.URL.Query().Get("mappingIds"), req.URL.Query().Get("from"), req.URL.Query().Get("to"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		var res *engine.HistoryQueryResponse
		if authz.ScopeType == "PORTAL" {
			res, err = svc.QueryPortalHistory(req.Context(), authz, mappingIDs, from, to)
		} else {
			res, err = svc.QueryHistory(req.Context(), siteID, mappingIDs, from, to)
		}
		if err != nil {
			if errors.Is(err, history.ErrHistoryUnavailable) {
				http.Error(w, err.Error(), http.StatusServiceUnavailable)
				return
			}
			if api.IsValidationError(err) {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			slog.Error("history_csv_export_failed", "site_id", siteID, "error", err)
			http.Error(w, "failed to export history", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="history-%s.csv"`, siteID.String()[:8]))
		cw := csv.NewWriter(w)
		_ = cw.Write([]string{"timestamp", "device", "register", "unit", "value", "min", "max", "samples"})
		for _, ser := range res.Series {
			factor := math.Pow10(-ser.Precision)
			decimals := ser.Precision
			if decimals < 0 {
				decimals = 0
			}
			fmtScaled := func(v *float64) string {
				if v == nil {
					return ""
				}
				return strconv.FormatFloat(*v*factor, 'f', decimals, 64)
			}
			for _, pt := range ser.Points {
				_ = cw.Write([]string{
					pt.Time.UTC().Format(time.RFC3339),
					ser.DeviceName,
					ser.RegisterName,
					ser.Unit,
					fmtScaled(pt.Value),
					fmtScaled(pt.Min),
					fmtScaled(pt.Max),
					strconv.FormatInt(pt.Count, 10),
				})
			}
		}
		cw.Flush()
	})

	humaAPI := api.NewHumaAPI(r, "WireDeck WebView Engine API", version.Version, "/api/v1/webview", enableDocs)

	type SiteIDInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
	}

	// Authenticated user cross-site alarm feed (/api/v1/webview/alarms*)
	userGroup := huma.NewGroup(humaAPI)
	userGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier))

	type GlobalAlarmsInput struct {
		SiteID       string `query:"siteId" doc:"Optional site UUID filter"`
		State        string `query:"state" doc:"ACTIVE | CLEARED | ALL"`
		Severity     string `query:"severity" doc:"INFO | WARNING | CRITICAL"`
		Acknowledged string `query:"acknowledged" doc:"true | false"`
		Limit        int    `query:"limit" minimum:"0" maximum:"1000"`
		Offset       int    `query:"offset" minimum:"0"`
	}
	type AlarmEventsOutput struct {
		Body struct {
			Events        []engine.AlarmEventView `json:"events"`
			Summary       engine.AlarmSummary     `json:"summary"`
			UsersResolved bool                    `json:"usersResolved"`
		}
	}
	huma.Register(userGroup, huma.Operation{
		OperationID: "webviewListGlobalAlarms",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/alarms",
		Summary:     "List alarm events across all sites accessible to the current user",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *GlobalAlarmsInput) (*AlarmEventsOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		var siteFilter *uuid.UUID
		if s := strings.TrimSpace(in.SiteID); s != "" {
			parsed, err := uuid.Parse(s)
			if err != nil {
				return nil, huma.Error400BadRequest("invalid siteId")
			}
			siteFilter = &parsed
		}
		events, summary, usersResolved, err := svc.ListGlobalAlarmEvents(ctx, userID, engine.AlarmEventFilter{
			SiteID:       siteFilter,
			State:        in.State,
			Severity:     in.Severity,
			Acknowledged: in.Acknowledged,
			Limit:        in.Limit,
			Offset:       in.Offset,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &AlarmEventsOutput{}
		out.Body.Events = events
		out.Body.Summary = summary
		out.Body.UsersResolved = usersResolved
		return out, nil
	})

	type GlobalAlarmSummaryOutput struct {
		Body struct {
			Summary       engine.AlarmSummary            `json:"summary"`
			BySite        map[string]int                 `json:"bySite"`
			BySiteSummary map[string]engine.AlarmSummary `json:"bySiteSummary"`
		}
	}
	huma.Register(userGroup, huma.Operation{
		OperationID: "webviewGlobalAlarmSummary",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/alarms/summary",
		Summary:     "Lightweight active and unacknowledged alarm counts globally and per site for navigation badges and site cards",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*GlobalAlarmSummaryOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		sum, bySite, bySiteSummary, err := svc.GetGlobalAlarmSummary(ctx, userID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &GlobalAlarmSummaryOutput{}
		out.Body.Summary = sum
		out.Body.BySite = bySite
		out.Body.BySiteSummary = bySiteSummary
		return out, nil
	})

	// Site Member endpoints (/api/v1/webview/sites/{siteId}/*)
	memberGroup := huma.NewGroup(humaAPI)
	memberGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier), humaSiteAuthzMiddleware(humaAPI, cache, false))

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

	// Site alarms feed and acknowledgement (Site Member+)
	type SiteAlarmsInput struct {
		SiteID       uuid.UUID `path:"siteId" format:"uuid"`
		State        string    `query:"state" doc:"ACTIVE | CLEARED | ALL"`
		Severity     string    `query:"severity" doc:"INFO | WARNING | CRITICAL"`
		Acknowledged string    `query:"acknowledged" doc:"true | false"`
		Limit        int       `query:"limit" minimum:"0" maximum:"1000"`
		Offset       int       `query:"offset" minimum:"0"`
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewListSiteAlarms",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/alarms",
		Summary:     "List alarm events and summary for a specific site or sub-site portal (Site Member)",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteAlarmsInput) (*AlarmEventsOutput, error) {
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		filter := engine.AlarmEventFilter{
			State:        in.State,
			Severity:     in.Severity,
			Acknowledged: in.Acknowledged,
			Limit:        in.Limit,
			Offset:       in.Offset,
		}
		var events []engine.AlarmEventView
		var summary engine.AlarmSummary
		var usersResolved bool
		var err error
		if authz != nil && authz.ScopeType == "PORTAL" {
			events, summary, usersResolved, err = svc.ListPortalAlarmEvents(ctx, authz, filter)
		} else {
			events, summary, usersResolved, err = svc.ListSiteAlarmEvents(ctx, in.SiteID, filter)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &AlarmEventsOutput{}
		out.Body.Events = events
		out.Body.Summary = summary
		out.Body.UsersResolved = usersResolved
		return out, nil
	})

	type AckAlarmInput struct {
		SiteID  uuid.UUID `path:"siteId" format:"uuid"`
		EventID uuid.UUID `path:"eventId" format:"uuid"`
		Body    struct {
			Note string `json:"note,omitempty" maxLength:"500"`
		}
	}
	type AlarmEventOutput struct {
		Body engine.AlarmEventView
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewAckAlarm",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/alarms/{eventId}/ack",
		Summary:     "Acknowledge an alarm event (subject to sub-site alarm policy)",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *AckAlarmInput) (*AlarmEventOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		var ev *engine.AlarmEventView
		if authz != nil && authz.ScopeType == "PORTAL" {
			ev, err = svc.AcknowledgePortalAlarmEvent(ctx, authz, in.EventID, userID, claims.Email, in.Body.Note)
		} else {
			ev, err = svc.AcknowledgeAlarmEvent(ctx, in.SiteID, in.EventID, userID, claims.Email, in.Body.Note)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return &AlarmEventOutput{Body: *ev}, nil
	})

	// Site Operator endpoints (/api/v1/webview/sites/{siteId}/operator/*)
	// Transparently supports both physical sites and sub-site portals (when siteId is a portal ID).
	opGroup := huma.NewGroup(humaAPI)
	opGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier), humaSiteAuthzMiddleware(humaAPI, cache, true))

	resolveOpScope := func(ctx context.Context, inSiteID uuid.UUID) (uuid.UUID, *uuid.UUID, []string) {
		az, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		if az != nil && az.ScopeType == "PORTAL" && az.PortalID != nil {
			pid := *az.PortalID
			return az.SiteID, &pid, az.AllowedEndpoints
		}
		if az != nil {
			return inSiteID, nil, az.LanSubnets
		}
		return inSiteID, nil, nil
	}

	// Devices (name, host, port, protocol)
	type ListDevicesOutput struct {
		Body struct {
			Devices []DeviceDTO `json:"devices"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListDevices",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/devices",
		Summary:     "List devices for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListDevicesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.Device
		var err error
		if portalID != nil {
			res, rErr := svc.ListPortalLinkedResources(ctx, physSiteID, *portalID, subnets)
			if rErr != nil {
				return nil, mapError(rErr)
			}
			list = res.Devices
		} else {
			list, err = svc.ListDevices(ctx, physSiteID)
			if err != nil {
				return nil, mapError(err)
			}
		}
		out := &ListDevicesOutput{}
		out.Body.Devices = make([]DeviceDTO, len(list))
		for i, d := range list {
			out.Body.Devices[i] = toDeviceDTO(d)
		}
		return out, nil
	})

	type CreateDeviceInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name     string `json:"name" minLength:"1" maxLength:"100"`
			Host     string `json:"host" minLength:"3" maxLength:"64"`
			Port     int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			Protocol string `json:"protocol,omitempty" enum:"MODBUS_TCP"`
		}
	}
	type DeviceOutput struct {
		Body DeviceDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateDevice",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/devices",
		Summary:       "Create a device (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateDeviceInput) (*DeviceOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("devices must be created on the parent site and imported into this sub-site")
		}
		d, err := svc.CreateDevice(ctx, engine.CreateDeviceInput{
			SiteID:     physSiteID,
			Name:       in.Body.Name,
			Host:       in.Body.Host,
			Port:       in.Body.Port,
			Protocol:   in.Body.Protocol,
			LanSubnets: subnets,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &DeviceOutput{Body: toDeviceDTO(*d)}, nil
	})

	type UpdateDeviceInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		DeviceID uuid.UUID `path:"deviceId" format:"uuid"`
		Body     struct {
			Name     *string `json:"name,omitempty" minLength:"1" maxLength:"100"`
			Host     *string `json:"host,omitempty" minLength:"3" maxLength:"64"`
			Port     *int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			Protocol *string `json:"protocol,omitempty" enum:"MODBUS_TCP"`
			IsActive *bool   `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateDevice",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/devices/{deviceId}",
		Summary:     "Update a device (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateDeviceInput) (*DeviceOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalDeviceLinked(ctx, physSiteID, *portalID, subnets, in.DeviceID); err != nil {
				return nil, mapError(err)
			}
		}
		d, err := svc.UpdateDevice(ctx, physSiteID, in.DeviceID, engine.UpdateDeviceInput{
			Name:       in.Body.Name,
			Host:       in.Body.Host,
			Port:       in.Body.Port,
			Protocol:   in.Body.Protocol,
			IsActive:   in.Body.IsActive,
			LanSubnets: subnets,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &DeviceOutput{Body: toDeviceDTO(*d)}, nil
	})

	type DeviceIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		DeviceID uuid.UUID `path:"deviceId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteDevice",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/devices/{deviceId}",
		Summary:       "Delete a device on a site or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *DeviceIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalDevice(ctx, physSiteID, *portalID, in.DeviceID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteDevice(ctx, physSiteID, in.DeviceID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	// Register mappings (protocolAttributes validated by provider)
	type ListMappingsOutput struct {
		Body struct {
			Mappings []MappingDTO `json:"mappings"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListMappings",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings",
		Summary:     "List register mappings for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListMappingsOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.RegisterMapping
		var err error
		if portalID != nil {
			res, rErr := svc.ListPortalLinkedResources(ctx, physSiteID, *portalID, subnets)
			if rErr != nil {
				return nil, mapError(rErr)
			}
			list = res.Mappings
		} else {
			list, err = svc.ListMappings(ctx, physSiteID)
			if err != nil {
				return nil, mapError(err)
			}
		}
		out := &ListMappingsOutput{}
		out.Body.Mappings = make([]MappingDTO, len(list))
		for i, m := range list {
			out.Body.Mappings[i] = toMappingDTO(m)
		}
		return out, nil
	})

	type CreateMappingInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceID           uuid.UUID      `json:"deviceId" format:"uuid"`
			Name               string         `json:"name" minLength:"1" maxLength:"100"`
			ProtocolAttributes map[string]any `json:"protocolAttributes"`
		}
	}
	type MappingOutput struct {
		Body MappingDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateMapping",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/mappings",
		Summary:       "Create a register mapping with protocol-specific attributes (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateMappingInput) (*MappingOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("registers must be created on the parent site and imported into this sub-site")
		}
		m, err := svc.CreateMapping(ctx, physSiteID, in.Body.DeviceID, in.Body.Name, in.Body.ProtocolAttributes)
		if err != nil {
			return nil, mapError(err)
		}
		return &MappingOutput{Body: toMappingDTO(*m)}, nil
	})

	type ListRegisterImportFormatsOutput struct {
		Body struct {
			Formats []importer.FormatMetadata `json:"formats"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListMappingImportFormats",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings/import-formats",
		Summary:     "List supported register table import file formats (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListRegisterImportFormatsOutput, error) {
		out := &ListRegisterImportFormatsOutput{}
		out.Body.Formats = svc.ListRegisterImportFormats()
		return out, nil
	})

	type ImportMappingsFileInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceID uuid.UUID `json:"deviceId" format:"uuid"`
			Format   string    `json:"format" minLength:"1" maxLength:"64"`
			Content  string    `json:"content" minLength:"1" maxLength:"2097152"`
			DryRun   bool      `json:"dryRun,omitempty"`
		}
	}
	type ImportMappingsFileOutput struct {
		Body engine.ImportMappingsFileResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorImportMappingsFile",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings/import",
		Summary:     "Preview (dryRun=true) or bulk-import register mappings from a supported register table file for an existing device (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ImportMappingsFileInput) (*ImportMappingsFileOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("register files must be imported on the parent site and then imported into this sub-site")
		}
		res, err := svc.ImportMappingsFromFile(ctx, physSiteID, nil, in.Body.DeviceID, in.Body.Format, []byte(in.Body.Content), in.Body.DryRun)
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportMappingsFileOutput{Body: *res}, nil
	})

	type UpdateMappingInput struct {
		SiteID    uuid.UUID `path:"siteId" format:"uuid"`
		MappingID uuid.UUID `path:"mappingId" format:"uuid"`
		Body      struct {
			DeviceID           *uuid.UUID     `json:"deviceId,omitempty" format:"uuid"`
			Name               *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			ProtocolAttributes map[string]any `json:"protocolAttributes,omitempty"`
			IsActive           *bool          `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateMapping",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings/{mappingId}",
		Summary:     "Update a register mapping (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateMappingInput) (*MappingOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalMappingLinked(ctx, physSiteID, *portalID, subnets, in.MappingID); err != nil {
				return nil, mapError(err)
			}
			if in.Body.DeviceID != nil {
				if err := svc.VerifyPortalDeviceLinked(ctx, physSiteID, *portalID, subnets, *in.Body.DeviceID); err != nil {
					return nil, mapError(err)
				}
			}
		}
		m, err := svc.UpdateMapping(ctx, physSiteID, in.MappingID, engine.UpdateMappingInput{
			DeviceID:           in.Body.DeviceID,
			Name:               in.Body.Name,
			ProtocolAttributes: in.Body.ProtocolAttributes,
			IsActive:           in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &MappingOutput{Body: toMappingDTO(*m)}, nil
	})

	type MappingIDInput struct {
		SiteID    uuid.UUID `path:"siteId" format:"uuid"`
		MappingID uuid.UUID `path:"mappingId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteMapping",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/mappings/{mappingId}",
		Summary:       "Delete a register mapping on a site or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *MappingIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalMapping(ctx, physSiteID, *portalID, in.MappingID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteMapping(ctx, physSiteID, in.MappingID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type TestReadOutput struct {
		Body engine.ValueSample
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorTestReadMapping",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings/{mappingId}/test-read",
		Summary:     "Perform a live test read of a register mapping via its provider (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *MappingIDInput) (*TestReadOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalMappingLinked(ctx, physSiteID, *portalID, subnets, in.MappingID); err != nil {
				return nil, mapError(err)
			}
		}
		sample, err := svc.TestRead(ctx, physSiteID, in.MappingID)
		if err != nil {
			return nil, mapError(err)
		}
		return &TestReadOutput{Body: *sample}, nil
	})

	// Site history storage metrics (used, projected steady-state allocation, configured limits)
	type SiteStorageMetricsOutput struct {
		Body engine.SiteStorageMetrics
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorGetStorageMetrics",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/storage-metrics",
		Summary:     "Get site history storage usage, projected allocation, and quota limits (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteStorageMetricsOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, mapError(engine.ErrForbidden)
		}
		metrics, err := svc.GetSiteStorageMetrics(ctx, physSiteID)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteStorageMetricsOutput{Body: *metrics}, nil
	})

	// Operational WebView write audit trail (Site Member & Site Operator register writes)
	type WriteAuditDTO struct {
		ID                uuid.UUID  `json:"id"`
		SiteID            uuid.UUID  `json:"siteId"`
		DeviceID          *uuid.UUID `json:"deviceId,omitempty"`
		DeviceName        string     `json:"deviceName"`
		RegisterMappingID *uuid.UUID `json:"registerMappingId,omitempty"`
		RegisterName      string     `json:"registerName"`
		Unit              string     `json:"unit,omitempty"`
		Precision         int        `json:"precision"`
		DataType          string     `json:"dataType,omitempty"`
		Value             float64    `json:"value"`
		PulseMs           int        `json:"pulseMs,omitempty"`
		Status            string     `json:"status"`
		ErrorMessage      string     `json:"errorMessage,omitempty"`
		UserID            uuid.UUID  `json:"userId"`
		UserEmail         string     `json:"userEmail,omitempty"`
		UserRole          string     `json:"userRole,omitempty"`
		CreatedAt         time.Time  `json:"createdAt"`
	}
	type ListWriteAuditsInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Limit  int       `query:"limit" minimum:"0" maximum:"200"`
		Before string    `query:"before" doc:"Optional RFC3339 cursor timestamp (returns writes created before this timestamp)"`
		Role   string    `query:"role" enum:",SITE_MEMBER,SITE_OPERATOR"`
		Q      string    `query:"q" maxLength:"120"`
	}
	type ListWriteAuditsOutput struct {
		Body struct {
			Entries       []WriteAuditDTO `json:"entries"`
			UsersResolved bool            `json:"usersResolved"`
			HasMore       bool            `json:"hasMore"`
			NextBefore    *time.Time      `json:"nextBefore,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListWriteAudits",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/write-audits",
		Summary:     "List recent operational WebView register writes for this site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ListWriteAuditsInput) (*ListWriteAuditsOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var before *time.Time
		if rawBefore := strings.TrimSpace(in.Before); rawBefore != "" {
			parsed, err := time.Parse(time.RFC3339Nano, rawBefore)
			if err != nil {
				return nil, huma.Error400BadRequest("invalid before timestamp (RFC3339 required)")
			}
			u := parsed.UTC()
			before = &u
		}
		var matchingUserIDs []uuid.UUID
		emailSearchFailed := false
		if q := strings.TrimSpace(in.Q); q != "" && cache != nil {
			if ids, err := cache.SearchUserIDsByEmail(ctx, q); err == nil {
				matchingUserIDs = ids
			} else {
				emailSearchFailed = true
				slog.Warn("webview_write_audits_user_search_failed", "site_id", physSiteID, "error", err)
			}
		}
		rows, hasMore, err := svc.ListWriteAudits(ctx, engine.ListWriteAuditsFilter{
			SiteID:          physSiteID,
			PortalID:        portalID,
			Role:            in.Role,
			Query:           in.Q,
			MatchingUserIDs: matchingUserIDs,
			Before:          before,
			Limit:           in.Limit,
		})
		if err != nil {
			return nil, mapError(err)
		}
		userIDs := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			userIDs = append(userIDs, r.UserID)
		}
		emails, lookupResolved := svc.LookupUserEmails(ctx, userIDs)
		out := &ListWriteAuditsOutput{}
		out.Body.UsersResolved = !emailSearchFailed && lookupResolved
		out.Body.HasMore = hasMore
		if hasMore && len(rows) > 0 {
			nb := rows[len(rows)-1].CreatedAt.UTC()
			out.Body.NextBefore = &nb
		}
		out.Body.Entries = make([]WriteAuditDTO, len(rows))
		for i, r := range rows {
			out.Body.Entries[i] = WriteAuditDTO{
				ID:                r.ID,
				SiteID:            r.SiteID,
				DeviceID:          r.DeviceID,
				DeviceName:        r.DeviceName,
				RegisterMappingID: r.RegisterMappingID,
				RegisterName:      r.RegisterName,
				Unit:              r.Unit,
				Precision:         r.Precision,
				DataType:          r.DataType,
				Value:             r.Value,
				PulseMs:           r.PulseMs,
				Status:            r.Status,
				ErrorMessage:      r.ErrorMessage,
				UserID:            r.UserID,
				UserEmail:         emails[r.UserID],
				UserRole:          r.UserRole,
				CreatedAt:         r.CreatedAt,
			}
		}
		return out, nil
	})

	// History entries (selected keys, poll interval, retention)
	type ListHistoryEntriesOutput struct {
		Body struct {
			Entries []HistoryEntryDTO `json:"entries"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListHistoryEntries",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/history-entries",
		Summary:     "List selected register history storage entries (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListHistoryEntriesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.HistoryEntry
		var err error
		if portalID != nil {
			res, rErr := svc.ListPortalLinkedResources(ctx, physSiteID, *portalID, subnets)
			if rErr != nil {
				return nil, mapError(rErr)
			}
			list = res.HistoryEntries
		} else {
			list, err = svc.ListHistoryEntries(ctx, physSiteID)
			if err != nil {
				return nil, mapError(err)
			}
		}
		out := &ListHistoryEntriesOutput{}
		out.Body.Entries = make([]HistoryEntryDTO, len(list))
		for i, he := range list {
			out.Body.Entries[i] = toHistoryEntryDTO(he)
		}
		return out, nil
	})

	type CreateHistoryEntryInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			RegisterMappingID   uuid.UUID `json:"registerMappingId" format:"uuid"`
			PollIntervalSeconds int       `json:"pollIntervalSeconds" minimum:"1" maximum:"86400"`
			RetentionDays       int       `json:"retentionDays" minimum:"1" maximum:"365"`
		}
	}
	type HistoryEntryOutput struct {
		Body HistoryEntryDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateHistoryEntry",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/history-entries",
		Summary:       "Add a register to scheduled history archival (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateHistoryEntryInput) (*HistoryEntryOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("history entries must be created on the parent site and imported into this sub-site")
		}
		he, err := svc.CreateHistoryEntry(ctx, physSiteID, in.Body.RegisterMappingID, in.Body.PollIntervalSeconds, in.Body.RetentionDays)
		if err != nil {
			return nil, mapError(err)
		}
		return &HistoryEntryOutput{Body: toHistoryEntryDTO(*he)}, nil
	})

	type UpdateHistoryEntryInput struct {
		SiteID  uuid.UUID `path:"siteId" format:"uuid"`
		EntryID uuid.UUID `path:"entryId" format:"uuid"`
		Body    struct {
			PollIntervalSeconds *int  `json:"pollIntervalSeconds,omitempty" minimum:"1" maximum:"86400"`
			RetentionDays       *int  `json:"retentionDays,omitempty" minimum:"1" maximum:"365"`
			IsActive            *bool `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateHistoryEntry",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/history-entries/{entryId}",
		Summary:     "Update poll interval, retention, or active state of a history entry (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateHistoryEntryInput) (*HistoryEntryOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalHistoryEntryLinked(ctx, physSiteID, *portalID, subnets, in.EntryID); err != nil {
				return nil, mapError(err)
			}
		}
		he, err := svc.UpdateHistoryEntry(ctx, physSiteID, in.EntryID, in.Body.PollIntervalSeconds, in.Body.RetentionDays, in.Body.IsActive)
		if err != nil {
			return nil, mapError(err)
		}
		return &HistoryEntryOutput{Body: toHistoryEntryDTO(*he)}, nil
	})

	type HistoryEntryIDInput struct {
		SiteID  uuid.UUID `path:"siteId" format:"uuid"`
		EntryID uuid.UUID `path:"entryId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteHistoryEntry",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/history-entries/{entryId}",
		Summary:       "Remove a register from scheduled history archival or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *HistoryEntryIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalHistoryEntry(ctx, physSiteID, *portalID, in.EntryID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteHistoryEntry(ctx, physSiteID, in.EntryID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	// Dashboards and widgets (CRUD and reorder)
	type ListDashboardsOutput struct {
		Body struct {
			Dashboards []DashboardDTO `json:"dashboards"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListDashboards",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/dashboards",
		Summary:     "List dashboards and widgets for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListDashboardsOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.Dashboard
		var err error
		if portalID != nil {
			list, err = svc.ListPortalDashboards(ctx, physSiteID, *portalID, subnets)
		} else {
			list, err = svc.ListDashboards(ctx, physSiteID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListDashboardsOutput{}
		out.Body.Dashboards = make([]DashboardDTO, len(list))
		for i, d := range list {
			out.Body.Dashboards[i] = toDashboardDTO(d)
		}
		return out, nil
	})

	type CreateDashboardInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name           string         `json:"name" minLength:"1" maxLength:"100"`
			IsDefault      bool           `json:"isDefault,omitempty"`
			PollIntervalMs int            `json:"pollIntervalMs,omitempty" minimum:"1000" maximum:"60000"`
			Layout         map[string]any `json:"layout,omitempty"`
		}
	}
	type DashboardOutput struct {
		Body DashboardDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateDashboard",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards",
		Summary:       "Create a WebView dashboard page (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateDashboardInput) (*DashboardOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("dashboards must be created on the parent site and imported into this sub-site")
		}
		d, err := svc.CreateDashboard(ctx, physSiteID, in.Body.Name, in.Body.IsDefault, in.Body.PollIntervalMs, in.Body.Layout)
		if err != nil {
			return nil, mapError(err)
		}
		return &DashboardOutput{Body: toDashboardDTO(*d)}, nil
	})

	type UpdateDashboardInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			Name           *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			IsDefault      *bool          `json:"isDefault,omitempty"`
			SortOrder      *int           `json:"sortOrder,omitempty"`
			PollIntervalMs *int           `json:"pollIntervalMs,omitempty" minimum:"1000" maximum:"60000"`
			Layout         map[string]any `json:"layout,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateDashboard",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}",
		Summary:     "Update a WebView dashboard page (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateDashboardInput) (*DashboardOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var d *models.Dashboard
		var err error
		if portalID != nil {
			d, err = svc.UpdatePortalDashboard(ctx, physSiteID, *portalID, in.DashboardID, in.Body.Name, in.Body.IsDefault, in.Body.SortOrder, in.Body.PollIntervalMs, in.Body.Layout)
		} else {
			d, err = svc.UpdateDashboard(ctx, physSiteID, in.DashboardID, in.Body.Name, in.Body.IsDefault, in.Body.SortOrder, in.Body.PollIntervalMs, in.Body.Layout)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return &DashboardOutput{Body: toDashboardDTO(*d)}, nil
	})

	type ReorderDashboardsInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DashboardIDs []uuid.UUID `json:"dashboardIds" minItems:"1" maxItems:"500"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorReorderDashboards",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/reorder",
		Summary:       "Persist display order for site dashboards (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ReorderDashboardsInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var err error
		if portalID != nil {
			err = svc.ReorderPortalDashboards(ctx, physSiteID, *portalID, in.Body.DashboardIDs)
		} else {
			err = svc.ReorderDashboards(ctx, physSiteID, in.Body.DashboardIDs)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type DashboardIDInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteDashboard",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}",
		Summary:       "Delete a WebView dashboard page and its widgets (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *DashboardIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var err error
		if portalID != nil {
			err = svc.UnlinkPortalDashboard(ctx, physSiteID, *portalID, in.DashboardID)
		} else {
			err = svc.DeleteDashboard(ctx, physSiteID, in.DashboardID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type CreateWidgetInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			Name              string         `json:"name" minLength:"1" maxLength:"100"`
			WidgetType        string         `json:"widgetType" enum:"lamp,display,switch,button,number_input,graph,multistate_display,multistate_selector"`
			RegisterMappingID *uuid.UUID     `json:"registerMappingId,omitempty" format:"uuid"`
			SortOrder         int            `json:"sortOrder,omitempty"`
			Style             map[string]any `json:"style,omitempty"`
			Extra             map[string]any `json:"extra,omitempty"`
		}
	}
	type WidgetOutput struct {
		Body WidgetDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateWidget",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}/widgets",
		Summary:       "Add a widget to a dashboard (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateWidgetInput) (*WidgetOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("widgets must be added on the parent site")
		}
		wModel := &models.Widget{
			RegisterMappingID: in.Body.RegisterMappingID,
			Name:              in.Body.Name,
			WidgetType:        in.Body.WidgetType,
			SortOrder:         in.Body.SortOrder,
			Style:             in.Body.Style,
			Extra:             in.Body.Extra,
		}
		w, err := svc.CreateWidget(ctx, physSiteID, in.DashboardID, wModel)
		if err != nil {
			return nil, mapError(err)
		}
		return &WidgetOutput{Body: toWidgetDTO(*w)}, nil
	})

	type ReorderWidgetsInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			WidgetIDs []uuid.UUID `json:"widgetIds" minItems:"1" maxItems:"500"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorReorderWidgets",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}/widgets/reorder",
		Summary:       "Persist display order for widgets on a dashboard (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ReorderWidgetsInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var err error
		if portalID != nil {
			err = svc.ReorderPortalWidgets(ctx, physSiteID, *portalID, in.DashboardID, in.Body.WidgetIDs)
		} else {
			err = svc.ReorderWidgets(ctx, physSiteID, in.DashboardID, in.Body.WidgetIDs)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type UpdateWidgetInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		WidgetID uuid.UUID `path:"widgetId" format:"uuid"`
		Body     struct {
			Name              *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			WidgetType        *string        `json:"widgetType,omitempty" enum:"lamp,display,switch,button,number_input,graph,multistate_display,multistate_selector"`
			RegisterMappingID *uuid.UUID     `json:"registerMappingId,omitempty" format:"uuid"`
			SortOrder         *int           `json:"sortOrder,omitempty"`
			Style             map[string]any `json:"style,omitempty"`
			Extra             map[string]any `json:"extra,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateWidget",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/widgets/{widgetId}",
		Summary:     "Update a widget (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateWidgetInput) (*WidgetOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		mutate := func(cur *models.Widget) {
			if in.Body.Name != nil {
				cur.Name = strings.TrimSpace(*in.Body.Name)
			}
			if in.Body.WidgetType != nil {
				cur.WidgetType = *in.Body.WidgetType
			}
			if in.Body.RegisterMappingID != nil {
				cur.RegisterMappingID = in.Body.RegisterMappingID
			}
			if in.Body.SortOrder != nil {
				cur.SortOrder = *in.Body.SortOrder
			}
			if in.Body.Style != nil {
				cur.Style = in.Body.Style
			}
			if in.Body.Extra != nil {
				cur.Extra = in.Body.Extra
			}
		}
		var w *models.Widget
		var err error
		if portalID != nil {
			w, err = svc.UpdatePortalWidget(ctx, physSiteID, *portalID, in.WidgetID, subnets, mutate)
		} else {
			w, err = svc.UpdateWidget(ctx, physSiteID, in.WidgetID, mutate)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return &WidgetOutput{Body: toWidgetDTO(*w)}, nil
	})

	type WidgetIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		WidgetID uuid.UUID `path:"widgetId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteWidget",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/widgets/{widgetId}",
		Summary:       "Delete a widget (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *WidgetIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var err error
		if portalID != nil {
			err = svc.DeletePortalWidget(ctx, physSiteID, *portalID, in.WidgetID)
		} else {
			err = svc.DeleteWidget(ctx, physSiteID, in.WidgetID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	// Alarm rules management (Site Operator)
	type ListAlarmRulesOutput struct {
		Body struct {
			Rules []engine.AlarmRuleView `json:"rules"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListAlarmRules",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/alarm-rules",
		Summary:     "List alarm rules and live latch state for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListAlarmRulesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var rules []engine.AlarmRuleView
		var err error
		if portalID != nil {
			rules, err = svc.ListPortalAlarmRuleViews(ctx, physSiteID, *portalID, subnets)
		} else {
			rules, err = svc.ListAlarmRules(ctx, physSiteID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListAlarmRulesOutput{}
		out.Body.Rules = rules
		return out, nil
	})

	type CreateAlarmRuleReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			RegisterMappingID         uuid.UUID `json:"registerMappingId" format:"uuid"`
			Name                      string    `json:"name" minLength:"1" maxLength:"120"`
			Condition                 string    `json:"condition" enum:"GT,GTE,LT,LTE,EQ,NEQ"`
			Threshold                 float64   `json:"threshold"`
			ClearDeadband             float64   `json:"clearDeadband,omitempty" minimum:"0"`
			HoldSeconds               int       `json:"holdSeconds,omitempty" minimum:"0" maximum:"86400"`
			PollIntervalSeconds       int       `json:"pollIntervalSeconds,omitempty" minimum:"1" maximum:"3600"`
			Severity                  string    `json:"severity,omitempty" enum:"INFO,WARNING,CRITICAL"`
			NotifyEmails              []string  `json:"notifyEmails,omitempty" maxItems:"50"`
			NotifyOnClear             bool      `json:"notifyOnClear,omitempty"`
			EmailSubjectTemplate      string    `json:"emailSubjectTemplate,omitempty" maxLength:"200"`
			EmailBodyTemplate         string    `json:"emailBodyTemplate,omitempty" maxLength:"4000"`
			ClearEmailSubjectTemplate string    `json:"clearEmailSubjectTemplate,omitempty" maxLength:"200"`
			ClearEmailBodyTemplate    string    `json:"clearEmailBodyTemplate,omitempty" maxLength:"4000"`
			EmailTimezone             string    `json:"emailTimezone,omitempty" maxLength:"64"`
			EmailIncludeDetails       *bool     `json:"emailIncludeDetails,omitempty"`
			IsActive                  *bool     `json:"isActive,omitempty"`
		}
	}
	type AlarmRuleOutput struct {
		Body engine.AlarmRuleView
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateAlarmRule",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/alarm-rules",
		Summary:       "Create a latch/re-arm alarm rule evaluated in scaled units (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateAlarmRuleReq) (*AlarmRuleOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("alarm rules must be created on the parent site and imported into this sub-site")
		}
		view, err := svc.CreateAlarmRule(ctx, physSiteID, engine.CreateAlarmRuleInput{
			RegisterMappingID:         in.Body.RegisterMappingID,
			Name:                      in.Body.Name,
			Condition:                 in.Body.Condition,
			Threshold:                 in.Body.Threshold,
			ClearDeadband:             in.Body.ClearDeadband,
			HoldSeconds:               in.Body.HoldSeconds,
			PollIntervalSeconds:       in.Body.PollIntervalSeconds,
			Severity:                  in.Body.Severity,
			NotifyEmails:              in.Body.NotifyEmails,
			NotifyOnClear:             in.Body.NotifyOnClear,
			EmailSubjectTemplate:      in.Body.EmailSubjectTemplate,
			EmailBodyTemplate:         in.Body.EmailBodyTemplate,
			ClearEmailSubjectTemplate: in.Body.ClearEmailSubjectTemplate,
			ClearEmailBodyTemplate:    in.Body.ClearEmailBodyTemplate,
			EmailTimezone:             in.Body.EmailTimezone,
			EmailIncludeDetails:       in.Body.EmailIncludeDetails,
			IsActive:                  in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &AlarmRuleOutput{Body: *view}, nil
	})

	type TestAlarmEmailReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			RegisterMappingID         uuid.UUID `json:"registerMappingId" format:"uuid"`
			RuleName                  string    `json:"ruleName,omitempty" maxLength:"120"`
			Condition                 string    `json:"condition" enum:"GT,GTE,LT,LTE,EQ,NEQ"`
			Threshold                 float64   `json:"threshold"`
			HoldSeconds               int       `json:"holdSeconds,omitempty" minimum:"0" maximum:"86400"`
			Severity                  string    `json:"severity,omitempty" enum:"INFO,WARNING,CRITICAL"`
			Mode                      string    `json:"mode,omitempty" enum:"TRIGGER,CLEAR"`
			EmailSubjectTemplate      string    `json:"emailSubjectTemplate,omitempty" maxLength:"200"`
			EmailBodyTemplate         string    `json:"emailBodyTemplate,omitempty" maxLength:"4000"`
			ClearEmailSubjectTemplate string    `json:"clearEmailSubjectTemplate,omitempty" maxLength:"200"`
			ClearEmailBodyTemplate    string    `json:"clearEmailBodyTemplate,omitempty" maxLength:"4000"`
			EmailTimezone             string    `json:"emailTimezone,omitempty" maxLength:"64"`
			EmailIncludeDetails       *bool     `json:"emailIncludeDetails,omitempty"`
		}
	}
	type TestAlarmEmailOutput struct {
		Body struct {
			SentTo string `json:"sentTo"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorTestAlarmEmail",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/alarm-rules/test-email",
		Summary:     "Render and send a rate-limited (1 per 30s) test alarm email (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *TestAlarmEmailReq) (*TestAlarmEmailOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalMappingLinked(ctx, physSiteID, *portalID, subnets, in.Body.RegisterMappingID); err != nil {
				return nil, mapError(err)
			}
		}
		sentTo, err := svc.SendTestAlarmEmail(ctx, physSiteID, userID, claims.Email, engine.SendTestAlarmEmailInput{
			RegisterMappingID:         in.Body.RegisterMappingID,
			RuleName:                  in.Body.RuleName,
			Condition:                 in.Body.Condition,
			Threshold:                 in.Body.Threshold,
			HoldSeconds:               in.Body.HoldSeconds,
			Severity:                  in.Body.Severity,
			Mode:                      in.Body.Mode,
			EmailSubjectTemplate:      in.Body.EmailSubjectTemplate,
			EmailBodyTemplate:         in.Body.EmailBodyTemplate,
			ClearEmailSubjectTemplate: in.Body.ClearEmailSubjectTemplate,
			ClearEmailBodyTemplate:    in.Body.ClearEmailBodyTemplate,
			EmailTimezone:             in.Body.EmailTimezone,
			EmailIncludeDetails:       in.Body.EmailIncludeDetails,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &TestAlarmEmailOutput{}
		out.Body.SentTo = sentTo
		return out, nil
	})

	type UpdateAlarmRuleReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		RuleID uuid.UUID `path:"ruleId" format:"uuid"`
		Body   struct {
			RegisterMappingID         *uuid.UUID `json:"registerMappingId,omitempty" format:"uuid"`
			Name                      *string    `json:"name,omitempty" minLength:"1" maxLength:"120"`
			Condition                 *string    `json:"condition,omitempty" enum:"GT,GTE,LT,LTE,EQ,NEQ"`
			Threshold                 *float64   `json:"threshold,omitempty"`
			ClearDeadband             *float64   `json:"clearDeadband,omitempty" minimum:"0"`
			HoldSeconds               *int       `json:"holdSeconds,omitempty" minimum:"0" maximum:"86400"`
			PollIntervalSeconds       *int       `json:"pollIntervalSeconds,omitempty" minimum:"1" maximum:"3600"`
			Severity                  *string    `json:"severity,omitempty" enum:"INFO,WARNING,CRITICAL"`
			NotifyEmails              *[]string  `json:"notifyEmails,omitempty" maxItems:"50"`
			NotifyOnClear             *bool      `json:"notifyOnClear,omitempty"`
			EmailSubjectTemplate      *string    `json:"emailSubjectTemplate,omitempty" maxLength:"200"`
			EmailBodyTemplate         *string    `json:"emailBodyTemplate,omitempty" maxLength:"4000"`
			ClearEmailSubjectTemplate *string    `json:"clearEmailSubjectTemplate,omitempty" maxLength:"200"`
			ClearEmailBodyTemplate    *string    `json:"clearEmailBodyTemplate,omitempty" maxLength:"4000"`
			EmailTimezone             *string    `json:"emailTimezone,omitempty" maxLength:"64"`
			EmailIncludeDetails       *bool      `json:"emailIncludeDetails,omitempty"`
			IsActive                  *bool      `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateAlarmRule",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/alarm-rules/{ruleId}",
		Summary:     "Update an alarm rule (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateAlarmRuleReq) (*AlarmRuleOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalAlarmRuleLinked(ctx, physSiteID, *portalID, subnets, in.RuleID); err != nil {
				return nil, mapError(err)
			}
			if in.Body.RegisterMappingID != nil {
				if err := svc.VerifyPortalMappingLinked(ctx, physSiteID, *portalID, subnets, *in.Body.RegisterMappingID); err != nil {
					return nil, mapError(err)
				}
			}
		}
		view, err := svc.UpdateAlarmRule(ctx, physSiteID, in.RuleID, engine.UpdateAlarmRuleInput{
			RegisterMappingID:         in.Body.RegisterMappingID,
			Name:                      in.Body.Name,
			Condition:                 in.Body.Condition,
			Threshold:                 in.Body.Threshold,
			ClearDeadband:             in.Body.ClearDeadband,
			HoldSeconds:               in.Body.HoldSeconds,
			PollIntervalSeconds:       in.Body.PollIntervalSeconds,
			Severity:                  in.Body.Severity,
			NotifyEmails:              in.Body.NotifyEmails,
			NotifyOnClear:             in.Body.NotifyOnClear,
			EmailSubjectTemplate:      in.Body.EmailSubjectTemplate,
			EmailBodyTemplate:         in.Body.EmailBodyTemplate,
			ClearEmailSubjectTemplate: in.Body.ClearEmailSubjectTemplate,
			ClearEmailBodyTemplate:    in.Body.ClearEmailBodyTemplate,
			EmailTimezone:             in.Body.EmailTimezone,
			EmailIncludeDetails:       in.Body.EmailIncludeDetails,
			IsActive:                  in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &AlarmRuleOutput{Body: *view}, nil
	})

	type AlarmRuleIDInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		RuleID uuid.UUID `path:"ruleId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteAlarmRule",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/alarm-rules/{ruleId}",
		Summary:       "Delete an alarm rule on a site or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *AlarmRuleIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalAlarmRule(ctx, physSiteID, *portalID, in.RuleID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteAlarmRule(ctx, physSiteID, in.RuleID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	// Sub-site explicit import from parent (eligible strictly by sub-site attached VPN endpoints)
	type ImportableMappingDTO struct {
		MappingDTO
		DeviceName string `json:"deviceName"`
		DeviceHost string `json:"deviceHost"`
	}
	type ImportableHistoryDTO struct {
		HistoryEntryDTO
		DeviceID     uuid.UUID `json:"deviceId"`
		RegisterName string    `json:"registerName"`
		DeviceName   string    `json:"deviceName"`
		DeviceHost   string    `json:"deviceHost"`
	}
	type ImportableDashboardDTO struct {
		ID                 uuid.UUID   `json:"id"`
		Name               string      `json:"name"`
		PollIntervalMs     int         `json:"pollIntervalMs"`
		WidgetCount        int         `json:"widgetCount"`
		RegisterMappingIDs []uuid.UUID `json:"registerMappingIds"`
	}
	type ListImportableOutput struct {
		Body struct {
			Devices        []DeviceDTO                  `json:"devices"`
			Mappings       []ImportableMappingDTO       `json:"mappings"`
			Dashboards     []ImportableDashboardDTO     `json:"dashboards"`
			HistoryEntries []ImportableHistoryDTO       `json:"historyEntries"`
			AlarmRules     []engine.ImportableAlarmItem `json:"alarmRules"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListImportable",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/importable",
		Summary:     "List parent-site devices, registers, dashboards, history entries, and alarm rules eligible to import into this sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListImportableOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID == nil {
			return nil, huma.Error400BadRequest("importable resources are only available on sub-sites")
		}
		res, err := svc.ListPortalImportableResources(ctx, physSiteID, *portalID, subnets)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListImportableOutput{}
		out.Body.Devices = make([]DeviceDTO, len(res.Devices))
		for i, d := range res.Devices {
			out.Body.Devices[i] = toDeviceDTO(d)
		}
		out.Body.Mappings = make([]ImportableMappingDTO, len(res.Mappings))
		for i, m := range res.Mappings {
			out.Body.Mappings[i] = ImportableMappingDTO{
				MappingDTO: toMappingDTO(m.RegisterMapping),
				DeviceName: m.DeviceName,
				DeviceHost: m.DeviceHost,
			}
		}
		out.Body.Dashboards = make([]ImportableDashboardDTO, len(res.Dashboards))
		for i, d := range res.Dashboards {
			out.Body.Dashboards[i] = ImportableDashboardDTO{
				ID:                 d.ID,
				Name:               d.Name,
				PollIntervalMs:     d.PollIntervalMs,
				WidgetCount:        d.WidgetCount,
				RegisterMappingIDs: d.RegisterMappingIDs,
			}
		}
		out.Body.HistoryEntries = make([]ImportableHistoryDTO, len(res.HistoryEntries))
		for i, h := range res.HistoryEntries {
			out.Body.HistoryEntries[i] = ImportableHistoryDTO{
				HistoryEntryDTO: toHistoryEntryDTO(h.HistoryEntry),
				DeviceID:        h.DeviceID,
				RegisterName:    h.RegisterName,
				DeviceName:      h.DeviceName,
				DeviceHost:      h.DeviceHost,
			}
		}
		out.Body.AlarmRules = res.AlarmRules
		if out.Body.AlarmRules == nil {
			out.Body.AlarmRules = []engine.ImportableAlarmItem{}
		}
		return out, nil
	})

	type ImportPortalResourcesReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceIDs          []uuid.UUID `json:"deviceIds,omitempty" maxItems:"500"`
			RegisterMappingIDs []uuid.UUID `json:"registerMappingIds,omitempty" maxItems:"1000"`
			DashboardIDs       []uuid.UUID `json:"dashboardIds,omitempty" maxItems:"500"`
			HistoryEntryIDs    []uuid.UUID `json:"historyEntryIds,omitempty" maxItems:"1000"`
			AlarmRuleIDs       []uuid.UUID `json:"alarmRuleIds,omitempty" maxItems:"1000"`
		}
	}
	type ImportPortalResourcesOutput struct {
		Body engine.PortalImportResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorImportResources",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/import",
		Summary:     "Import selected eligible parent-site devices, registers, dashboards, history entries, or alarm rules into this sub-site as references (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ImportPortalResourcesReq) (*ImportPortalResourcesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID == nil {
			return nil, huma.Error400BadRequest("importing from parent is only available on sub-sites")
		}
		res, err := svc.ImportPortalResources(ctx, physSiteID, *portalID, subnets, engine.PortalImportInput{
			DeviceIDs:          in.Body.DeviceIDs,
			RegisterMappingIDs: in.Body.RegisterMappingIDs,
			DashboardIDs:       in.Body.DashboardIDs,
			HistoryEntryIDs:    in.Body.HistoryEntryIDs,
			AlarmRuleIDs:       in.Body.AlarmRuleIDs,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportPortalResourcesOutput{Body: *res}, nil
	})

	// Physical-site portable .vconf export / preview / import (Site Operator, physical site only)
	type ExportVConfReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceIDs          []uuid.UUID `json:"deviceIds,omitempty" maxItems:"500"`
			RegisterMappingIDs []uuid.UUID `json:"registerMappingIds,omitempty" maxItems:"2000"`
			DashboardIDs       []uuid.UUID `json:"dashboardIds,omitempty" maxItems:"200"`
			HistoryEntryIDs    []uuid.UUID `json:"historyEntryIds,omitempty" maxItems:"2000"`
			AlarmRuleIDs       []uuid.UUID `json:"alarmRuleIds,omitempty" maxItems:"500"`
		}
	}
	type ExportVConfOutput struct {
		Body engine.ExportVConfResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorExportVConf",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/vconf/export",
		Summary:     "Export selected physical-site WebView resources (with required dependencies) as a portable .vconf document (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ExportVConfReq) (*ExportVConfOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("vconf export is only available on parent physical sites")
		}
		res, err := svc.ExportVConf(ctx, physSiteID, engine.ExportVConfInput{
			DeviceIDs:          in.Body.DeviceIDs,
			RegisterMappingIDs: in.Body.RegisterMappingIDs,
			DashboardIDs:       in.Body.DashboardIDs,
			HistoryEntryIDs:    in.Body.HistoryEntryIDs,
			AlarmRuleIDs:       in.Body.AlarmRuleIDs,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ExportVConfOutput{Body: *res}, nil
	})

	type PreviewVConfReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Content string `json:"content" minLength:"2" maxLength:"5242880"`
		}
	}
	type PreviewVConfOutput struct {
		Body engine.VConfPreviewResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorPreviewVConf",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/vconf/preview",
		Summary:     "Parse a .vconf file and report target-site overlaps and LAN-subnet device compatibility (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *PreviewVConfReq) (*PreviewVConfOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("vconf import is only available on parent physical sites")
		}
		az, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		netCfg := engine.VConfSiteNetwork{LanSubnets: subnets}
		if az != nil {
			netCfg.VPNMode = az.VPNMode
			netCfg.ManagedEndpoints = az.ManagedEndpoints
		}
		res, err := svc.PreviewVConf(ctx, physSiteID, netCfg, []byte(in.Body.Content))
		if err != nil {
			return nil, mapError(err)
		}
		return &PreviewVConfOutput{Body: *res}, nil
	})

	type ImportVConfReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Content              string            `json:"content" minLength:"2" maxLength:"5242880"`
			DeviceNames          []string          `json:"deviceNames,omitempty" maxItems:"500"`
			RegisterNames        []string          `json:"registerNames,omitempty" maxItems:"2000"`
			DashboardNames       []string          `json:"dashboardNames,omitempty" maxItems:"200"`
			HistoryRegisterNames []string          `json:"historyRegisterNames,omitempty" maxItems:"2000"`
			AlarmNames           []string          `json:"alarmNames,omitempty" maxItems:"500"`
			DeviceHostOverrides  map[string]string `json:"deviceHostOverrides,omitempty"`
			DevicePortOverrides  map[string]int    `json:"devicePortOverrides,omitempty"`
			NameOverrides        map[string]string `json:"nameOverrides,omitempty"`
			OverlapActions       map[string]string `json:"overlapActions,omitempty"`
		}
	}
	type ImportVConfOutput struct {
		Body engine.VConfImportResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorImportVConf",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/vconf/import",
		Summary:     "Import selected resources from a .vconf file into a physical site with IP overrides and per-item Skip/Rename/Overwrite handling (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ImportVConfReq) (*ImportVConfOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("vconf import is only available on parent physical sites")
		}
		if len(in.Body.Content) > vconf.MaxFileBytes {
			return nil, huma.Error422UnprocessableEntity("vconf file exceeds the 5 MiB limit")
		}
		az, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		netCfg := engine.VConfSiteNetwork{LanSubnets: subnets}
		if az != nil {
			netCfg.VPNMode = az.VPNMode
			netCfg.ManagedEndpoints = az.ManagedEndpoints
		}
		res, err := svc.ImportVConf(ctx, physSiteID, netCfg, engine.ImportVConfInput{
			Content:              in.Body.Content,
			DeviceNames:          in.Body.DeviceNames,
			RegisterNames:        in.Body.RegisterNames,
			DashboardNames:       in.Body.DashboardNames,
			HistoryRegisterNames: in.Body.HistoryRegisterNames,
			AlarmNames:           in.Body.AlarmNames,
			DeviceHostOverrides:  in.Body.DeviceHostOverrides,
			DevicePortOverrides:  in.Body.DevicePortOverrides,
			NameOverrides:        in.Body.NameOverrides,
			OverlapActions:       in.Body.OverlapActions,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportVConfOutput{Body: *res}, nil
	})

	// Sub-Site (Portal) WebView configuration routes (Site Operator)
	resolvePortalScope := func(ctx context.Context, siteID, portalID uuid.UUID) (*internalclient.SiteAuthzResponse, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		uid, _ := uuid.Parse(claims.Subject)
		paz, err := cache.CheckAuthz(ctx, portalID, uid)
		if err != nil || !paz.Allowed || paz.ScopeType != "PORTAL" || paz.SiteID != siteID {
			return nil, huma.Error404NotFound("sub-site portal not found on this site")
		}
		return paz, nil
	}

	type SitePortalInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
	}
	type PortalAlarmRuleSummaryDTO struct {
		ID                uuid.UUID `json:"id"`
		RegisterMappingID uuid.UUID `json:"registerMappingId"`
		Name              string    `json:"name"`
		Condition         string    `json:"condition"`
		Threshold         float64   `json:"threshold"`
		Severity          string    `json:"severity"`
		IsActive          bool      `json:"isActive"`
	}
	type PortalAvailableResourcesOutput struct {
		Body struct {
			Devices        []DeviceDTO                 `json:"devices"`
			Mappings       []MappingDTO                `json:"mappings"`
			HistoryEntries []HistoryEntryDTO           `json:"historyEntries"`
			AlarmRules     []PortalAlarmRuleSummaryDTO `json:"alarmRules"`
		}
	}
	type PortalConfigOutput struct {
		Body struct {
			Dashboards []DashboardDTO `json:"dashboards"`
		}
	}

	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorPortalAvailableResources",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/available-resources",
		Summary:     "List parent site devices, registers, history entries, and alarm rules matching this sub-site's attached VPN endpoints (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalInput) (*PortalAvailableResourcesOutput, error) {
		paz, err := resolvePortalScope(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, err
		}
		res, err := svc.ListPortalAvailableResources(ctx, in.SiteID, paz.AllowedEndpoints)
		if err != nil {
			return nil, mapError(err)
		}
		out := &PortalAvailableResourcesOutput{}
		out.Body.Devices = make([]DeviceDTO, len(res.Devices))
		for i, d := range res.Devices {
			out.Body.Devices[i] = toDeviceDTO(d)
		}
		out.Body.Mappings = make([]MappingDTO, len(res.Mappings))
		for i, m := range res.Mappings {
			out.Body.Mappings[i] = toMappingDTO(m)
		}
		out.Body.HistoryEntries = make([]HistoryEntryDTO, len(res.HistoryEntries))
		for i, he := range res.HistoryEntries {
			out.Body.HistoryEntries[i] = toHistoryEntryDTO(he)
		}
		out.Body.AlarmRules = make([]PortalAlarmRuleSummaryDTO, len(res.AlarmRules))
		for i, r := range res.AlarmRules {
			out.Body.AlarmRules[i] = PortalAlarmRuleSummaryDTO{
				ID:                r.ID,
				RegisterMappingID: r.RegisterMappingID,
				Name:              r.Name,
				Condition:         r.Condition,
				Threshold:         r.Threshold,
				Severity:          r.Severity,
				IsActive:          r.IsActive,
			}
		}
		return out, nil
	})

	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorPortalConfig",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/config",
		Summary:     "Fetch linked sub-site dashboards (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalInput) (*PortalConfigOutput, error) {
		paz, err := resolvePortalScope(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, err
		}
		cfg, err := svc.GetPortalWebviewConfig(ctx, in.SiteID, in.PortalID, paz.AllowedEndpoints)
		if err != nil {
			return nil, mapError(err)
		}
		out := &PortalConfigOutput{}
		out.Body.Dashboards = make([]DashboardDTO, len(cfg.Dashboards))
		for i, d := range cfg.Dashboards {
			out.Body.Dashboards[i] = toDashboardDTO(d)
		}
		return out, nil
	})

	type CreatePortalDashboardInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		Body     struct {
			Name           string         `json:"name" minLength:"1" maxLength:"100"`
			IsDefault      bool           `json:"isDefault,omitempty"`
			PollIntervalMs int            `json:"pollIntervalMs,omitempty" minimum:"1000" maximum:"60000"`
			Layout         map[string]any `json:"layout,omitempty"`
		}
	}
	type UpdatePortalDashboardInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		PortalID    uuid.UUID `path:"portalId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			Name           *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			IsDefault      *bool          `json:"isDefault,omitempty"`
			SortOrder      *int           `json:"sortOrder,omitempty"`
			PollIntervalMs *int           `json:"pollIntervalMs,omitempty" minimum:"1000" maximum:"60000"`
			Layout         map[string]any `json:"layout,omitempty"`
		}
	}
	type PortalDashboardIDInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		PortalID    uuid.UUID `path:"portalId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreatePortalDashboard",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/dashboards",
		Summary:       "Disabled: dashboards must be created on the parent site and imported into a sub-site",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreatePortalDashboardInput) (*DashboardOutput, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		return nil, huma.Error400BadRequest("dashboards must be created on the parent site and imported into this sub-site")
	})
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdatePortalDashboard",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/dashboards/{dashboardId}",
		Summary:     "Update a linked sub-site portal dashboard (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdatePortalDashboardInput) (*DashboardOutput, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		d, err := svc.UpdatePortalDashboard(ctx, in.SiteID, in.PortalID, in.DashboardID, in.Body.Name, in.Body.IsDefault, in.Body.SortOrder, in.Body.PollIntervalMs, in.Body.Layout)
		if err != nil {
			return nil, mapError(err)
		}
		return &DashboardOutput{Body: toDashboardDTO(*d)}, nil
	})
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeletePortalDashboard",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/dashboards/{dashboardId}",
		Summary:       "Detach a linked dashboard from a sub-site portal (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *PortalDashboardIDInput) (*struct{}, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		if err := svc.UnlinkPortalDashboard(ctx, in.SiteID, in.PortalID, in.DashboardID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type CreatePortalWidgetInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		PortalID    uuid.UUID `path:"portalId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			RegisterMappingID *uuid.UUID     `json:"registerMappingId,omitempty" format:"uuid"`
			Name              string         `json:"name" minLength:"1" maxLength:"100"`
			WidgetType        string         `json:"widgetType" enum:"lamp,display,switch,button,number_input,graph,multistate_display,multistate_selector"`
			SortOrder         int            `json:"sortOrder,omitempty"`
			Style             map[string]any `json:"style,omitempty"`
			Extra             map[string]any `json:"extra,omitempty"`
		}
	}
	type UpdatePortalWidgetInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		WidgetID uuid.UUID `path:"widgetId" format:"uuid"`
		Body     struct {
			RegisterMappingID *uuid.UUID     `json:"registerMappingId,omitempty" format:"uuid"`
			Name              *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			WidgetType        *string        `json:"widgetType,omitempty" enum:"lamp,display,switch,button,number_input,graph,multistate_display,multistate_selector"`
			SortOrder         *int           `json:"sortOrder,omitempty"`
			Style             map[string]any `json:"style,omitempty"`
			Extra             map[string]any `json:"extra,omitempty"`
		}
	}
	type PortalWidgetIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		WidgetID uuid.UUID `path:"widgetId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreatePortalWidget",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/dashboards/{dashboardId}/widgets",
		Summary:       "Disabled: widgets must be added on the parent site",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreatePortalWidgetInput) (*WidgetOutput, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		return nil, huma.Error400BadRequest("widgets must be added on the parent site")
	})
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdatePortalWidget",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/widgets/{widgetId}",
		Summary:     "Update a widget on a dedicated sub-site portal dashboard (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdatePortalWidgetInput) (*WidgetOutput, error) {
		paz, err := resolvePortalScope(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, err
		}
		w, err := svc.UpdatePortalWidget(ctx, in.SiteID, in.PortalID, in.WidgetID, paz.AllowedEndpoints, func(w *models.Widget) {
			if in.Body.RegisterMappingID != nil {
				w.RegisterMappingID = in.Body.RegisterMappingID
			}
			if in.Body.Name != nil {
				w.Name = *in.Body.Name
			}
			if in.Body.WidgetType != nil {
				w.WidgetType = *in.Body.WidgetType
			}
			if in.Body.SortOrder != nil {
				w.SortOrder = *in.Body.SortOrder
			}
			if in.Body.Style != nil {
				w.Style = in.Body.Style
			}
			if in.Body.Extra != nil {
				w.Extra = in.Body.Extra
			}
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &WidgetOutput{Body: toWidgetDTO(*w)}, nil
	})
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeletePortalWidget",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/widgets/{widgetId}",
		Summary:       "Delete a widget from a dedicated sub-site portal dashboard (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *PortalWidgetIDInput) (*struct{}, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		if err := svc.DeletePortalWidget(ctx, in.SiteID, in.PortalID, in.WidgetID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	return r
}

func humaAuthMiddleware(humaAPI huma.API, verifier *auth.Verifier) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		raw := ctx.Header("Authorization")
		if len(raw) < 8 || raw[:7] != "Bearer " {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "missing bearer token")
			return
		}
		claims, err := verifier.Verify(ctx.Context(), raw[7:])
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "invalid or expired token")
			return
		}
		next(huma.WithContext(ctx, auth.WithClaims(ctx.Context(), claims)))
	}
}

func humaSiteAuthzMiddleware(humaAPI huma.API, cache *sitecache.Cache, requireOperator bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		claims, ok := auth.ClaimsFromContext(ctx.Context())
		if !ok {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "authentication required")
			return
		}
		siteID, err := uuid.Parse(ctx.Param("siteId"))
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusBadRequest, "invalid siteId")
			return
		}
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "invalid token subject")
			return
		}
		authz, err := cache.CheckAuthz(ctx.Context(), siteID, userID)
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusBadGateway, "failed to verify site authorization")
			return
		}
		if !authz.Allowed || !authz.WebviewEnabled {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "WebView access denied for this site")
			return
		}
		if requireOperator && !authz.IsPlatformAdmin && authz.Role != "SITE_OPERATOR" {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "site operator role required")
			return
		}
		next(huma.WithContext(ctx, context.WithValue(ctx.Context(), authzCtxKey{}, authz)))
	}
}

func parseHistoryQueryParams(rawIDs, rawFrom, rawTo string) ([]uuid.UUID, time.Time, time.Time, error) {
	now := time.Now().UTC()
	to := now
	if strings.TrimSpace(rawTo) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(rawTo))
		if err != nil {
			return nil, time.Time{}, time.Time{}, fmt.Errorf("invalid 'to' timestamp (RFC3339 required)")
		}
		to = parsed.UTC()
	}
	from := to.Add(-1 * time.Hour)
	if strings.TrimSpace(rawFrom) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(rawFrom))
		if err != nil {
			return nil, time.Time{}, time.Time{}, fmt.Errorf("invalid 'from' timestamp (RFC3339 required)")
		}
		from = parsed.UTC()
	}
	if !to.After(from) {
		return nil, time.Time{}, time.Time{}, fmt.Errorf("'to' timestamp must be after 'from'")
	}
	if to.Sub(from) > 366*24*time.Hour {
		return nil, time.Time{}, time.Time{}, fmt.Errorf("requested range cannot exceed 366 days")
	}

	var ids []uuid.UUID
	for _, part := range strings.Split(rawIDs, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			continue
		}
		u, err := uuid.Parse(p)
		if err != nil {
			return nil, time.Time{}, time.Time{}, fmt.Errorf("invalid mappingId %q", p)
		}
		ids = append(ids, u)
		if len(ids) > engine.MaxHistorySeries {
			return nil, time.Time{}, time.Time{}, fmt.Errorf("at most %d series may be queried at once", engine.MaxHistorySeries)
		}
	}
	return ids, from, to, nil
}

func mapError(err error) error {
	switch {
	case errors.Is(err, history.ErrHistoryUnavailable), errors.Is(err, engine.ErrLimitsUnavailable), errors.Is(err, engine.ErrMailerUnavailable):
		return huma.Error503ServiceUnavailable(err.Error())
	case errors.Is(err, engine.ErrRateLimited):
		return huma.Error429TooManyRequests(err.Error())
	case errors.Is(err, engine.ErrDeviceCommunication):
		return huma.Error502BadGateway("failed to communicate with device")
	case errors.Is(err, engine.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, engine.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, engine.ErrHostOutOfSubnets), errors.Is(err, engine.ErrReadOnlyMapping), errors.Is(err, engine.ErrQuotaExceeded), api.IsValidationError(err):
		return huma.Error422UnprocessableEntity(err.Error())
	case errors.Is(err, engine.ErrWriteForbidden), errors.Is(err, engine.ErrForbidden):
		return huma.Error403Forbidden(err.Error())
	default:
		slog.Error("webview_unclassified_error", "error", err)
		return huma.Error500InternalServerError("internal server error")
	}
}
