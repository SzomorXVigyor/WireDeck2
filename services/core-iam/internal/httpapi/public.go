package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/telemetry"
	"wiredeck/pkg/version"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/service"
)

type PublicRouterOptions struct {
	EnableDocs   bool
	CookieSecure bool
}

type UserDTO struct {
	ID              uuid.UUID `json:"id"`
	Email           string    `json:"email"`
	Status          string    `json:"status"`
	IsPlatformAdmin bool      `json:"isPlatformAdmin"`
	CreatedAt       time.Time `json:"createdAt"`
}

func toUserDTO(u models.User) UserDTO {
	return UserDTO{
		ID:              u.ID,
		Email:           u.Email,
		Status:          u.Status,
		IsPlatformAdmin: u.IsPlatformAdmin,
		CreatedAt:       u.CreatedAt,
	}
}

type UserSiteMembershipDTO struct {
	SiteID         uuid.UUID  `json:"siteId"`
	SiteName       string     `json:"siteName"`
	SiteSlug       string     `json:"siteSlug"`
	Role           string     `json:"role"`
	ScopeType      string     `json:"scopeType,omitempty"`
	ParentSiteID   *uuid.UUID `json:"parentSiteId,omitempty"`
	ParentSiteName string     `json:"parentSiteName,omitempty"`
}

type AdminUserDTO struct {
	UserDTO
	Memberships []UserSiteMembershipDTO `json:"memberships"`
}

func toAdminUserDTO(u models.User, mems []service.UserSiteMembershipView) AdminUserDTO {
	out := make([]UserSiteMembershipDTO, 0, len(mems))
	if !u.IsPlatformAdmin {
		for _, m := range mems {
			out = append(out, UserSiteMembershipDTO{
				SiteID:         m.SiteID,
				SiteName:       m.SiteName,
				SiteSlug:       m.SiteSlug,
				Role:           m.Role,
				ScopeType:      m.ScopeType,
				ParentSiteID:   m.ParentSiteID,
				ParentSiteName: m.ParentSiteName,
			})
		}
	}
	return AdminUserDTO{
		UserDTO:     toUserDTO(u),
		Memberships: out,
	}
}

func toSiteMemberDTOs(members []models.SiteMembership) []SiteMemberDTO {
	out := make([]SiteMemberDTO, 0, len(members))
	for _, m := range members {
		email := ""
		st := ""
		if m.User != nil {
			email = m.User.Email
			st = m.User.Status
		}
		out = append(out, SiteMemberDTO{
			UserID:    m.UserID,
			Email:     email,
			Status:    st,
			Role:      m.Role,
			CreatedAt: m.CreatedAt,
		})
	}
	return out
}

type SiteDTO struct {
	ID              uuid.UUID                  `json:"id"`
	ScopeType       string                     `json:"scopeType,omitempty"` // SITE | PORTAL
	ParentSiteID    *uuid.UUID                 `json:"parentSiteId,omitempty"`
	ParentSiteName  string                     `json:"parentSiteName,omitempty"`
	Name            string                     `json:"name"`
	Slug            string                     `json:"slug,omitempty"`
	Description     string                     `json:"description,omitempty"`
	VPNMode         string                     `json:"vpnMode,omitempty"`
	Role            string                     `json:"role,omitempty"`
	VncEnabled      bool                       `json:"vncEnabled"`
	WebviewEnabled  bool                       `json:"webviewEnabled"`
	IsActive        bool                       `json:"isActive"`
	Status          string                     `json:"status"`
	HandshakeState  string                     `json:"handshakeState"`
	LastHandshakeAt *time.Time                 `json:"lastHandshakeAt,omitempty"`
	LanSubnets      []string                   `json:"lanSubnets,omitempty"`
	Wireguard       *wireguard.Meta            `json:"wireguard,omitempty"`
	Limits          *internalclient.SiteLimits `json:"limits,omitempty"`
	CreatedAt       time.Time                  `json:"createdAt"`
}

// toSiteDTO maps Site to DTO. Full WireGuard metadata is Platform Admin only;
// allowed LAN subnets and resource limits are also exposed to Site Operators.
func toSiteDTO(s models.Site, role string, includeWG bool) SiteDTO {
	dto := SiteDTO{
		ID:              s.ID,
		ScopeType:       "SITE",
		Name:            s.Name,
		Slug:            s.Slug,
		VPNMode:         s.VPNMode,
		Role:            role,
		VncEnabled:      s.VncEnabled,
		WebviewEnabled:  s.WebviewEnabled,
		IsActive:        s.IsActive,
		Status:          s.Status,
		HandshakeState:  s.HandshakeState,
		LastHandshakeAt: s.LastHandshakeAt,
		CreatedAt:       s.CreatedAt,
	}
	if includeWG || role == models.RoleSiteOperator {
		if len(s.WireguardMeta.LanSubnets) > 0 {
			dto.LanSubnets = s.WireguardMeta.LanSubnets
		}
		lim := s.Limits
		if !includeWG {
			lim.MaxRegisters = nil
		}
		dto.Limits = &lim
	}
	if includeWG {
		m := s.WireguardMeta
		dto.Wireguard = &m
	}
	return dto
}

// toAccessibleSiteDTO maps either a physical site or a sub-site portal to SiteDTO.
// External portal members receive a sanitized view with no parent site or subnet topology.
func toAccessibleSiteDTO(item service.AccessibleSite, includeWG bool) SiteDTO {
	if item.ScopeType == "PORTAL" {
		dto := SiteDTO{
			ID:             item.Site.ID,
			ScopeType:      "PORTAL",
			Name:           item.Site.Name,
			Description:    item.Description,
			Role:           item.Role,
			VncEnabled:     item.Site.VncEnabled,
			WebviewEnabled: item.Site.WebviewEnabled,
			IsActive:       item.Site.IsActive,
			Status:         item.Site.Status,
			HandshakeState: item.Site.HandshakeState,
			CreatedAt:      item.Site.CreatedAt,
		}
		if item.Role == models.RoleSiteOperator || includeWG {
			dto.ParentSiteID = item.ParentSiteID
			dto.ParentSiteName = item.ParentSiteName
			dto.VPNMode = item.Site.VPNMode
			dto.LastHandshakeAt = item.Site.LastHandshakeAt
			if len(item.LanSubnets) > 0 {
				dto.LanSubnets = item.LanSubnets
			}
			lim := item.Site.Limits
			if !includeWG {
				lim.MaxRegisters = nil
			}
			dto.Limits = &lim
		}
		return dto
	}
	return toSiteDTO(item.Site, item.Role, includeWG)
}

// toAccessibleSiteDTOs maps a caller's whole site list. A sub-site also carries its parent's ID when
// that parent is in the same list, so the UI can hide the sub-site; other members never learn of a parent.
func toAccessibleSiteDTOs(items []service.AccessibleSite, includeWG bool) []SiteDTO {
	sites := make(map[uuid.UUID]bool, len(items))
	for _, item := range items {
		if item.ScopeType != "PORTAL" {
			sites[item.Site.ID] = true
		}
	}
	out := make([]SiteDTO, len(items))
	for i, item := range items {
		out[i] = toAccessibleSiteDTO(item, includeWG)
		if item.ParentSiteID != nil && sites[*item.ParentSiteID] {
			out[i].ParentSiteID = item.ParentSiteID
		}
	}
	return out
}

type SiteMemberDTO struct {
	UserID    uuid.UUID `json:"userId"`
	Email     string    `json:"email"`
	Status    string    `json:"status"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
}

// Inputs and outputs shared by several route groups.

type SiteIDInput struct {
	SiteID uuid.UUID `path:"siteId" format:"uuid"`
}

type SiteOutput struct {
	Body SiteDTO
}

type ListSitesOutput struct {
	Body struct {
		Sites []SiteDTO `json:"sites"`
	}
}

type SiteMemberUserInput struct {
	SiteID uuid.UUID `path:"siteId" format:"uuid"`
	UserID uuid.UUID `path:"userId" format:"uuid"`
}

type ListMembersOutput struct {
	Body struct {
		Members []SiteMemberDTO `json:"members"`
	}
}

type ResendInviteOutput struct {
	Body struct {
		InviteSent bool `json:"inviteSent"`
	}
}

type LogoutOutput struct {
	SetCookie http.Cookie `header:"Set-Cookie"`
}

type SiteVPNPeerIDInput struct {
	SiteID uuid.UUID `path:"siteId" format:"uuid"`
	PeerID uuid.UUID `path:"peerId" format:"uuid"`
}

type SiteVPNDetailsOutput struct {
	Body service.SiteVPNDetails
}

type VPNPeerConfigOutput struct {
	Body service.VPNPeerConfigDownload
}

// NewPublicRouter builds the schema-validated Huma v2 public HTTP router for core-iam (:8080)
// with separated Auth, User, Site Operator, and Platform Admin route groups.
func NewPublicRouter(svc *service.IAMService, verifier *auth.Verifier, opts PublicRouterOptions) http.Handler {
	r := chi.NewRouter()
	r.Use(telemetry.CorrelationIDMiddleware)
	r.Use(telemetry.RequestLogger)

	// JWKS endpoint (standard RFC 7517 public discovery)
	r.Get("/api/v1/iam/.well-known/jwks.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		_ = json.NewEncoder(w).Encode(svc.Signer().JWKS())
	})

	humaAPI := api.NewHumaAPI(r, "WireDeck Core IAM API", version.Version, "/api/v1/iam", opts.EnableDocs)

	// Public authentication endpoints (/api/v1/iam/auth/*)
	registerAuthRoutes(humaAPI, svc, opts)

	// Authenticated user and member endpoints (/api/v1/iam/me/*, /sites*)
	userGroup := huma.NewGroup(humaAPI)
	userGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier, svc))
	registerUserRoutes(userGroup, svc, opts)

	// Site Operator endpoints (/api/v1/iam/sites/{siteId}/operator/*)
	siteOpGroup := huma.NewGroup(humaAPI)
	siteOpGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier, svc), humaSiteOperatorMiddleware(humaAPI, svc))
	registerSiteOperatorRoutes(siteOpGroup, svc)

	// Platform Admin endpoints (/api/v1/iam/admin/*)
	platformGroup := huma.NewGroup(humaAPI)
	platformGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier, svc), humaPlatformAdminMiddleware(humaAPI, svc))
	registerAdminUserRoutes(platformGroup, svc)
	registerAdminSiteRoutes(platformGroup, svc)
	registerAdminRunnerRoutes(platformGroup, svc)
	registerAdminVPNRoutes(platformGroup, svc)
	registerAdminRouterRoutes(platformGroup, svc)

	registerPortalRoutes(siteOpGroup, platformGroup, svc)

	return r
}

// Huma RBAC group middlewares

func humaAuthMiddleware(humaAPI huma.API, verifier *auth.Verifier, svc *service.IAMService) func(huma.Context, func(huma.Context)) {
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
		uid, err := uuid.Parse(claims.Subject)
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "invalid token subject")
			return
		}
		if svc != nil {
			state, err := svc.ResolveLiveUserState(ctx.Context(), uid)
			if err != nil {
				if errors.Is(err, service.ErrNotFound) {
					_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "user account no longer exists")
					return
				}
				_ = huma.WriteErr(humaAPI, ctx, http.StatusServiceUnavailable, "authentication state temporarily unavailable")
				return
			}
			if state != nil {
				if state.Status != models.UserStatusActive {
					_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "account is disabled or not activated")
					return
				}
				cloned := *claims
				cloned.IsPlatformAdmin = state.IsPlatformAdmin
				claims = &cloned
			}
		}
		next(huma.WithContext(ctx, auth.WithClaims(ctx.Context(), claims)))
	}
}

func humaPlatformAdminMiddleware(humaAPI huma.API, svc *service.IAMService) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		claims, ok := auth.ClaimsFromContext(ctx.Context())
		uid, uidOK := auth.UserIDFromContext(ctx.Context())
		if !ok || !uidOK || !claims.IsPlatformAdmin {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "platform administrator privileges required")
			return
		}
		if svc != nil {
			if err := svc.VerifyPlatformAdminDB(ctx.Context(), uid); err != nil {
				if errors.Is(err, service.ErrForbidden) {
					_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "platform administrator privileges required")
					return
				}
				_ = huma.WriteErr(humaAPI, ctx, http.StatusServiceUnavailable, "administrator verification temporarily unavailable")
				return
			}
		}
		next(ctx)
	}
}

func humaSiteOperatorMiddleware(humaAPI huma.API, svc *service.IAMService) func(huma.Context, func(huma.Context)) {
	return func(ctx huma.Context, next func(huma.Context)) {
		claims, ok := auth.ClaimsFromContext(ctx.Context())
		uid, uidOK := auth.UserIDFromContext(ctx.Context())
		if !ok || !uidOK {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusUnauthorized, "unauthenticated")
			return
		}
		siteID, err := uuid.Parse(ctx.Param("siteId"))
		if err != nil {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusBadRequest, "invalid siteId")
			return
		}
		role, allowed, err := svc.CheckSiteRole(ctx.Context(), siteID, uid, claims.IsPlatformAdmin)
		if err != nil || !allowed || role != models.RoleSiteOperator {
			_ = huma.WriteErr(humaAPI, ctx, http.StatusForbidden, "site operator privileges required")
			return
		}
		next(ctx)
	}
}

type catchAllErrorDetail struct {
	Code     string   `json:"code"`
	Detected []string `json:"detected"`
}

func (e catchAllErrorDetail) Error() string { return e.Code }

func mapError(err error) error {
	var catchAll *wireguard.CatchAllAllowedIPsError
	if errors.As(err, &catchAll) {
		return huma.Error422UnprocessableEntity(catchAll.Error(), catchAllErrorDetail{
			Code:     "CATCHALL_ALLOWED_IPS",
			Detected: catchAll.Detected,
		})
	}
	switch {
	case errors.Is(err, service.ErrInvalidCurrentPassword), errors.Is(err, service.ErrLegalAcceptanceRequired):
		return huma.Error400BadRequest(err.Error())
	case errors.Is(err, service.ErrInvalidCredential), errors.Is(err, service.ErrInvalidToken):
		return huma.Error401Unauthorized(err.Error())
	case errors.Is(err, service.ErrUserDisabled), errors.Is(err, service.ErrForbidden):
		return huma.Error403Forbidden(err.Error())
	case errors.Is(err, service.ErrNotFound):
		return huma.Error404NotFound(err.Error())
	case errors.Is(err, service.ErrConflict):
		return huma.Error409Conflict(err.Error())
	case errors.Is(err, service.ErrTooManyRequests):
		return huma.Error429TooManyRequests(err.Error())
	case errors.Is(err, service.ErrRouterUnavailable):
		return huma.Error502BadGateway(err.Error())
	case errors.Is(err, service.ErrLimitExceeded), api.IsValidationError(err):
		return huma.Error422UnprocessableEntity(err.Error())
	default:
		slog.Error("core_iam_unclassified_error", "error", err)
		return huma.Error500InternalServerError("internal server error")
	}
}
