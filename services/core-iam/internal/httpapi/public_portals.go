package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/services/core-iam/internal/service"
)

// registerPortalRoutes adds sub-site (portal) management for Site Operators and Platform Admins.
func registerPortalRoutes(siteOpGroup, platformGroup huma.API, svc *service.IAMService) {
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
}
