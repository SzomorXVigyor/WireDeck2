package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/core-iam/internal/service"
)

// registerAdminVPNRoutes adds managed VPN servers, orchestrator nodes, MikroTik templates and VPN peers (Platform Admin).
func registerAdminVPNRoutes(platformGroup huma.API, svc *service.IAMService) {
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
}

// registerAdminRouterRoutes adds MikroTik router management over the site VPN (RouterOS REST via site tunnel).
func registerAdminRouterRoutes(platformGroup huma.API, svc *service.IAMService) {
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
}
