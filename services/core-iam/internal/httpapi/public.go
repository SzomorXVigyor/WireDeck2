package httpapi

import (
	"context"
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
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/version"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/service"
)

const refreshCookieName = "wd2_refresh"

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

	makeRefreshCookie := func(raw string, expires time.Time) http.Cookie {
		return http.Cookie{
			Name:     refreshCookieName,
			Value:    raw,
			Path:     "/api/v1/iam/auth",
			HttpOnly: true,
			Secure:   opts.CookieSecure,
			SameSite: http.SameSiteStrictMode,
			Expires:  expires,
		}
	}
	clearRefreshCookie := func() http.Cookie {
		return http.Cookie{
			Name:     refreshCookieName,
			Value:    "",
			Path:     "/api/v1/iam/auth",
			HttpOnly: true,
			Secure:   opts.CookieSecure,
			SameSite: http.SameSiteStrictMode,
			MaxAge:   -1,
		}
	}

	// Public authentication endpoints (/api/v1/iam/auth/*)
	type LoginInput struct {
		Body struct {
			Email    string `json:"email" format:"email" required:"true"`
			Password string `json:"password" minLength:"1" required:"true"`
		}
	}
	type AuthResponse struct {
		SetCookie http.Cookie `header:"Set-Cookie"`
		Body      struct {
			AccessToken string    `json:"accessToken"`
			ExpiresAt   time.Time `json:"expiresAt"`
			User        UserDTO   `json:"user"`
		}
	}

	huma.Register(humaAPI, huma.Operation{
		OperationID: "authLogin",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/auth/login",
		Summary:     "Authenticate with email and password",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *LoginInput) (*AuthResponse, error) {
		res, err := svc.Login(ctx, in.Body.Email, in.Body.Password)
		if err != nil {
			return nil, mapError(err)
		}
		out := &AuthResponse{SetCookie: makeRefreshCookie(res.RefreshToken, res.RefreshExpiresAt)}
		out.Body.AccessToken = res.AccessToken
		out.Body.ExpiresAt = res.AccessExpiresAt
		out.Body.User = toUserDTO(res.User)
		return out, nil
	})

	type RefreshInput struct {
		RefreshCookie http.Cookie `cookie:"wd2_refresh"`
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "authRefresh",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/auth/refresh",
		Summary:     "Rotate HttpOnly refresh cookie and issue a new RS256 access token",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *RefreshInput) (*AuthResponse, error) {
		res, err := svc.Refresh(ctx, in.RefreshCookie.Value)
		if err != nil {
			return nil, mapError(err)
		}
		out := &AuthResponse{SetCookie: makeRefreshCookie(res.RefreshToken, res.RefreshExpiresAt)}
		out.Body.AccessToken = res.AccessToken
		out.Body.ExpiresAt = res.AccessExpiresAt
		out.Body.User = toUserDTO(res.User)
		return out, nil
	})

	type LogoutInput struct {
		RefreshCookie http.Cookie `cookie:"wd2_refresh"`
	}
	type LogoutOutput struct {
		SetCookie http.Cookie `header:"Set-Cookie"`
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authLogout",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/logout",
		Summary:       "Revoke current refresh token and clear cookie",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *LogoutInput) (*LogoutOutput, error) {
		_ = svc.Logout(ctx, in.RefreshCookie.Value)
		return &LogoutOutput{SetCookie: clearRefreshCookie()}, nil
	})

	type VerifyTokenInput struct {
		Body struct {
			Token string `json:"token" required:"true"`
			Type  string `json:"type" enum:"INVITE,PASSWORD_RESET" required:"true"`
		}
	}
	type VerifyTokenOutput struct {
		Body struct {
			Valid  bool   `json:"valid"`
			Reason string `json:"reason,omitempty"`
			Email  string `json:"email,omitempty"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "authVerifyToken",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/auth/verify-token",
		Summary:     "Check whether an account activation or password reset link token is valid before showing the password form",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *VerifyTokenInput) (*VerifyTokenOutput, error) {
		res := svc.VerifyUserToken(ctx, in.Body.Token, in.Body.Type)
		out := &VerifyTokenOutput{}
		out.Body.Valid = res.Valid
		out.Body.Reason = res.Reason
		out.Body.Email = res.Email
		return out, nil
	})

	type PublicConfigOutput struct {
		Body service.PublicConfig
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "getPublicConfig",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/public-config",
		Summary:     "Return public login/support configuration such as support email",
		Tags:        []string{"Auth"},
	}, func(_ context.Context, _ *struct{}) (*PublicConfigOutput, error) {
		return &PublicConfigOutput{Body: svc.PublicConfig()}, nil
	})

	type LegalOutput struct {
		Body service.LegalConfig
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "getLegalLinks",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/legal",
		Summary:     "Return configured external Privacy Policy and Terms of Service URLs",
		Tags:        []string{"Auth"},
	}, func(_ context.Context, _ *struct{}) (*LegalOutput, error) {
		return &LegalOutput{Body: svc.LegalConfig()}, nil
	})

	type LegalDocInput struct {
		Doc string `path:"doc" enum:"privacy,terms"`
	}
	type LegalDocOutput struct {
		Body service.LegalDocument
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID: "getLegalDocument",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/legal/{doc}",
		Summary:     "Fetch configured remote legal document content for same-domain styled rendering",
		Tags:        []string{"Auth"},
	}, func(ctx context.Context, in *LegalDocInput) (*LegalDocOutput, error) {
		doc, err := svc.FetchLegalDocument(ctx, in.Doc)
		if err != nil {
			if errors.Is(err, service.ErrNotFound) {
				return nil, huma.Error404NotFound("legal document not available")
			}
			return nil, huma.Error502BadGateway(err.Error())
		}
		return &LegalDocOutput{Body: *doc}, nil
	})

	type AcceptInviteInput struct {
		Body struct {
			Token         string `json:"token" minLength:"16" required:"true"`
			Password      string `json:"password" minLength:"8" maxLength:"128" required:"true"`
			AcceptedLegal bool   `json:"acceptedLegal,omitempty"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authAcceptInvite",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/accept-invite",
		Summary:       "Activate an invited user account and set initial password",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *AcceptInviteInput) (*struct{}, error) {
		if err := svc.AcceptInvite(ctx, in.Body.Token, in.Body.Password, in.Body.AcceptedLegal); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type ForgotPasswordInput struct {
		Body struct {
			Email string `json:"email" format:"email" required:"true"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authForgotPassword",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/forgot-password",
		Summary:       "Request a password reset email",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *ForgotPasswordInput) (*struct{}, error) {
		svc.RequestPasswordReset(ctx, in.Body.Email)
		return nil, nil
	})

	type ResetPasswordInput struct {
		Body struct {
			Token       string `json:"token" minLength:"16" required:"true"`
			NewPassword string `json:"newPassword" minLength:"8" maxLength:"128" required:"true"`
		}
	}
	huma.Register(humaAPI, huma.Operation{
		OperationID:   "authResetPassword",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/auth/reset-password",
		Summary:       "Complete a password reset using an emailed token",
		Tags:          []string{"Auth"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ResetPasswordInput) (*struct{}, error) {
		if err := svc.ResetPassword(ctx, in.Body.Token, in.Body.NewPassword); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	// Authenticated user and member endpoints (/api/v1/iam/me/*, /sites*)
	userGroup := huma.NewGroup(humaAPI)
	userGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier, svc))

	type MeOutput struct {
		Body UserDTO
	}
	huma.Register(userGroup, huma.Operation{
		OperationID: "getMe",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/me",
		Summary:     "Return current authenticated user profile",
		Tags:        []string{"User"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*MeOutput, error) {
		uid, ok := auth.UserIDFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("unauthenticated")
		}
		u, err := svc.GetUser(ctx, uid)
		if err != nil {
			return nil, mapError(err)
		}
		return &MeOutput{Body: toUserDTO(*u)}, nil
	})

	type ChangePasswordInput struct {
		Body struct {
			CurrentPassword string `json:"currentPassword" minLength:"1" required:"true"`
			NewPassword     string `json:"newPassword" minLength:"8" maxLength:"128" required:"true"`
		}
	}
	huma.Register(userGroup, huma.Operation{
		OperationID:   "changeMyPassword",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/me/change-password",
		Summary:       "Change current user's password and revoke all active sessions",
		Tags:          []string{"User"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *ChangePasswordInput) (*LogoutOutput, error) {
		uid, _ := auth.UserIDFromContext(ctx)
		if err := svc.ChangePassword(ctx, uid, in.Body.CurrentPassword, in.Body.NewPassword); err != nil {
			return nil, mapError(err)
		}
		return &LogoutOutput{SetCookie: clearRefreshCookie()}, nil
	})

	type DeleteMyAccountInput struct {
		Body struct {
			CurrentPassword string `json:"currentPassword" minLength:"1" required:"true"`
		}
	}
	huma.Register(userGroup, huma.Operation{
		OperationID:   "deleteMyAccount",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/me/delete",
		Summary:       "Permanently delete the current non-admin user's profile (sites remain intact for other operators and platform admins)",
		Tags:          []string{"User"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *DeleteMyAccountInput) (*LogoutOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		if claims != nil && claims.IsPlatformAdmin {
			return nil, huma.Error403Forbidden("platform administrators cannot delete their own profile")
		}
		uid, _ := auth.UserIDFromContext(ctx)
		if err := svc.DeleteOwnAccount(ctx, uid, in.Body.CurrentPassword); err != nil {
			return nil, mapError(err)
		}
		return &LogoutOutput{SetCookie: clearRefreshCookie()}, nil
	})

	type ListSitesOutput struct {
		Body struct {
			Sites []SiteDTO `json:"sites"`
		}
	}
	huma.Register(userGroup, huma.Operation{
		OperationID: "listAccessibleSites",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/sites",
		Summary:     "List sites accessible to the authenticated caller",
		Tags:        []string{"User"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*ListSitesOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		uid, _ := auth.UserIDFromContext(ctx)
		items, err := svc.ListAccessibleSites(ctx, uid, claims.IsPlatformAdmin)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListSitesOutput{}
		// WireGuard metadata is strictly Platform Admin only; portals omit internal site fields.
		out.Body.Sites = toAccessibleSiteDTOs(items, claims.IsPlatformAdmin)
		return out, nil
	})

	type SiteIDInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
	}
	type SiteOutput struct {
		Body SiteDTO
	}
	huma.Register(userGroup, huma.Operation{
		OperationID: "getSite",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/sites/{siteId}",
		Summary:     "Get details for an accessible site",
		Tags:        []string{"User"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		uid, _ := auth.UserIDFromContext(ctx)
		item, err := svc.GetSiteForUser(ctx, in.SiteID, uid, claims.IsPlatformAdmin)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteOutput{Body: toAccessibleSiteDTO(*item, claims.IsPlatformAdmin)}, nil
	})

	// Site Operator endpoints (/api/v1/iam/sites/{siteId}/operator/*)
	siteOpGroup := huma.NewGroup(humaAPI)
	siteOpGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier, svc), humaSiteOperatorMiddleware(humaAPI, svc))

	type OperatorUpdateSiteInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name string `json:"name" minLength:"2" maxLength:"100" required:"true"`
		}
	}
	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorUpdateSite",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/sites/{siteId}/operator/settings",
		Summary:     "Rename a physical site (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *OperatorUpdateSiteInput) (*SiteOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		site, err := svc.OperatorRenameSite(ctx, in.SiteID, in.Body.Name)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteOutput{Body: toSiteDTO(*site, models.RoleSiteOperator, claims != nil && claims.IsPlatformAdmin)}, nil
	})

	type ListMembersOutput struct {
		Body struct {
			Members []SiteMemberDTO `json:"members"`
		}
	}
	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorListMembers",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/sites/{siteId}/operator/members",
		Summary:     "List members assigned to a site (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListMembersOutput, error) {
		members, err := svc.ListSiteMembers(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListMembersOutput{}
		out.Body.Members = toSiteMemberDTOs(members)
		return out, nil
	})

	type OperatorInviteMemberInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Email string `json:"email" format:"email" maxLength:"254" required:"true"`
		}
	}
	type OperatorInviteMemberOutput struct {
		Body struct {
			Member     SiteMemberDTO `json:"member"`
			CreatedNew bool          `json:"createdNew"`
			InviteSent bool          `json:"inviteSent"`
		}
	}
	huma.Register(siteOpGroup, huma.Operation{
		OperationID:   "siteOperatorInviteMember",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/sites/{siteId}/operator/members/invite",
		Summary:       "Add an existing non-admin user or invite a new email to the site as SITE_MEMBER (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *OperatorInviteMemberInput) (*OperatorInviteMemberOutput, error) {
		u, sm, createdNew, inviteSent, err := svc.OperatorInviteSiteMember(ctx, in.SiteID, in.Body.Email)
		if err != nil {
			return nil, mapError(err)
		}
		out := &OperatorInviteMemberOutput{}
		out.Body.Member = SiteMemberDTO{
			UserID:    u.ID,
			Email:     u.Email,
			Status:    u.Status,
			Role:      sm.Role,
			CreatedAt: sm.CreatedAt,
		}
		out.Body.CreatedNew = createdNew
		out.Body.InviteSent = inviteSent
		return out, nil
	})

	type SiteMemberUserInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		UserID uuid.UUID `path:"userId" format:"uuid"`
	}
	type ResendInviteOutput struct {
		Body struct {
			InviteSent bool `json:"inviteSent"`
		}
	}
	huma.Register(siteOpGroup, huma.Operation{
		OperationID:   "siteOperatorRemoveMember",
		Method:        http.MethodDelete,
		Path:          "/api/v1/iam/sites/{siteId}/operator/members/{userId}",
		Summary:       "Revoke a SITE_MEMBER's access to this site without deleting their user or invitation (Site Operator)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SiteMemberUserInput) (*struct{}, error) {
		// Strictly enforce Site Operator least-privilege rules on this route: only SITE_MEMBER
		// memberships can be revoked here. Platform Admins revoke SITE_OPERATORs via /admin/sites/{siteId}/members/{userId}.
		if err := svc.OperatorRemoveSiteMember(ctx, in.SiteID, in.UserID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorResendInvite",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/sites/{siteId}/operator/members/{userId}/resend-invite",
		Summary:     "Resend the invitation email of an INVITED SITE_MEMBER of this site (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteMemberUserInput) (*ResendInviteOutput, error) {
		// Strictly enforce Site Operator least-privilege rules: only non-admin SITE_MEMBER invites
		// can be resent here. Platform Admins resend any user's invite via /admin/users/{userId}/resend-invite.
		sent, err := svc.OperatorResendInvite(ctx, in.SiteID, in.UserID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ResendInviteOutput{}
		out.Body.InviteSent = sent
		return out, nil
	})

	type SiteVPNDetailsOutput struct {
		Body service.SiteVPNDetails
	}
	type SiteVPNPeerIDInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		PeerID uuid.UUID `path:"peerId" format:"uuid"`
	}
	type VPNPeerConfigOutput struct {
		Body service.VPNPeerConfigDownload
	}

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorListVPNPeers",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/sites/{siteId}/operator/vpn/peers",
		Summary:     "List non-system managed VPN endpoints and live connection status (Site Operator, hidden system peers omitted)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteVPNDetailsOutput, error) {
		details, err := svc.GetSiteVPNDetailsForScope(ctx, in.SiteID, false)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteVPNDetailsOutput{Body: *details}, nil
	})

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorDownloadVPNPeerConfig",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/sites/{siteId}/operator/vpn/peers/{peerId}/config",
		Summary:     "Download .conf or MikroTik .rsc config for any non-system VPN endpoint (Site Operator; hidden system peers return 404)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteVPNPeerIDInput) (*VPNPeerConfigOutput, error) {
		// Strictly enforce Site Operator rules (even if a Platform Admin calls the operator route,
		// admin uses /admin/sites/{siteId}/vpn/peers/{peerId}/config for hidden system peer configs).
		dl, err := svc.RenderVPNPeerConfig(ctx, in.SiteID, in.PeerID, false)
		if err != nil {
			return nil, mapError(err)
		}
		return &VPNPeerConfigOutput{Body: *dl}, nil
	})

	type OperatorUpdateVPNPeerReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		PeerID uuid.UUID `path:"peerId" format:"uuid"`
		Body   struct {
			Name      *string `json:"name,omitempty" minLength:"2" maxLength:"100"`
			Notes     *string `json:"notes,omitempty" maxLength:"500"`
			IsEnabled *bool   `json:"isEnabled,omitempty"`
		}
	}
	type OperatorUpdateVPNPeerOutput struct {
		Body struct {
			Peer     service.VPNPeerView `json:"peer"`
			Warnings []string            `json:"warnings,omitempty"`
		}
	}
	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorUpdateVPNPeer",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/sites/{siteId}/operator/vpn/peers/{peerId}",
		Summary:     "Update a non-system VPN endpoint's name, notes, or enabled status (Site Operator; hidden system peers return 404)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *OperatorUpdateVPNPeerReq) (*OperatorUpdateVPNPeerOutput, error) {
		peer, warnings, err := svc.OperatorUpdateVPNPeer(ctx, in.SiteID, in.PeerID, service.OperatorUpdateVPNPeerInput{
			Name:      in.Body.Name,
			Notes:     in.Body.Notes,
			IsEnabled: in.Body.IsEnabled,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &OperatorUpdateVPNPeerOutput{}
		out.Body.Peer = *peer
		out.Body.Warnings = warnings
		return out, nil
	})

	// Sub-Site (Portal) shared DTOs; both Site Operators (scoped to their operated physical sites)
	// and Platform Admins can manage sub-site lifecycle and VPN endpoint attachment.
	type ListPortalsOutput struct {
		Body struct {
			Portals []service.PortalSummary `json:"portals"`
		}
	}
	type PortalDetailOutput struct {
		Body service.PortalDetail
	}
	type SitePortalIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
	}
	type CreatePortalReqInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name           string `json:"name" minLength:"1" maxLength:"120" required:"true"`
			Description    string `json:"description,omitempty" maxLength:"500"`
			VncEnabled     bool   `json:"vncEnabled,omitempty"`
			WebviewEnabled bool   `json:"webviewEnabled,omitempty"`
			IsActive       *bool  `json:"isActive,omitempty"`
		}
	}
	type UpdatePortalReqInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		Body     struct {
			Name           *string `json:"name,omitempty" minLength:"1" maxLength:"120"`
			Description    *string `json:"description,omitempty" maxLength:"500"`
			IsActive       *bool   `json:"isActive,omitempty"`
			VncEnabled     *bool   `json:"vncEnabled,omitempty"`
			WebviewEnabled *bool   `json:"webviewEnabled,omitempty"`
		}
	}
	type DeletePortalOutput struct {
		Body struct {
			Warnings []string `json:"warnings,omitempty"`
		}
	}
	type SetPortalEndpointsInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		Body     struct {
			Endpoints []service.PortalEndpointInput `json:"endpoints" required:"true"`
		}
	}
	type InvitePortalMemberInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		Body     struct {
			Email string `json:"email" format:"email" maxLength:"254" required:"true"`
		}
	}
	type InvitePortalMemberOutput struct {
		Body struct {
			Member     service.PortalMemberView `json:"member"`
			CreatedNew bool                     `json:"createdNew"`
			InviteSent bool                     `json:"inviteSent"`
		}
	}
	type PortalMemberUserInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		PortalID uuid.UUID `path:"portalId" format:"uuid"`
		UserID   uuid.UUID `path:"userId" format:"uuid"`
	}

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorListPortals",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/sites/{siteId}/operator/portals",
		Summary:     "List sub-sites under this parent site (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListPortalsOutput, error) {
		list, err := svc.ListSitePortals(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListPortalsOutput{}
		out.Body.Portals = list
		return out, nil
	})

	huma.Register(siteOpGroup, huma.Operation{
		OperationID:   "siteOperatorCreatePortal",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/sites/{siteId}/operator/portals",
		Summary:       "Create a sub-site under this physical site (Site Operator; respects site limits and parent services)",
		Tags:          []string{"Site Operator"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreatePortalReqInput) (*PortalDetailOutput, error) {
		detail, err := svc.CreateSitePortal(ctx, in.SiteID, service.CreatePortalInput{
			Name:           in.Body.Name,
			Description:    in.Body.Description,
			VncEnabled:     in.Body.VncEnabled,
			WebviewEnabled: in.Body.WebviewEnabled,
			IsActive:       in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorGetPortal",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/sites/{siteId}/operator/portals/{portalId}",
		Summary:     "Get full sub-site details, attached VPN endpoints, and members (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalIDInput) (*PortalDetailOutput, error) {
		detail, err := svc.GetSitePortal(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorUpdatePortal",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/sites/{siteId}/operator/portals/{portalId}",
		Summary:     "Update sub-site name, description, active state, or enabled services within parent site bounds (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdatePortalReqInput) (*PortalDetailOutput, error) {
		detail, err := svc.UpdateSitePortal(ctx, in.SiteID, in.PortalID, service.UpdatePortalInput{
			Name:           in.Body.Name,
			Description:    in.Body.Description,
			IsActive:       in.Body.IsActive,
			VncEnabled:     in.Body.VncEnabled,
			WebviewEnabled: in.Body.WebviewEnabled,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorDeletePortal",
		Method:      http.MethodDelete,
		Path:        "/api/v1/iam/sites/{siteId}/operator/portals/{portalId}",
		Summary:     "Delete a sub-site, revoke its scoped tunnel token, and clean up downstream resources (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalIDInput) (*DeletePortalOutput, error) {
		warnings, err := svc.DeleteSitePortal(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &DeletePortalOutput{}
		out.Body.Warnings = warnings
		return out, nil
	})

	huma.Register(siteOpGroup, huma.Operation{
		OperationID: "siteOperatorSetPortalEndpoints",
		Method:      http.MethodPut,
		Path:        "/api/v1/iam/sites/{siteId}/operator/portals/{portalId}/endpoints",
		Summary:     "Replace attached VPN endpoints for a sub-site within parent site bounds (Site Operator)",
		Tags:        []string{"Site Operator"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SetPortalEndpointsInput) (*PortalDetailOutput, error) {
		detail, err := svc.SetPortalEndpoints(ctx, in.SiteID, in.PortalID, in.Body.Endpoints)
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	// Platform Admin endpoints (/api/v1/iam/admin/*)
	platformGroup := huma.NewGroup(humaAPI)
	platformGroup.UseMiddleware(humaAuthMiddleware(humaAPI, verifier, svc), humaPlatformAdminMiddleware(humaAPI, svc))

	// Sub-Site (Portal) lifecycle & VPN endpoint attachment (Platform Admin only)
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListAllPortals",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/portals",
		Summary:     "List all sub-sites across all parent sites (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*ListPortalsOutput, error) {
		list, err := svc.ListAllPortals(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListPortalsOutput{}
		out.Body.Portals = list
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListSitePortals",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites/{siteId}/portals",
		Summary:     "List sub-sites attached to a physical site (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListPortalsOutput, error) {
		list, err := svc.ListSitePortals(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListPortalsOutput{}
		out.Body.Portals = list
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminCreateSitePortal",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/sites/{siteId}/portals",
		Summary:       "Create a sub-site under a physical site (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreatePortalReqInput) (*PortalDetailOutput, error) {
		detail, err := svc.CreateSitePortal(ctx, in.SiteID, service.CreatePortalInput{
			Name:           in.Body.Name,
			Description:    in.Body.Description,
			VncEnabled:     in.Body.VncEnabled,
			WebviewEnabled: in.Body.WebviewEnabled,
			IsActive:       in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminGetSitePortal",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites/{siteId}/portals/{portalId}",
		Summary:     "Get full sub-site details, attached VPN endpoints, and members (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalIDInput) (*PortalDetailOutput, error) {
		detail, err := svc.GetSitePortal(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminUpdateSitePortal",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/admin/sites/{siteId}/portals/{portalId}",
		Summary:     "Update sub-site name, active state, or enabled modules (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdatePortalReqInput) (*PortalDetailOutput, error) {
		detail, err := svc.UpdateSitePortal(ctx, in.SiteID, in.PortalID, service.UpdatePortalInput{
			Name:           in.Body.Name,
			Description:    in.Body.Description,
			IsActive:       in.Body.IsActive,
			VncEnabled:     in.Body.VncEnabled,
			WebviewEnabled: in.Body.WebviewEnabled,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminDeleteSitePortal",
		Method:      http.MethodDelete,
		Path:        "/api/v1/iam/admin/sites/{siteId}/portals/{portalId}",
		Summary:     "Delete a sub-site, revoke its WireRelay token, and clean up downstream resources (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalIDInput) (*DeletePortalOutput, error) {
		warnings, err := svc.DeleteSitePortal(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &DeletePortalOutput{}
		out.Body.Warnings = warnings
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminSetSitePortalEndpoints",
		Method:      http.MethodPut,
		Path:        "/api/v1/iam/admin/sites/{siteId}/portals/{portalId}/endpoints",
		Summary:     "Replace attached VPN endpoints for a sub-site and push updated IP allowlist live to WireRelay (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SetPortalEndpointsInput) (*PortalDetailOutput, error) {
		detail, err := svc.SetPortalEndpoints(ctx, in.SiteID, in.PortalID, in.Body.Endpoints)
		if err != nil {
			return nil, mapError(err)
		}
		return &PortalDetailOutput{Body: *detail}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminInviteSitePortalMember",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/sites/{siteId}/portals/{portalId}/members/invite",
		Summary:       "Add an existing non-admin user or invite a new user to a sub-site (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *InvitePortalMemberInput) (*InvitePortalMemberOutput, error) {
		m, createdNew, inviteSent, err := svc.InvitePortalMember(ctx, in.SiteID, in.PortalID, in.Body.Email)
		if err != nil {
			return nil, mapError(err)
		}
		out := &InvitePortalMemberOutput{}
		out.Body.Member = *m
		out.Body.CreatedNew = createdNew
		out.Body.InviteSent = inviteSent
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminRemoveSitePortalMember",
		Method:        http.MethodDelete,
		Path:          "/api/v1/iam/admin/sites/{siteId}/portals/{portalId}/members/{userId}",
		Summary:       "Remove a member from a sub-site (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *PortalMemberUserInput) (*struct{}, error) {
		if err := svc.RemovePortalMember(ctx, in.SiteID, in.PortalID, in.UserID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminResendSitePortalMemberInvite",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/sites/{siteId}/portals/{portalId}/members/{userId}/resend-invite",
		Summary:     "Resend invitation email for an invited sub-site member (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *PortalMemberUserInput) (*ResendInviteOutput, error) {
		sent, err := svc.ResendPortalMemberInvite(ctx, in.SiteID, in.PortalID, in.UserID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ResendInviteOutput{}
		out.Body.InviteSent = sent
		return out, nil
	})

	type ListUsersOutput struct {
		Body struct {
			Users []AdminUserDTO `json:"users"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListUsers",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/users",
		Summary:     "List all platform users and their assigned sites/roles (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*ListUsersOutput, error) {
		users, err := svc.ListUsersWithMemberships(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListUsersOutput{}
		out.Body.Users = make([]AdminUserDTO, len(users))
		for i, u := range users {
			out.Body.Users[i] = toAdminUserDTO(u.User, u.Memberships)
		}
		return out, nil
	})

	type CreateUserMembershipInput struct {
		SiteID uuid.UUID `json:"siteId" format:"uuid" required:"true"`
		Role   string    `json:"role" enum:"SITE_OPERATOR,SITE_MEMBER" required:"true"`
	}
	type CreateUserInput struct {
		Body struct {
			Email           string                      `json:"email" format:"email" maxLength:"254" required:"true"`
			IsPlatformAdmin bool                        `json:"isPlatformAdmin,omitempty"`
			Memberships     []CreateUserMembershipInput `json:"memberships,omitempty" maxItems:"100"`
		}
	}
	type CreateUserOutput struct {
		Body struct {
			User       AdminUserDTO `json:"user"`
			InviteSent bool         `json:"inviteSent"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminCreateUser",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/users",
		Summary:       "Create a user with optional initial site roles and dispatch an email invite (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateUserInput) (*CreateUserOutput, error) {
		mems := make([]service.InitialMembership, len(in.Body.Memberships))
		for i, m := range in.Body.Memberships {
			mems[i] = service.InitialMembership{SiteID: m.SiteID, Role: m.Role}
		}
		u, sent, err := svc.CreateInvitedUser(ctx, in.Body.Email, in.Body.IsPlatformAdmin, mems)
		if err != nil {
			return nil, mapError(err)
		}
		assigned, err := svc.GetUserMemberships(ctx, u.ID, u.IsPlatformAdmin)
		if err != nil {
			return nil, mapError(err)
		}
		out := &CreateUserOutput{}
		out.Body.User = toAdminUserDTO(*u, assigned)
		out.Body.InviteSent = sent
		return out, nil
	})

	type UserIDInput struct {
		UserID uuid.UUID `path:"userId" format:"uuid"`
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminResendInvite",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/users/{userId}/resend-invite",
		Summary:     "Resend invitation email for an invited user (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UserIDInput) (*ResendInviteOutput, error) {
		sent, err := svc.ResendInvite(ctx, in.UserID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ResendInviteOutput{}
		out.Body.InviteSent = sent
		return out, nil
	})

	type UpdateUserInput struct {
		UserID uuid.UUID `path:"userId" format:"uuid"`
		Body   struct {
			Status          *string `json:"status,omitempty" enum:"ACTIVE,DISABLED"`
			IsPlatformAdmin *bool   `json:"isPlatformAdmin,omitempty"`
		}
	}
	type AdminUserOutput struct {
		Body AdminUserDTO
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminUpdateUser",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/admin/users/{userId}",
		Summary:     "Update user active status or platform admin role (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateUserInput) (*AdminUserOutput, error) {
		u, err := svc.UpdateUser(ctx, in.UserID, in.Body.Status, in.Body.IsPlatformAdmin)
		if err != nil {
			return nil, mapError(err)
		}
		assigned, err := svc.GetUserMemberships(ctx, u.ID, u.IsPlatformAdmin)
		if err != nil {
			return nil, mapError(err)
		}
		return &AdminUserOutput{Body: toAdminUserDTO(*u, assigned)}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminDeleteUser",
		Method:        http.MethodDelete,
		Path:          "/api/v1/iam/admin/users/{userId}",
		Summary:       "Delete a user (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *UserIDInput) (*struct{}, error) {
		callerID, _ := auth.UserIDFromContext(ctx)
		if callerID == in.UserID {
			return nil, huma.Error403Forbidden("platform administrators cannot delete their own profile")
		}
		if err := svc.DeleteUser(ctx, in.UserID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListSites",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites",
		Summary:     "List all sites with WireGuard metadata (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*ListSitesOutput, error) {
		uid, _ := auth.UserIDFromContext(ctx)
		items, err := svc.ListAccessibleSites(ctx, uid, true)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListSitesOutput{}
		out.Body.Sites = make([]SiteDTO, 0, len(items))
		for _, item := range items {
			if item.ScopeType != "SITE" {
				continue
			}
			out.Body.Sites = append(out.Body.Sites, toSiteDTO(item.Site, models.RoleSiteOperator, true))
		}
		return out, nil
	})

	type SiteWithWarningsOutput struct {
		Body struct {
			Site     SiteDTO  `json:"site"`
			Warnings []string `json:"warnings,omitempty"`
		}
	}
	type CreateSiteReq struct {
		Body struct {
			Name               string                     `json:"name" minLength:"2" maxLength:"100" required:"true"`
			Slug               string                     `json:"slug,omitempty" maxLength:"80"`
			VPNMode            string                     `json:"vpnMode,omitempty" enum:"EXTERNAL,MANAGED"`
			VPNNodeID          *uuid.UUID                 `json:"vpnNodeId,omitempty" format:"uuid"`
			TunnelNodeID       *uuid.UUID                 `json:"tunnelNodeId,omitempty" format:"uuid"`
			VPNSubnetCIDR      string                     `json:"vpnSubnetCidr,omitempty" maxLength:"32"`
			VPNListenPort      int                        `json:"vpnListenPort,omitempty"`
			VPNMTU             int                        `json:"vpnMtu,omitempty"`
			WireguardConf      string                     `json:"wireguardConf,omitempty"`
			OverrideAllowedIPs []string                   `json:"overrideAllowedIPs,omitempty"`
			VncEnabled         bool                       `json:"vncEnabled,omitempty"`
			WebviewEnabled     bool                       `json:"webviewEnabled,omitempty"`
			Activate           bool                       `json:"activate,omitempty"`
			Limits             *internalclient.SiteLimits `json:"limits,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminCreateSite",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/sites",
		Summary:       "Onboard a new site (Managed VPN Server or External WireGuard client config) (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateSiteReq) (*SiteWithWarningsOutput, error) {
		var limits internalclient.SiteLimits
		if in.Body.Limits != nil {
			limits = *in.Body.Limits
		}
		site, warnings, err := svc.CreateSite(ctx, service.CreateSiteInput{
			Name:               in.Body.Name,
			Slug:               in.Body.Slug,
			VPNMode:            in.Body.VPNMode,
			VPNNodeID:          in.Body.VPNNodeID,
			TunnelNodeID:       in.Body.TunnelNodeID,
			VPNSubnetCIDR:      in.Body.VPNSubnetCIDR,
			VPNListenPort:      in.Body.VPNListenPort,
			VPNMTU:             in.Body.VPNMTU,
			WireguardConf:      in.Body.WireguardConf,
			OverrideAllowedIPs: in.Body.OverrideAllowedIPs,
			VncEnabled:         in.Body.VncEnabled,
			WebviewEnabled:     in.Body.WebviewEnabled,
			Activate:           in.Body.Activate,
			Limits:             limits,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &SiteWithWarningsOutput{}
		out.Body.Site = toSiteDTO(*site, models.RoleSiteOperator, true)
		out.Body.Warnings = warnings
		return out, nil
	})

	type AdminUpdateSiteInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name           *string                    `json:"name,omitempty" minLength:"2" maxLength:"100"`
			VncEnabled     *bool                      `json:"vncEnabled,omitempty"`
			WebviewEnabled *bool                      `json:"webviewEnabled,omitempty"`
			Limits         *internalclient.SiteLimits `json:"limits,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminUpdateSite",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/admin/sites/{siteId}",
		Summary:     "Update site name, enabled features (WebView / WebVNC), and resource limits (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *AdminUpdateSiteInput) (*SiteOutput, error) {
		site, err := svc.UpdateSiteSettings(ctx, in.SiteID, in.Body.Name, in.Body.VncEnabled, in.Body.WebviewEnabled, in.Body.Limits)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteOutput{Body: toSiteDTO(*site, models.RoleSiteOperator, true)}, nil
	})

	type AdminUploadConfInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			WireguardConf      string   `json:"wireguardConf" minLength:"20" required:"true"`
			OverrideAllowedIPs []string `json:"overrideAllowedIPs,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminUploadSiteConf",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/sites/{siteId}/conf",
		Summary:     "Validate, narrow, encrypt, and rotate a site's WireGuard client config (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *AdminUploadConfInput) (*SiteWithWarningsOutput, error) {
		site, warnings, err := svc.UpdateSiteConf(ctx, in.SiteID, in.Body.WireguardConf, in.Body.OverrideAllowedIPs)
		if err != nil {
			return nil, mapError(err)
		}
		out := &SiteWithWarningsOutput{}
		out.Body.Site = toSiteDTO(*site, models.RoleSiteOperator, true)
		out.Body.Warnings = warnings
		return out, nil
	})

	// The site fields stay at the top level (unchanged shape for existing clients); warnings sit beside them.
	type SiteStateOutput struct {
		Body struct {
			SiteDTO
			Warnings []string `json:"warnings,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminActivateSite",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/sites/{siteId}/activate",
		Summary:     "Activate a site and ensure its WireRelay runner is running (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteStateOutput, error) {
		site, warnings, err := svc.SetSiteActive(ctx, in.SiteID, true)
		if err != nil {
			return nil, mapError(err)
		}
		out := &SiteStateOutput{}
		out.Body.SiteDTO = toSiteDTO(*site, models.RoleSiteOperator, true)
		out.Body.Warnings = warnings
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminDeactivateSite",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/sites/{siteId}/deactivate",
		Summary:     "Deactivate a site and stop its runner container (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteStateOutput, error) {
		site, warnings, err := svc.SetSiteActive(ctx, in.SiteID, false)
		if err != nil {
			return nil, mapError(err)
		}
		out := &SiteStateOutput{}
		out.Body.SiteDTO = toSiteDTO(*site, models.RoleSiteOperator, true)
		out.Body.Warnings = warnings
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminDeleteSite",
		Method:        http.MethodDelete,
		Path:          "/api/v1/iam/admin/sites/{siteId}",
		Summary:       "Delete a site, remove its runner, and purge downstream data (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SiteIDInput) (*struct{}, error) {
		if err := svc.DeleteSite(ctx, in.SiteID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListSiteMembers",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites/{siteId}/members",
		Summary:     "List all members assigned to a site (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListMembersOutput, error) {
		members, err := svc.ListSiteMembers(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListMembersOutput{}
		out.Body.Members = toSiteMemberDTOs(members)
		return out, nil
	})

	type UpsertMemberInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		UserID uuid.UUID `path:"userId" format:"uuid"`
		Body   struct {
			Role string `json:"role" enum:"SITE_OPERATOR,SITE_MEMBER" required:"true"`
		}
	}
	type MemberOutput struct {
		Body struct {
			SiteID uuid.UUID `json:"siteId"`
			UserID uuid.UUID `json:"userId"`
			Role   string    `json:"role"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminUpsertSiteMember",
		Method:      http.MethodPut,
		Path:        "/api/v1/iam/admin/sites/{siteId}/members/{userId}",
		Summary:     "Assign or update a user's site role (SITE_OPERATOR | SITE_MEMBER) (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpsertMemberInput) (*MemberOutput, error) {
		sm, err := svc.UpsertSiteMember(ctx, in.SiteID, in.UserID, in.Body.Role)
		if err != nil {
			return nil, mapError(err)
		}
		out := &MemberOutput{}
		out.Body.SiteID = sm.SiteID
		out.Body.UserID = sm.UserID
		out.Body.Role = sm.Role
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminRemoveSiteMember",
		Method:        http.MethodDelete,
		Path:          "/api/v1/iam/admin/sites/{siteId}/members/{userId}",
		Summary:       "Remove any user's site membership (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SiteMemberUserInput) (*struct{}, error) {
		if err := svc.RemoveSiteMember(ctx, in.SiteID, in.UserID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type ListRunnersOutput struct {
		Body struct {
			Runners []internalclient.RunnerRecord `json:"runners"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListRunners",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/runners",
		Summary:     "Inspect all runner containers and handshake metrics (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*ListRunnersOutput, error) {
		runners, err := svc.ListRunners(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListRunnersOutput{}
		out.Body.Runners = runners
		return out, nil
	})

	type RunnerDetailOutput struct {
		Body struct {
			Runner internalclient.RunnerRecord `json:"runner"`
			Site   *SiteDTO                    `json:"site,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminGetRunner",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/runners/{siteId}",
		Summary:     "Inspect a single site's WireRelay tunnel runner and live traffic stats (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*RunnerDetailOutput, error) {
		rec, err := svc.GetRunner(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &RunnerDetailOutput{}
		out.Body.Runner = *rec
		if site, sErr := svc.GetSiteByID(ctx, in.SiteID); sErr == nil && site != nil {
			dto := toSiteDTO(*site, models.RoleSiteOperator, true)
			out.Body.Site = &dto
		}
		return out, nil
	})

	type SiteRuntimeMetricsOutput struct {
		Body struct {
			Site              SiteDTO                        `json:"site"`
			Webview           *valkey.WebviewRuntime         `json:"webview,omitempty"`
			Cache             service.SiteCacheMetrics       `json:"cache"`
			TSDB              *service.SiteTSDBMetrics       `json:"tsdb,omitempty"`
			VncActiveSessions []service.ActiveVncSessionView `json:"vncActiveSessions"`
			PendingAlarms     []valkey.AlarmPendingRecord    `json:"pendingAlarms"`
			CollectedAt       time.Time                      `json:"collectedAt"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminGetSiteMetrics",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites/{siteId}/metrics",
		Summary:     "Inspect application-level Valkey runtime metrics and TimescaleDB usage for a site (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteRuntimeMetricsOutput, error) {
		m, err := svc.GetSiteRuntimeMetrics(ctx, in.SiteID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &SiteRuntimeMetricsOutput{}
		out.Body.Site = toSiteDTO(m.Site, models.RoleSiteOperator, false)
		out.Body.Webview = m.Webview
		out.Body.Cache = m.Cache
		out.Body.TSDB = m.TSDB
		out.Body.VncActiveSessions = m.VncActiveSessions
		out.Body.PendingAlarms = m.PendingAlarms
		out.Body.CollectedAt = m.CollectedAt
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminRestartRunner",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/runners/{siteId}/restart",
		Summary:       "Drain and restart a site's runner container (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SiteIDInput) (*struct{}, error) {
		if err := svc.RestartRunner(ctx, in.SiteID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	// Managed VPN nodes, MikroTik templates, and per-site VPN peer management (Platform Admin)
	type ListVPNServersOutput struct {
		Body struct {
			Servers []service.SiteVPNServerView `json:"servers"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListVPNServers",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/vpn-servers",
		Summary:     "List all managed per-site WireGuard VPN servers with live peer counts and traffic (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*ListVPNServersOutput, error) {
		servers, err := svc.ListSiteVPNServers(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListVPNServersOutput{}
		out.Body.Servers = servers
		return out, nil
	})

	type ListVPNNodesOutput struct {
		Body struct {
			Nodes []service.VPNNodeView `json:"nodes"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListVPNNodes",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/vpn-nodes",
		Summary:     "List registered orchestrator nodes (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*ListVPNNodesOutput, error) {
		nodes, err := svc.ListVPNNodes(ctx)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListVPNNodesOutput{}
		out.Body.Nodes = nodes
		return out, nil
	})

	type UpdateVPNNodeReq struct {
		NodeID uuid.UUID `path:"nodeId" format:"uuid"`
		Body   struct {
			IsActive *bool `json:"isActive,omitempty"`
		}
	}
	type VPNNodeOutput struct {
		Body service.VPNNodeView
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminUpdateVPNNode",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/admin/vpn-nodes/{nodeId}",
		Summary:     "Freeze or unfreeze new site placements on an orchestrator node (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateVPNNodeReq) (*VPNNodeOutput, error) {
		node, err := svc.UpdateVPNNode(ctx, in.NodeID, service.UpdateVPNNodeInput{
			IsActive: in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &VPNNodeOutput{Body: *node}, nil
	})

	type VPNNodeIDInput struct {
		NodeID uuid.UUID `path:"nodeId" format:"uuid"`
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminDeleteVPNNode",
		Method:        http.MethodDelete,
		Path:          "/api/v1/iam/admin/vpn-nodes/{nodeId}",
		Summary:       "Remove an offline, unused orchestrator node (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *VPNNodeIDInput) (*struct{}, error) {
		if err := svc.DeleteVPNNode(ctx, in.NodeID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type ListMikrotikTemplatesOutput struct {
		Body struct {
			Templates []wireguard.MikrotikTemplateSummary `json:"templates"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminListMikrotikTemplates",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/mikrotik-templates",
		Summary:     "List available hardcoded MikroTik base configuration templates (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(_ context.Context, _ *struct{}) (*ListMikrotikTemplatesOutput, error) {
		out := &ListMikrotikTemplatesOutput{}
		out.Body.Templates = wireguard.ListMikrotikTemplates()
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminGetSiteVPN",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn",
		Summary:     "Get managed VPN server status and all peers including hidden system clients (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteVPNDetailsOutput, error) {
		details, err := svc.GetSiteVPNDetails(ctx, in.SiteID, true)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteVPNDetailsOutput{Body: *details}, nil
	})

	type SetVPNActiveInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Active bool `json:"active"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminSetSiteVPNActive",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/active",
		Summary:     "Start or stop a site's managed VPN server independently of its WebView/VNC runner (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SetVPNActiveInput) (*SiteVPNDetailsOutput, error) {
		details, err := svc.SetSiteVPNActive(ctx, in.SiteID, in.Body.Active)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteVPNDetailsOutput{Body: *details}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminRestartSiteVPN",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/sites/{siteId}/vpn/restart",
		Summary:       "Restart a site's managed VPN server container on its assigned node (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *SiteIDInput) (*struct{}, error) {
		if err := svc.RestartSiteVPN(ctx, in.SiteID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type CreateVPNPeerReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name              string                          `json:"name" minLength:"2" maxLength:"100" required:"true"`
			PeerType          string                          `json:"peerType" enum:"USER,MANAGEMENT,SITE" required:"true"`
			AssignedIP        string                          `json:"assignedIp,omitempty" maxLength:"32"`
			ConfigFormat      string                          `json:"configFormat,omitempty" enum:"MIKROTIK,WIREGUARD"`
			DeviceTemplateKey string                          `json:"deviceTemplateKey,omitempty" maxLength:"80"`
			AdminPassword     string                          `json:"adminPassword,omitempty" maxLength:"128"`
			DeviceSettings    *wireguard.MikrotikSettings     `json:"deviceSettings,omitempty"`
			ExtraInterfaces   []service.ExtraWGInterfaceInput `json:"extraInterfaces,omitempty" maxItems:"9"`
			Notes             string                          `json:"notes,omitempty" maxLength:"500"`
		}
	}
	type CreateVPNPeerOutput struct {
		Body struct {
			Peer       service.VPNPeerView            `json:"peer"`
			ExtraPeers []service.VPNPeerView          `json:"extraPeers,omitempty"`
			Config     *service.VPNPeerConfigDownload `json:"config,omitempty"`
			Warnings   []string                       `json:"warnings,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminCreateVPNPeer",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/sites/{siteId}/vpn/peers",
		Summary:       "Create a USER, MANAGEMENT, or SITE endpoint (MikroTik router or standard WireGuard) and push live to site-vpn (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *CreateVPNPeerReq) (*CreateVPNPeerOutput, error) {
		var devSettings wireguard.MikrotikSettings
		if in.Body.DeviceSettings != nil {
			devSettings = *in.Body.DeviceSettings
		}
		peer, extraPeers, dl, warnings, err := svc.CreateVPNPeer(ctx, in.SiteID, service.CreateVPNPeerInput{
			Name:              in.Body.Name,
			PeerType:          in.Body.PeerType,
			AssignedIP:        in.Body.AssignedIP,
			ConfigFormat:      in.Body.ConfigFormat,
			DeviceTemplateKey: in.Body.DeviceTemplateKey,
			AdminPassword:     in.Body.AdminPassword,
			DeviceSettings:    devSettings,
			ExtraInterfaces:   in.Body.ExtraInterfaces,
			Notes:             in.Body.Notes,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &CreateVPNPeerOutput{}
		out.Body.Peer = *peer
		out.Body.ExtraPeers = extraPeers
		out.Body.Config = dl
		out.Body.Warnings = warnings
		return out, nil
	})

	type AddRouterWGInterfaceReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		PeerID uuid.UUID `path:"peerId" format:"uuid"`
		Body   struct {
			Name       string `json:"name,omitempty" maxLength:"100"`
			AssignedIP string `json:"assignedIp,omitempty" maxLength:"32"`
			Notes      string `json:"notes,omitempty" maxLength:"500"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminAddRouterWGInterface",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/interfaces",
		Summary:       "Add an extra incremental WireGuard interface (wg2, wg3, ...) to an existing MikroTik router endpoint (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *AddRouterWGInterfaceReq) (*CreateVPNPeerOutput, error) {
		peer, dl, warnings, err := svc.AddRouterWireguardInterface(ctx, in.SiteID, in.PeerID, service.AddRouterWGInterfaceInput{
			Name:       in.Body.Name,
			AssignedIP: in.Body.AssignedIP,
			Notes:      in.Body.Notes,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &CreateVPNPeerOutput{}
		out.Body.Peer = *peer
		out.Body.Config = dl
		out.Body.Warnings = warnings
		return out, nil
	})

	type UpdateVPNPeerReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		PeerID uuid.UUID `path:"peerId" format:"uuid"`
		Body   struct {
			Name              *string                     `json:"name,omitempty" minLength:"2" maxLength:"100"`
			IsEnabled         *bool                       `json:"isEnabled,omitempty"`
			Notes             *string                     `json:"notes,omitempty" maxLength:"500"`
			ConfigFormat      *string                     `json:"configFormat,omitempty" enum:"MIKROTIK,WIREGUARD"`
			DeviceTemplateKey *string                     `json:"deviceTemplateKey,omitempty" maxLength:"80"`
			AdminPassword     *string                     `json:"adminPassword,omitempty" maxLength:"128"`
			DeviceSettings    *wireguard.MikrotikSettings `json:"deviceSettings,omitempty"`
		}
	}
	type UpdateVPNPeerOutput struct {
		Body struct {
			Peer     service.VPNPeerView `json:"peer"`
			Warnings []string            `json:"warnings,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminUpdateVPNPeer",
		Method:      http.MethodPatch,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}",
		Summary:     "Update a VPN peer's metadata, enabled status (live kick/restore), or device settings (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateVPNPeerReq) (*UpdateVPNPeerOutput, error) {
		peer, warnings, err := svc.UpdateVPNPeer(ctx, in.SiteID, in.PeerID, service.UpdateVPNPeerInput{
			Name:              in.Body.Name,
			IsEnabled:         in.Body.IsEnabled,
			Notes:             in.Body.Notes,
			ConfigFormat:      in.Body.ConfigFormat,
			DeviceTemplateKey: in.Body.DeviceTemplateKey,
			AdminPassword:     in.Body.AdminPassword,
			DeviceSettings:    in.Body.DeviceSettings,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &UpdateVPNPeerOutput{}
		out.Body.Peer = *peer
		out.Body.Warnings = warnings
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminRotateVPNPeerKeys",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/rotate-keys",
		Summary:     "Atomically rotate WireGuard keys and PSK for a peer (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteVPNPeerIDInput) (*CreateVPNPeerOutput, error) {
		peer, dl, warnings, err := svc.RotateVPNPeerKeys(ctx, in.SiteID, in.PeerID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &CreateVPNPeerOutput{}
		out.Body.Peer = *peer
		out.Body.Config = dl
		out.Body.Warnings = warnings
		return out, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminDownloadVPNPeerConfig",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/config",
		Summary:     "Reproduce and download .conf or MikroTik .rsc configuration for any downloadable peer (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteVPNPeerIDInput) (*VPNPeerConfigOutput, error) {
		dl, err := svc.RenderVPNPeerConfig(ctx, in.SiteID, in.PeerID, true)
		if err != nil {
			return nil, mapError(err)
		}
		return &VPNPeerConfigOutput{Body: *dl}, nil
	})

	// MikroTik router management over the site VPN (RouterOS REST via site tunnel)
	type RouterInfoOutput struct {
		Body service.RouterInfoView
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminGetRouterInfo",
		Method:      http.MethodGet,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router",
		Summary:     "Read RouterOS version, hardware and update state from a MikroTik router endpoint over the site VPN (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteVPNPeerIDInput) (*RouterInfoOutput, error) {
		info, err := svc.GetRouterInfo(ctx, in.SiteID, in.PeerID)
		if err != nil {
			return nil, mapError(err)
		}
		return &RouterInfoOutput{Body: *info}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminCheckRouterUpdates",
		Method:      http.MethodPost,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router/check-updates",
		Summary:     "Ask a MikroTik router to check for a newer RouterOS version and return its state (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteVPNPeerIDInput) (*RouterInfoOutput, error) {
		info, err := svc.CheckRouterUpdates(ctx, in.SiteID, in.PeerID)
		if err != nil {
			return nil, mapError(err)
		}
		return &RouterInfoOutput{Body: *info}, nil
	})

	type RouterUpdateChannelInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		PeerID uuid.UUID `path:"peerId" format:"uuid"`
		Body   struct {
			Channel string `json:"channel" enum:"long-term,stable" doc:"RouterOS release channel"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminSetRouterUpdateChannel",
		Method:      http.MethodPut,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router/update-channel",
		Summary:     "Change a MikroTik router's RouterOS release channel and check it for a newer version (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *RouterUpdateChannelInput) (*RouterInfoOutput, error) {
		actorID, _ := auth.UserIDFromContext(ctx)
		info, err := svc.SetRouterUpdateChannel(ctx, in.SiteID, in.PeerID, actorID, in.Body.Channel)
		if err != nil {
			return nil, mapError(err)
		}
		return &RouterInfoOutput{Body: *info}, nil
	})

	huma.Register(platformGroup, huma.Operation{
		OperationID:   "adminInstallRouterUpdate",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}/router/install-update",
		Summary:       "Start the RouterOS package update on a MikroTik router; it downloads from MikroTik and reboots (Platform Admin)",
		Tags:          []string{"Platform Admin"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusAccepted,
	}, func(ctx context.Context, in *SiteVPNPeerIDInput) (*struct{}, error) {
		actorID, _ := auth.UserIDFromContext(ctx)
		if err := svc.InstallRouterUpdate(ctx, in.SiteID, in.PeerID, actorID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type DeleteVPNPeerOutput struct {
		Body struct {
			Warnings []string `json:"warnings,omitempty"`
		}
	}
	huma.Register(platformGroup, huma.Operation{
		OperationID: "adminDeleteVPNPeer",
		Method:      http.MethodDelete,
		Path:        "/api/v1/iam/admin/sites/{siteId}/vpn/peers/{peerId}",
		Summary:     "Delete a non-system VPN peer and live-remove it from site-vpn (Platform Admin)",
		Tags:        []string{"Platform Admin"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteVPNPeerIDInput) (*DeleteVPNPeerOutput, error) {
		warnings, err := svc.DeleteVPNPeer(ctx, in.SiteID, in.PeerID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &DeleteVPNPeerOutput{}
		out.Body.Warnings = warnings
		return out, nil
	})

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
