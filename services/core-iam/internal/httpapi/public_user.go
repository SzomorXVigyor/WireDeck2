package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"wiredeck/pkg/auth"
	"wiredeck/services/core-iam/internal/service"
)

// registerUserRoutes adds the routes of the signed-in user: own profile, password and accessible sites.
func registerUserRoutes(userGroup huma.API, svc *service.IAMService, opts PublicRouterOptions) {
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
		return &LogoutOutput{SetCookie: opts.clearRefreshCookie()}, nil
	})

	huma.Register(userGroup, huma.Operation{
		OperationID:   "logoutAllDevices",
		Method:        http.MethodPost,
		Path:          "/api/v1/iam/me/logout-all",
		Summary:       "Revoke all active sessions for the current user across every device",
		Tags:          []string{"User"},
		Security:      []map[string][]string{{"BearerAuth": {}}},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, _ *struct{}) (*LogoutOutput, error) {
		uid, ok := auth.UserIDFromContext(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("unauthenticated")
		}
		if err := svc.LogoutAll(ctx, uid); err != nil {
			return nil, mapError(err)
		}
		return &LogoutOutput{SetCookie: opts.clearRefreshCookie()}, nil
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
		return &LogoutOutput{SetCookie: opts.clearRefreshCookie()}, nil
	})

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
}
