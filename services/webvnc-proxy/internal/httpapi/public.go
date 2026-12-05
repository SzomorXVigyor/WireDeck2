package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/coder/websocket"
	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/telemetry"
	"wiredeck/pkg/version"
	"wiredeck/services/webvnc-proxy/internal/models"
	"wiredeck/services/webvnc-proxy/internal/proxy"
	"wiredeck/services/webvnc-proxy/internal/sitecache"
)

type authzCtxKey struct{}

type VncTargetDTO struct {
	ID              uuid.UUID  `json:"id"`
	SiteID          uuid.UUID  `json:"siteId"`
	PortalID        *uuid.UUID `json:"portalId,omitempty"`
	Name            string     `json:"name"`
	Host            string     `json:"host,omitempty"`
	Port            int        `json:"port,omitempty"`
	AccessMode      string     `json:"accessMode,omitempty"`
	ViewOnly        bool       `json:"viewOnly,omitempty"`
	AllowCtrlAltDel bool       `json:"allowCtrlAltDel"`
	HasPassword     bool       `json:"hasPassword,omitempty"`
	IsActive        bool       `json:"isActive"`
	CreatedAt       time.Time  `json:"createdAt"`
}

func toTargetDTO(t models.VncTarget) VncTargetDTO {
	mode := t.AccessMode
	if mode == "" {
		mode = "INTERACTIVE"
	}
	return VncTargetDTO{
		ID:              t.ID,
		SiteID:          t.SiteID,
		PortalID:        t.PortalID,
		Name:            t.Name,
		Host:            t.Host,
		Port:            t.Port,
		AccessMode:      mode,
		ViewOnly:        mode == "VIEW_ONLY",
		AllowCtrlAltDel: mode != "VIEW_ONLY",
		HasPassword:     len(t.PasswordEncrypted) > 0,
		IsActive:        t.IsActive,
		CreatedAt:       t.CreatedAt,
	}
}

// toSanitizedPortalTargetDTO omits internal LAN host/port and auth metadata for external portal users.
func toSanitizedPortalTargetDTO(t models.VncTarget, az *internalclient.SiteAuthzResponse) VncTargetDTO {
	viewOnly := t.AccessMode == "VIEW_ONLY"
	allowCAD := true
	if az != nil && az.Capabilities != nil {
		if az.Capabilities.Vnc.DefaultMode == "VIEW_ONLY" {
			viewOnly = true
		}
		allowCAD = az.Capabilities.Vnc.AllowCtrlAltDel
	}
	if viewOnly {
		allowCAD = false
	}
	scopeID := t.SiteID
	if t.PortalID != nil {
		scopeID = *t.PortalID
	}
	return VncTargetDTO{
		ID:              t.ID,
		SiteID:          scopeID,
		PortalID:        t.PortalID,
		Name:            t.Name,
		AccessMode:      t.AccessMode,
		ViewOnly:        viewOnly,
		AllowCtrlAltDel: allowCAD,
		IsActive:        t.IsActive,
		CreatedAt:       t.CreatedAt,
	}
}

type VncSessionDTO struct {
	ID          uuid.UUID  `json:"id"`
	TargetID    *uuid.UUID `json:"targetId,omitempty"`
	TargetName  string     `json:"targetName"`
	UserID      uuid.UUID  `json:"userId"`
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
				out.Body.Targets[i] = toSanitizedPortalTargetDTO(t, az)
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
			Ticket    string    `json:"ticket"`
			ExpiresAt time.Time `json:"expiresAt"`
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
		tok, exp, err := svc.IssueTicket(ctx, in.SiteID, az, in.Body.TargetID, uid)
		if err != nil {
			return nil, mapError(err)
		}
		out := &IssueTicketOutput{}
		out.Body.Ticket = tok
		out.Body.ExpiresAt = exp
		return out, nil
	})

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
			Name     string `json:"name" minLength:"1" maxLength:"100" required:"true"`
			Host     string `json:"host" format:"ipv4" required:"true"`
			Port     int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			Password string `json:"password,omitempty" maxLength:"128"`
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

	// Sub-Site (Portal) VNC edge point CRUD (Site Operator, strictly constrained to portal's attached VPN endpoints)
	resolvePortalScope := func(ctx context.Context, siteID, portalID uuid.UUID) (*internalclient.SiteAuthzResponse, error) {
		uid, _ := auth.UserIDFromContext(ctx)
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
	type CreatePortalTargetReq struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		Body     struct {
			Name       string `json:"name" minLength:"1" maxLength:"100" required:"true"`
			Host       string `json:"host" format:"ipv4" required:"true"`
			Port       int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			AccessMode string `json:"accessMode,omitempty" enum:"VIEW_ONLY,INTERACTIVE"`
			Password   string `json:"password,omitempty" maxLength:"128"`
		}
	}
	type UpdatePortalTargetReq struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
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
	type PortalTargetIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		TargetID uuid.UUID `path:"targetId" format:"uuid"`
	}
	type ReorderPortalTargetsInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		Body     struct {
			TargetIDs []uuid.UUID `json:"targetIds" minItems:"1" maxItems:"500"`
		}
	}

	huma.Register(opGroup, huma.Operation{
		OperationID: "vncOperatorListPortalTargets",
		Method:      http.MethodGet,
		Path:        "/api/v1/vnc/sites/{siteId}/operator/portals/{portalId}/targets",
		Summary:     "List dedicated VNC edge points attached to a sub-site portal (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalInput) (*ListTargetsOutput, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		pid := in.PortalID
		list, err := svc.ListTargets(ctx, in.SiteID, &pid, false)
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

	huma.Register(opGroup, huma.Operation{
		OperationID:   "vncOperatorCreatePortalTarget",
		Method:        http.MethodPost,
		Path:          "/api/v1/vnc/sites/{siteId}/operator/portals/{portalId}/targets",
		Summary:       "Create a VNC edge point strictly inside a sub-site portal's attached VPN endpoints (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreatePortalTargetReq) (*TargetOutput, error) {
		paz, err := resolvePortalScope(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, err
		}
		pid := in.PortalID
		t, err := svc.CreateTarget(ctx, proxy.CreateTargetInput{
			SiteID:     in.SiteID,
			PortalID:   &pid,
			Name:       in.Body.Name,
			Host:       in.Body.Host,
			Port:       in.Body.Port,
			AccessMode: in.Body.AccessMode,
			Password:   in.Body.Password,
			LanSubnets: paz.AllowedEndpoints,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &TargetOutput{Body: toTargetDTO(*t)}, nil
	})

	huma.Register(opGroup, huma.Operation{
		OperationID: "vncOperatorUpdatePortalTarget",
		Method:      http.MethodPatch,
		Path:        "/api/v1/vnc/sites/{siteId}/operator/portals/{portalId}/targets/{targetId}",
		Summary:     "Update a sub-site portal VNC edge point (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdatePortalTargetReq) (*TargetOutput, error) {
		paz, err := resolvePortalScope(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, err
		}
		pid := in.PortalID
		t, err := svc.UpdateTarget(ctx, proxy.UpdateTargetInput{
			SiteID:        in.SiteID,
			PortalID:      &pid,
			TargetID:      in.TargetID,
			Name:          in.Body.Name,
			Host:          in.Body.Host,
			Port:          in.Body.Port,
			AccessMode:    in.Body.AccessMode,
			Password:      in.Body.Password,
			ClearPassword: in.Body.ClearPassword,
			IsActive:      in.Body.IsActive,
			LanSubnets:    paz.AllowedEndpoints,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &TargetOutput{Body: toTargetDTO(*t)}, nil
	})

	huma.Register(opGroup, huma.Operation{
		OperationID:   "vncOperatorReorderPortalTargets",
		Method:        http.MethodPost,
		Path:          "/api/v1/vnc/sites/{siteId}/operator/portals/{portalId}/targets/reorder",
		Summary:       "Persist display order for sub-site portal VNC edge points (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ReorderPortalTargetsInput) (*struct{}, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		pid := in.PortalID
		if err := svc.ReorderTargets(ctx, in.SiteID, &pid, in.Body.TargetIDs); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	huma.Register(opGroup, huma.Operation{
		OperationID:   "vncOperatorDeletePortalTarget",
		Method:        http.MethodDelete,
		Path:          "/api/v1/vnc/sites/{siteId}/operator/portals/{portalId}/targets/{targetId}",
		Summary:       "Delete a sub-site portal VNC edge point (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *PortalTargetIDInput) (*struct{}, error) {
		if _, err := resolvePortalScope(ctx, in.SiteID, in.PortalID); err != nil {
			return nil, err
		}
		pid := in.PortalID
		if err := svc.DeleteTarget(ctx, in.SiteID, &pid, in.TargetID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type ListSessionsOutput struct {
		Body struct {
			Sessions []VncSessionDTO `json:"sessions"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "vncOperatorListSessions",
		Method:      http.MethodGet,
		Path:        "/api/v1/vnc/sites/{siteId}/operator/sessions",
		Summary:     "View recent and active VNC sessions on this site (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListSessionsOutput, error) {
		siteID, portalID, _ := resolveOpScope(in.SiteID, authzFromCtx(ctx))
		rows, err := svc.ListSessions(ctx, siteID, portalID, 50)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListSessionsOutput{}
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
