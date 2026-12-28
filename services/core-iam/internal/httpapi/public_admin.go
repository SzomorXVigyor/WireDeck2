package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/service"
)

// registerAdminUserRoutes adds global user management (Platform Admin).
func registerAdminUserRoutes(platformGroup huma.API, svc *service.IAMService) {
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
}

// registerAdminSiteRoutes adds site provisioning, lifecycle and members (Platform Admin).
func registerAdminSiteRoutes(platformGroup huma.API, svc *service.IAMService) {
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
}

// registerAdminRunnerRoutes adds tunnel runners and per-site runtime metrics (Platform Admin).
func registerAdminRunnerRoutes(platformGroup huma.API, svc *service.IAMService) {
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
}
