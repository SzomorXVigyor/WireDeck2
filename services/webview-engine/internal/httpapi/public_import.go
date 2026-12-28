package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/vconf"
)

// registerImportRoutes adds the sub-site import from its parent and the .vconf export and import (Site Operator).
func registerImportRoutes(opGroup huma.API, svc *engine.Service) {
	// Sub-site explicit import from parent (eligible strictly by sub-site attached VPN endpoints)
	type ImportableMappingDTO struct {
		MappingDTO
		DeviceName string `json:"deviceName"`
		DeviceHost string `json:"deviceHost"`
	}
	type ImportableHistoryDTO struct {
		HistoryEntryDTO
		DeviceID     uuid.UUID `json:"deviceId"`
		RegisterName string    `json:"registerName"`
		DeviceName   string    `json:"deviceName"`
		DeviceHost   string    `json:"deviceHost"`
	}
	type ImportableDashboardDTO struct {
		ID                 uuid.UUID   `json:"id"`
		Name               string      `json:"name"`
		PollIntervalMs     int         `json:"pollIntervalMs"`
		WidgetCount        int         `json:"widgetCount"`
		RegisterMappingIDs []uuid.UUID `json:"registerMappingIds"`
	}
	type ListImportableOutput struct {
		Body struct {
			Devices        []DeviceDTO                  `json:"devices"`
			Mappings       []ImportableMappingDTO       `json:"mappings"`
			Dashboards     []ImportableDashboardDTO     `json:"dashboards"`
			HistoryEntries []ImportableHistoryDTO       `json:"historyEntries"`
			AlarmRules     []engine.ImportableAlarmItem `json:"alarmRules"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListImportable",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/importable",
		Summary:     "List parent-site devices, registers, dashboards, history entries, and alarm rules eligible to import into this sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListImportableOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID == nil {
			return nil, huma.Error400BadRequest("importable resources are only available on sub-sites")
		}
		res, err := svc.ListPortalImportableResources(ctx, physSiteID, *portalID, subnets)
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListImportableOutput{}
		out.Body.Devices = make([]DeviceDTO, len(res.Devices))
		for i, d := range res.Devices {
			out.Body.Devices[i] = toDeviceDTO(d)
		}
		out.Body.Mappings = make([]ImportableMappingDTO, len(res.Mappings))
		for i, m := range res.Mappings {
			out.Body.Mappings[i] = ImportableMappingDTO{
				MappingDTO: toMappingDTO(m.RegisterMapping),
				DeviceName: m.DeviceName,
				DeviceHost: m.DeviceHost,
			}
		}
		out.Body.Dashboards = make([]ImportableDashboardDTO, len(res.Dashboards))
		for i, d := range res.Dashboards {
			out.Body.Dashboards[i] = ImportableDashboardDTO{
				ID:                 d.ID,
				Name:               d.Name,
				PollIntervalMs:     d.PollIntervalMs,
				WidgetCount:        d.WidgetCount,
				RegisterMappingIDs: d.RegisterMappingIDs,
			}
		}
		out.Body.HistoryEntries = make([]ImportableHistoryDTO, len(res.HistoryEntries))
		for i, h := range res.HistoryEntries {
			out.Body.HistoryEntries[i] = ImportableHistoryDTO{
				HistoryEntryDTO: toHistoryEntryDTO(h.HistoryEntry),
				DeviceID:        h.DeviceID,
				RegisterName:    h.RegisterName,
				DeviceName:      h.DeviceName,
				DeviceHost:      h.DeviceHost,
			}
		}
		out.Body.AlarmRules = res.AlarmRules
		if out.Body.AlarmRules == nil {
			out.Body.AlarmRules = []engine.ImportableAlarmItem{}
		}
		return out, nil
	})

	type ImportPortalResourcesReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceIDs          []uuid.UUID `json:"deviceIds,omitempty" maxItems:"1000"`
			RegisterMappingIDs []uuid.UUID `json:"registerMappingIds,omitempty" maxItems:"100000"`
			DashboardIDs       []uuid.UUID `json:"dashboardIds,omitempty" maxItems:"500"`
			HistoryEntryIDs    []uuid.UUID `json:"historyEntryIds,omitempty" maxItems:"100000"`
			AlarmRuleIDs       []uuid.UUID `json:"alarmRuleIds,omitempty" maxItems:"1000"`
		}
	}
	type ImportPortalResourcesOutput struct {
		Body engine.PortalImportResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:     "webviewOperatorImportResources",
		MaxBodyBytes:    maxUploadBodyBytes,
		BodyReadTimeout: uploadReadTimeout,
		Method:          http.MethodPost,
		Path:            "/api/v1/webview/sites/{siteId}/operator/import",
		Summary:         "Import selected eligible parent-site devices, registers, dashboards, history entries, or alarm rules into this sub-site as references (Site Operator)",
		Tags:            []string{"Site Operator - WebView"},
		Security:        []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ImportPortalResourcesReq) (*ImportPortalResourcesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID == nil {
			return nil, huma.Error400BadRequest("importing from parent is only available on sub-sites")
		}
		res, err := svc.ImportPortalResources(ctx, physSiteID, *portalID, subnets, engine.PortalImportInput{
			DeviceIDs:          in.Body.DeviceIDs,
			RegisterMappingIDs: in.Body.RegisterMappingIDs,
			DashboardIDs:       in.Body.DashboardIDs,
			HistoryEntryIDs:    in.Body.HistoryEntryIDs,
			AlarmRuleIDs:       in.Body.AlarmRuleIDs,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportPortalResourcesOutput{Body: *res}, nil
	})

	// Physical-site portable .vconf export / preview / import (Site Operator, physical site only)
	type ExportVConfReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceIDs          []uuid.UUID `json:"deviceIds,omitempty" maxItems:"1000"`
			RegisterMappingIDs []uuid.UUID `json:"registerMappingIds,omitempty" maxItems:"100000"`
			DashboardIDs       []uuid.UUID `json:"dashboardIds,omitempty" maxItems:"200"`
			HistoryEntryIDs    []uuid.UUID `json:"historyEntryIds,omitempty" maxItems:"100000"`
			AlarmRuleIDs       []uuid.UUID `json:"alarmRuleIds,omitempty" maxItems:"500"`
		}
	}
	type ExportVConfOutput struct {
		Body engine.ExportVConfResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:     "webviewOperatorExportVConf",
		MaxBodyBytes:    maxUploadBodyBytes,
		BodyReadTimeout: uploadReadTimeout,
		Method:          http.MethodPost,
		Path:            "/api/v1/webview/sites/{siteId}/operator/vconf/export",
		Summary:         "Export selected physical-site WebView resources (with required dependencies) as a portable .vconf document (Site Operator)",
		Tags:            []string{"Site Operator - WebView"},
		Security:        []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ExportVConfReq) (*ExportVConfOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("vconf export is only available on parent physical sites")
		}
		res, err := svc.ExportVConf(ctx, physSiteID, engine.ExportVConfInput{
			DeviceIDs:          in.Body.DeviceIDs,
			RegisterMappingIDs: in.Body.RegisterMappingIDs,
			DashboardIDs:       in.Body.DashboardIDs,
			HistoryEntryIDs:    in.Body.HistoryEntryIDs,
			AlarmRuleIDs:       in.Body.AlarmRuleIDs,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ExportVConfOutput{Body: *res}, nil
	})

	type PreviewVConfReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Content string `json:"content" minLength:"2" maxLength:"5242880"`
		}
	}
	type PreviewVConfOutput struct {
		Body engine.VConfPreviewResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:     "webviewOperatorPreviewVConf",
		MaxBodyBytes:    maxUploadBodyBytes,
		BodyReadTimeout: uploadReadTimeout,
		Method:          http.MethodPost,
		Path:            "/api/v1/webview/sites/{siteId}/operator/vconf/preview",
		Summary:         "Parse a .vconf file and report target-site overlaps and LAN-subnet device compatibility (Site Operator)",
		Tags:            []string{"Site Operator - WebView"},
		Security:        []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *PreviewVConfReq) (*PreviewVConfOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("vconf import is only available on parent physical sites")
		}
		az, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		netCfg := engine.VConfSiteNetwork{LanSubnets: subnets}
		if az != nil {
			netCfg.VPNMode = az.VPNMode
			netCfg.ManagedEndpoints = az.ManagedEndpoints
		}
		res, err := svc.PreviewVConf(ctx, physSiteID, netCfg, []byte(in.Body.Content))
		if err != nil {
			return nil, mapError(err)
		}
		return &PreviewVConfOutput{Body: *res}, nil
	})

	type ImportVConfReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Content              string            `json:"content" minLength:"2" maxLength:"5242880"`
			DeviceNames          []string          `json:"deviceNames,omitempty" maxItems:"1000"`
			RegisterNames        []string          `json:"registerNames,omitempty" maxItems:"100000"`
			DashboardNames       []string          `json:"dashboardNames,omitempty" maxItems:"200"`
			HistoryRegisterNames []string          `json:"historyRegisterNames,omitempty" maxItems:"100000"`
			AlarmNames           []string          `json:"alarmNames,omitempty" maxItems:"500"`
			DeviceHostOverrides  map[string]string `json:"deviceHostOverrides,omitempty"`
			DevicePortOverrides  map[string]int    `json:"devicePortOverrides,omitempty"`
			NameOverrides        map[string]string `json:"nameOverrides,omitempty"`
			OverlapActions       map[string]string `json:"overlapActions,omitempty"`
		}
	}
	type ImportVConfOutput struct {
		Body engine.VConfImportResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:     "webviewOperatorImportVConf",
		MaxBodyBytes:    maxUploadBodyBytes,
		BodyReadTimeout: uploadReadTimeout,
		Method:          http.MethodPost,
		Path:            "/api/v1/webview/sites/{siteId}/operator/vconf/import",
		Summary:         "Import selected resources from a .vconf file into a physical site with IP overrides and per-item Skip/Rename/Overwrite handling (Site Operator)",
		Tags:            []string{"Site Operator - WebView"},
		Security:        []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ImportVConfReq) (*ImportVConfOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("vconf import is only available on parent physical sites")
		}
		if len(in.Body.Content) > vconf.MaxFileBytes {
			return nil, huma.Error422UnprocessableEntity("vconf file exceeds the 5 MiB limit")
		}
		az, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		netCfg := engine.VConfSiteNetwork{LanSubnets: subnets}
		if az != nil {
			netCfg.VPNMode = az.VPNMode
			netCfg.ManagedEndpoints = az.ManagedEndpoints
		}
		res, err := svc.ImportVConf(ctx, physSiteID, netCfg, engine.ImportVConfInput{
			Content:              in.Body.Content,
			DeviceNames:          in.Body.DeviceNames,
			RegisterNames:        in.Body.RegisterNames,
			DashboardNames:       in.Body.DashboardNames,
			HistoryRegisterNames: in.Body.HistoryRegisterNames,
			AlarmNames:           in.Body.AlarmNames,
			DeviceHostOverrides:  in.Body.DeviceHostOverrides,
			DevicePortOverrides:  in.Body.DevicePortOverrides,
			NameOverrides:        in.Body.NameOverrides,
			OverlapActions:       in.Body.OverlapActions,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportVConfOutput{Body: *res}, nil
	})
}

// registerPortalConfigRoutes adds the WebView configuration view of a sub-site (Site Operator).
func registerPortalConfigRoutes(opGroup huma.API, svc *engine.Service, cache *sitecache.Cache) {
	resolvePortalScope := func(ctx context.Context, siteID, portalID uuid.UUID) (*internalclient.SiteAuthzResponse, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		uid, _ := uuid.Parse(claims.Subject)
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
	type PortalAlarmRuleSummaryDTO struct {
		ID                uuid.UUID `json:"id"`
		RegisterMappingID uuid.UUID `json:"registerMappingId"`
		Name              string    `json:"name"`
		Condition         string    `json:"condition"`
		Threshold         float64   `json:"threshold"`
		Severity          string    `json:"severity"`
		IsActive          bool      `json:"isActive"`
	}
	type PortalAvailableResourcesOutput struct {
		Body struct {
			Devices        []DeviceDTO                 `json:"devices"`
			Mappings       []MappingDTO                `json:"mappings"`
			HistoryEntries []HistoryEntryDTO           `json:"historyEntries"`
			AlarmRules     []PortalAlarmRuleSummaryDTO `json:"alarmRules"`
		}
	}
	type PortalConfigOutput struct {
		Body struct {
			Dashboards []DashboardDTO `json:"dashboards"`
		}
	}

	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorPortalAvailableResources",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/available-resources",
		Summary:     "List parent site devices, registers, history entries, and alarm rules matching this sub-site's attached VPN endpoints (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalInput) (*PortalAvailableResourcesOutput, error) {
		paz, err := resolvePortalScope(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, err
		}
		res, err := svc.ListPortalAvailableResources(ctx, in.SiteID, paz.AllowedEndpoints)
		if err != nil {
			return nil, mapError(err)
		}
		out := &PortalAvailableResourcesOutput{}
		out.Body.Devices = make([]DeviceDTO, len(res.Devices))
		for i, d := range res.Devices {
			out.Body.Devices[i] = toDeviceDTO(d)
		}
		out.Body.Mappings = make([]MappingDTO, len(res.Mappings))
		for i, m := range res.Mappings {
			out.Body.Mappings[i] = toMappingDTO(m)
		}
		out.Body.HistoryEntries = make([]HistoryEntryDTO, len(res.HistoryEntries))
		for i, he := range res.HistoryEntries {
			out.Body.HistoryEntries[i] = toHistoryEntryDTO(he)
		}
		out.Body.AlarmRules = make([]PortalAlarmRuleSummaryDTO, len(res.AlarmRules))
		for i, r := range res.AlarmRules {
			out.Body.AlarmRules[i] = PortalAlarmRuleSummaryDTO{
				ID:                r.ID,
				RegisterMappingID: r.RegisterMappingID,
				Name:              r.Name,
				Condition:         r.Condition,
				Threshold:         r.Threshold,
				Severity:          r.Severity,
				IsActive:          r.IsActive,
			}
		}
		return out, nil
	})

	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorPortalConfig",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/portals/{portalId}/config",
		Summary:     "Fetch linked sub-site dashboards (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SitePortalInput) (*PortalConfigOutput, error) {
		paz, err := resolvePortalScope(ctx, in.SiteID, in.PortalID)
		if err != nil {
			return nil, err
		}
		cfg, err := svc.GetPortalWebviewConfig(ctx, in.SiteID, in.PortalID, paz.AllowedEndpoints)
		if err != nil {
			return nil, mapError(err)
		}
		out := &PortalConfigOutput{}
		out.Body.Dashboards = make([]DashboardDTO, len(cfg.Dashboards))
		for i, d := range cfg.Dashboards {
			out.Body.Dashboards[i] = toDashboardDTO(d)
		}
		return out, nil
	})
}
