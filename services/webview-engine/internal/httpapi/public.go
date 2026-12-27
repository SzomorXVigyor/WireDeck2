package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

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
	"wiredeck/services/webview-engine/internal/models"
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
const (
	// maxUploadBodyBytes fits a 5 MiB .vconf escaped inside a JSON body, or the ID lists of a full-size site.
	// Huma defaults to 1 MiB and a 5 second body read.
	maxUploadBodyBytes = 12 << 20
	uploadReadTimeout  = time.Minute
)

// errSubSiteReadOnly rejects edits of linked resources: a sub-site references the parent's rows, it has no copies.
func errSubSiteReadOnly() error {
	return huma.Error403Forbidden("linked resources can only be changed on the parent site")
}

type SiteIDInput struct {
	SiteID uuid.UUID `path:"siteId" format:"uuid"`
}

// resolveOpScope returns the physical site, the sub-site (nil for a physical site) and the networks or endpoints the
// operator may use, as decided by humaSiteAuthzMiddleware.
func resolveOpScope(ctx context.Context, inSiteID uuid.UUID) (uuid.UUID, *uuid.UUID, []string) {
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

func NewPublicRouter(svc *engine.Service, hub *engine.TelemetryHub, verifier *auth.Verifier, cache *sitecache.Cache, enableDocs bool) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	registerRawRoutes(r, svc, hub, verifier, cache)

	humaAPI := api.NewHumaAPI(r, "WireDeck WebView Engine API", version.Version, "/api/v1/webview", enableDocs)

	// Authenticated user cross-site alarm feed (/api/v1/webview/alarms*)
	userGroup := huma.NewGroup(humaAPI)
	userGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier))

	// Site Member endpoints (/api/v1/webview/sites/{siteId}/*)
	memberGroup := huma.NewGroup(humaAPI)
	memberGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier), humaSiteAuthzMiddleware(humaAPI, cache, false))
	registerAlarmFeedRoutes(userGroup, memberGroup, svc)
	registerMemberRoutes(memberGroup, svc, cache)

	// Site Operator endpoints (/api/v1/webview/sites/{siteId}/operator/*)
	// Transparently supports both physical sites and sub-site portals (when siteId is a portal ID).
	opGroup := huma.NewGroup(humaAPI)
	opGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier), humaSiteAuthzMiddleware(humaAPI, cache, true))
	registerDeviceRoutes(opGroup, svc)
	registerHistoryRoutes(opGroup, svc, cache)
	registerDashboardRoutes(opGroup, svc)
	registerAlarmRuleRoutes(opGroup, svc)
	registerImportRoutes(opGroup, svc)
	registerPortalConfigRoutes(opGroup, svc, cache)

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
