package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/services/core-iam/internal/models"
	"wiredeck/services/core-iam/internal/service"
)

// registerSiteOperatorRoutes adds site settings, members and VPN peers as a Site Operator may manage them.
func registerSiteOperatorRoutes(siteOpGroup huma.API, svc *service.IAMService) {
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
}
