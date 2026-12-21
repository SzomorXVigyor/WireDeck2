package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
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
	"wiredeck/services/webvnc-proxy/internal/models"
	"wiredeck/services/webvnc-proxy/internal/proxy"
)

type authzCtxKey struct{}

type VncTargetDTO struct {
	ID          uuid.UUID  `json:"id"`
	SiteID      uuid.UUID  `json:"siteId"`
	PortalID    *uuid.UUID `json:"portalId,omitempty"`
	Name        string     `json:"name"`
	Host        string     `json:"host,omitempty"`
	Port        int        `json:"port,omitempty"`
	AccessMode  string     `json:"accessMode"`
	ViewOnly    bool       `json:"viewOnly"`
	HasPassword bool       `json:"hasPassword,omitempty"`
	IsActive    bool       `json:"isActive"`
	CreatedAt   time.Time  `json:"createdAt"`
}

func toTargetDTO(t models.VncTarget) VncTargetDTO {
	mode := t.AccessMode
	if mode != models.AccessModeViewOnly {
		mode = models.AccessModeInteractive
	}
	return VncTargetDTO{
		ID:          t.ID,
		SiteID:      t.SiteID,
		PortalID:    t.PortalID,
		Name:        t.Name,
		Host:        t.Host,
		Port:        t.Port,
		AccessMode:  mode,
		ViewOnly:    mode == models.AccessModeViewOnly,
		HasPassword: len(t.PasswordEncrypted) > 0,
		IsActive:    t.IsActive,
		CreatedAt:   t.CreatedAt,
	}
}

// toSanitizedPortalTargetDTO omits internal LAN host/port and auth metadata for external portal users.
func toSanitizedPortalTargetDTO(t models.VncTarget) VncTargetDTO {
	mode := t.AccessMode
	if mode != models.AccessModeViewOnly {
		mode = models.AccessModeInteractive
	}
	scopeID := t.SiteID
	if t.PortalID != nil {
		scopeID = *t.PortalID
	}
	return VncTargetDTO{
		ID:         t.ID,
		SiteID:     scopeID,
		PortalID:   t.PortalID,
		Name:       t.Name,
		AccessMode: mode,
		ViewOnly:   mode == models.AccessModeViewOnly,
		IsActive:   t.IsActive,
		CreatedAt:  t.CreatedAt,
	}
}

type VncSessionDTO struct {
	ID          uuid.UUID  `json:"id"`
	TargetID    *uuid.UUID `json:"targetId,omitempty"`
	TargetName  string     `json:"targetName"`
	UserID      uuid.UUID  `json:"userId"`
	UserEmail   string     `json:"userEmail,omitempty"`
	UserRole    string     `json:"userRole,omitempty"`
	StartedAt   time.Time  `json:"startedAt"`
	EndedAt     *time.Time `json:"endedAt,omitempty"`
	BytesIn     int64      `json:"bytesIn"`
	BytesOut    int64      `json:"bytesOut"`
	CloseReason string     `json:"closeReason,omitempty"`
}

// NewPublicRouter builds the Huma v2 public router for webvnc-proxy (:8080) with strict
// Site Member vs Site Operator separation and raw binary WebSocket streaming.
func NewPublicRouter(svc *proxy.Service, verifier *auth.Verifier, cache *sitecache.Cache, enableDocs bool) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	// WebSocket binary RFB bridge authenticated via single-use 30s ticket (never JWT in URL).
	// Validate and consume the ticket BEFORE upgrading so unauthenticated requests receive HTTP 401.
	r.Get("/api/v1/vnc/stream", func(w http.ResponseWriter, req *http.Request) {
		ticket := req.URL.Query().Get("ticket")
		if ticket == "" {
			http.Error(w, "missing ticket", http.StatusUnauthorized)
			return
		}
		prep, err := svc.PrepareStream(req.Context(), ticket)
		if err != nil {
			switch {
			case errors.Is(err, proxy.ErrInvalidTicket):
				http.Error(w, "invalid or expired ticket", http.StatusUnauthorized)
			case errors.Is(err, proxy.ErrForbidden):
				http.Error(w, "site VNC access denied", http.StatusForbidden)
			case errors.Is(err, proxy.ErrNotFound):
				http.Error(w, "VNC target not found", http.StatusNotFound)
			case errors.Is(err, proxy.ErrSessionLimitExceeded):
				http.Error(w, err.Error(), http.StatusTooManyRequests)
			default:
				http.Error(w, "failed to prepare VNC session", http.StatusInternalServerError)
			}
			return
		}
		ws, err := websocket.Accept(w, req, &websocket.AcceptOptions{
			Subprotocols:       []string{"binary"},
			InsecureSkipVerify: true, // Traefik / Vite dev proxy origin handling
		})
		if err != nil {
			return
		}
		svc.HandleStream(req.Context(), ws, prep)
	})

	humaAPI := api.NewHumaAPI(r, "WireDeck WebVNC Proxy API", version.Version, "/api/v1/vnc", enableDocs)

	// Site Member endpoints (/api/v1/vnc/sites/{siteId}/*)
	memberGroup := huma.NewGroup(humaAPI)
	memberGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier), humaSiteAuthzMiddleware(humaAPI, cache, false))

	type SiteIDInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
	}
	type ListTargetsOutput struct {
		Body struct {
			Targets []VncTargetDTO `json:"targets"`
		}
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "vncListActiveTargets",
		Method:      http.MethodGet,
		Path:        "/api/v1/vnc/sites/{siteId}/targets",
		Summary:     "List active VNC edge points for a site or sub-site portal (Site Member)",
		Tags:        []string{"VNC"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListTargetsOutput, error) {
		az := authzFromCtx(ctx)
		physSiteID := in.SiteID
		var portalID *uuid.UUID
		if az != nil && az.SiteID != uuid.Nil {
			physSiteID = az.SiteID
		}
		if az != nil && az.ScopeType == "PORTAL" && az.PortalID != nil {
			pid := *az.PortalID
			portalID = &pid
		}
		list, err := svc.ListTargets(ctx, physSiteID, portalID, true)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListTargetsOutput{}
		out.Body.Targets = make([]VncTargetDTO, len(list))
		for i, t := range list {
			if portalID != nil && (az == nil || (az.Role != "SITE_OPERATOR" && !az.IsPlatformAdmin)) {
				out.Body.Targets[i] = toSanitizedPortalTargetDTO(t)
			} else {
				out.Body.Targets[i] = toTargetDTO(t)
			}
		}
		return out, nil
	})

	type IssueTicketInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			TargetID uuid.UUID `json:"targetId" format:"uuid" required:"true"`
		}
	}
	type IssueTicketOutput struct {
		Body struct {
			Ticket             string    `json:"ticket"`
			ExpiresAt          time.Time `json:"expiresAt"`
			SessionID          uuid.UUID `json:"sessionId"`
			IdleTimeoutSeconds int       `json:"idleTimeoutSeconds"`
		}
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "vncIssueWsTicket",
		Method:      http.MethodPost,
		Path:        "/api/v1/vnc/sites/{siteId}/ws-ticket",
		Summary:     "Issue a single-use 30s WebSocket ticket for a VNC target (Site Member)",
		Tags:        []string{"VNC"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *IssueTicketInput) (*IssueTicketOutput, error) {
		uid, _ := auth.UserIDFromContext(ctx)
		az := authzFromCtx(ctx)
		tok, ticket, err := svc.IssueTicket(ctx, in.SiteID, az, in.Body.TargetID, uid)
		if err != nil {
			return nil, mapError(err)
		}
		out := &IssueTicketOutput{}
		out.Body.Ticket = tok
		out.Body.ExpiresAt = ticket.ExpiresAt
		out.Body.SessionID = ticket.SessionID
		out.Body.IdleTimeoutSeconds = int(svc.IdleTimeout().Seconds())
		return out, nil
	})

	type SessionIdleInput struct {
		SiteID    uuid.UUID `path:"siteId" format:"uuid"`
		SessionID uuid.UUID `path:"sessionId" format:"uuid"`
	}
	type SessionIdleOutput struct {
		Body struct {
			IdleRemainingSeconds int `json:"idleRemainingSeconds"`
		}
	}
	sessionIdle := func(touch bool) func(context.Context, *SessionIdleInput) (*SessionIdleOutput, error) {
		return func(ctx context.Context, in *SessionIdleInput) (*SessionIdleOutput, error) {
			uid, _ := auth.UserIDFromContext(ctx)
			left, err := svc.SessionIdleRemaining(in.SiteID, in.SessionID, uid, touch)
			if err != nil {
				return nil, mapError(err)
			}
			out := &SessionIdleOutput{}
			out.Body.IdleRemainingSeconds = int(left.Seconds())
			return out, nil
		}
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "vncSessionIdle",
		Method:      http.MethodGet,
		Path:        "/api/v1/vnc/sites/{siteId}/sessions/{sessionId}/idle",
		Summary:     "Seconds left before the caller's live VNC session is closed for inactivity (Site Member)",
		Tags:        []string{"VNC"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, sessionIdle(false))
	huma.Register(memberGroup, huma.Operation{
		OperationID: "vncSessionKeepalive",
		Method:      http.MethodPost,
		Path:        "/api/v1/vnc/sites/{siteId}/sessions/{sessionId}/keepalive",
		Summary:     "Reset the inactivity timer of the caller's live VNC session (Site Member)",
		Tags:        []string{"VNC"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, sessionIdle(true))

	// Site Operator endpoints (/api/v1/vnc/sites/{siteId}/operator/*)
	// Transparently supports both physical sites and sub-site portals (when siteId is a portal ID).
	opGroup := huma.NewGroup(humaAPI)
	opGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier), humaSiteAuthzMiddleware(humaAPI, cache, true))

	resolveOpScope := func(inSiteID uuid.UUID, az *internalclient.SiteAuthzResponse) (uuid.UUID, *uuid.UUID, []string) {
		if az != nil && az.ScopeType == "PORTAL" && az.PortalID != nil {
			pid := *az.PortalID
			return az.SiteID, &pid, az.AllowedEndpoints
		}
		if az != nil {
			return inSiteID, nil, az.LanSubnets
		}
		return inSiteID, nil, nil
	}

	huma.Register(opGroup, huma.Operation{
		OperationID: "vncOperatorListTargets",
		Method:      http.MethodGet,
		Path:        "/api/v1/vnc/sites/{siteId}/operator/targets",
		Summary:     "List all VNC edge points including inactive (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListTargetsOutput, error) {
		siteID, portalID, _ := resolveOpScope(in.SiteID, authzFromCtx(ctx))
		list, err := svc.ListTargets(ctx, siteID, portalID, false)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListTargetsOutput{}
		out.Body.Targets = make([]VncTargetDTO, len(list))
		for i, t := range list {
			out.Body.Targets[i] = toTargetDTO(t)
		}
		return out, nil
	})

	type CreateTargetReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name       string `json:"name" minLength:"1" maxLength:"100" required:"true"`
			Host       string `json:"host" format:"ipv4" required:"true"`
			Port       int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			AccessMode string `json:"accessMode,omitempty" enum:"VIEW_ONLY,INTERACTIVE"`
			Password   string `json:"password,omitempty" maxLength:"128"`
		}
	}
	type TargetOutput struct {
		Body VncTargetDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "vncOperatorCreateTarget",
		Method:        http.MethodPost,
		Path:          "/api/v1/vnc/sites/{siteId}/operator/targets",
		Summary:       "Create a new VNC edge point on this site or sub-site (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateTargetReq) (*TargetOutput, error) {
		siteID, portalID, subnets := resolveOpScope(in.SiteID, authzFromCtx(ctx))
		t, err := svc.CreateTarget(ctx, proxy.CreateTargetInput{
			SiteID:     siteID,
			PortalID:   portalID,
			Name:       in.Body.Name,
			Host:       in.Body.Host,
			Port:       in.Body.Port,
			AccessMode: in.Body.AccessMode,
			Password:   in.Body.Password,
			LanSubnets: subnets,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &TargetOutput{Body: toTargetDTO(*t)}, nil
	})

	type UpdateTargetReq struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		TargetID uuid.UUID `path:"targetId" format:"uuid"`
		Body     struct {
			Name          *string `json:"name,omitempty" minLength:"1" maxLength:"100"`
			Host          *string `json:"host,omitempty" format:"ipv4"`
			Port          *int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			AccessMode    *string `json:"accessMode,omitempty" enum:"VIEW_ONLY,INTERACTIVE"`
			Password      *string `json:"password,omitempty" maxLength:"128"`
			ClearPassword bool    `json:"clearPassword,omitempty"`
			IsActive      *bool   `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "vncOperatorUpdateTarget",
		Method:      http.MethodPatch,
		Path:        "/api/v1/vnc/sites/{siteId}/operator/targets/{targetId}",
		Summary:     "Update a VNC edge point or rotate its server-side password (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateTargetReq) (*TargetOutput, error) {
		siteID, portalID, subnets := resolveOpScope(in.SiteID, authzFromCtx(ctx))
		t, err := svc.UpdateTarget(ctx, proxy.UpdateTargetInput{
			SiteID:        siteID,
			PortalID:      portalID,
			TargetID:      in.TargetID,
			Name:          in.Body.Name,
			Host:          in.Body.Host,
			Port:          in.Body.Port,
			AccessMode:    in.Body.AccessMode,
			Password:      in.Body.Password,
			ClearPassword: in.Body.ClearPassword,
			IsActive:      in.Body.IsActive,
			LanSubnets:    subnets,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &TargetOutput{Body: toTargetDTO(*t)}, nil
	})

	type ReorderTargetsInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			TargetIDs []uuid.UUID `json:"targetIds" minItems:"1" maxItems:"500"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "vncOperatorReorderTargets",
		Method:        http.MethodPost,
		Path:          "/api/v1/vnc/sites/{siteId}/operator/targets/reorder",
		Summary:       "Persist display order for site VNC edge points (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ReorderTargetsInput) (*struct{}, error) {
		siteID, portalID, _ := resolveOpScope(in.SiteID, authzFromCtx(ctx))
		if err := svc.ReorderTargets(ctx, siteID, portalID, in.Body.TargetIDs); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type TargetIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		TargetID uuid.UUID `path:"targetId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "vncOperatorDeleteTarget",
		Method:        http.MethodDelete,
		Path:          "/api/v1/vnc/sites/{siteId}/operator/targets/{targetId}",
		Summary:       "Delete a VNC edge point (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *TargetIDInput) (*struct{}, error) {
		siteID, portalID, _ := resolveOpScope(in.SiteID, authzFromCtx(ctx))
		if err := svc.DeleteTarget(ctx, siteID, portalID, in.TargetID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type ListSessionsInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Limit  int       `query:"limit" minimum:"0" maximum:"200"`
		Before string    `query:"before" doc:"Optional RFC3339 cursor timestamp (returns sessions started before this timestamp)"`
		Role   string    `query:"role" enum:",SITE_MEMBER,SITE_OPERATOR"`
		Q      string    `query:"q" maxLength:"120"`
	}
	type ListSessionsOutput struct {
		Body struct {
			Sessions      []VncSessionDTO `json:"sessions"`
			UsersResolved bool            `json:"usersResolved"`
			HasMore       bool            `json:"hasMore"`
			NextBefore    *time.Time      `json:"nextBefore,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "vncOperatorListSessions",
		Method:      http.MethodGet,
		Path:        "/api/v1/vnc/sites/{siteId}/operator/sessions",
		Summary:     "View recent and active VNC sessions on this site (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ListSessionsInput) (*ListSessionsOutput, error) {
		siteID, portalID, _ := resolveOpScope(in.SiteID, authzFromCtx(ctx))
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
				slog.Warn("vnc_sessions_user_search_failed", "site_id", siteID, "error", err)
			}
		}
		rows, hasMore, err := svc.ListSessions(ctx, proxy.ListSessionsFilter{
			SiteID:          siteID,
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
		for _, s := range rows {
			userIDs = append(userIDs, s.UserID)
		}
		emails, lookupErr := cache.LookupUserEmails(ctx, userIDs)
		usersResolved := !emailSearchFailed && lookupErr == nil
		if lookupErr != nil {
			slog.Warn("vnc_sessions_user_lookup_failed", "site_id", siteID, "error", lookupErr)
		}
		out := &ListSessionsOutput{}
		out.Body.UsersResolved = usersResolved
		out.Body.HasMore = hasMore
		if hasMore && len(rows) > 0 {
			nb := rows[len(rows)-1].StartedAt.UTC()
			out.Body.NextBefore = &nb
		}
		out.Body.Sessions = make([]VncSessionDTO, 0, len(rows))
		for _, s := range rows {
			tName := s.TargetName
			if s.Target != nil && s.Target.Name != "" {
				tName = s.Target.Name
			}
			reason := ""
			if s.CloseReason != nil {
				reason = *s.CloseReason
			}
			out.Body.Sessions = append(out.Body.Sessions, VncSessionDTO{
				ID:          s.ID,
				TargetID:    s.TargetID,
				TargetName:  tName,
				UserID:      s.UserID,
				UserEmail:   emails[s.UserID],
				UserRole:    s.UserRole,
				StartedAt:   s.StartedAt,
				EndedAt:     s.EndedAt,
				BytesIn:     s.BytesIn,
				BytesOut:    s.BytesOut,
				CloseReason: reason,
			})
		}
		return out, nil
	})

	return r
}

func authzFromCtx(ctx context.Context) *internalclient.SiteAuthzResponse {
	az, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
	return az
}

func humaAuthMiddleware(humaAPI huma.API, verifier *auth.Verifier) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		h := ctx.Header("Authorization")
		if len(h) <= 7 || (h[:7] != "Bearer " && h[:7] != "bearer ") {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "missing bearer access token")
			return
		}
		claims, err := verifier.Verify(ctx.Context(), h[7:])
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "invalid or expired access token")
			return
		}
		next(huma.WithContext(ctx, auth.WithClaims(ctx.Context(), claims)))
	}
}

func humaSiteAuthzMiddleware(humaAPI huma.API, cache *sitecache.Cache, requireOperator bool) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		uid, ok := auth.UserIDFromContext(ctx.Context())
		if !ok {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "unauthenticated")
			return
		}
		siteID, err := uuid.Parse(ctx.Param("siteId"))
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusBadRequest, "invalid siteId")
			return
		}
		az, err := cache.CheckAuthz(ctx.Context(), siteID, uid)
		if err != nil || !az.Allowed {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "site access denied")
			return
		}
		if !az.VncEnabled {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "WebVNC is disabled for this site")
			return
		}
		if requireOperator && !az.IsPlatformAdmin && az.Role != "SITE_OPERATOR" {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "site operator privileges required")
			return
		}
		next(huma.WithContext(ctx, context.WithValue(ctx.Context(), authzCtxKey{}, az)))
	}
}

func mapError(err error) error {
	switch {
	case errors.Is(err, proxy.ErrForbidden):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, proxy.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, proxy.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, proxy.ErrSessionLimitExceeded):
		return huma.Error429TooManyRequests(err.Error())
	case errors.Is(err, proxy.ErrHostOutOfSubnets), api.IsValidationError(err):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		slog.Error("webvnc_unclassified_error", "error", err)
		return huma.Error500InternalServerError("internal server error")
	}
}
