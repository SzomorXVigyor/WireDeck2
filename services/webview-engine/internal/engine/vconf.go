package engine

import (
	"context"
	"fmt"
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wdb "wiredeck/pkg/db"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/webview-engine/internal/alarm"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/provider"
	"wiredeck/services/webview-engine/internal/vconf"
)

type ExportVConfInput struct {
	DeviceIDs          []uuid.UUID
	RegisterMappingIDs []uuid.UUID
	DashboardIDs       []uuid.UUID
	HistoryEntryIDs    []uuid.UUID
	AlarmRuleIDs       []uuid.UUID
}

type ExportVConfResult struct {
	Filename string         `json:"filename"`
	Document vconf.Document `json:"document"`
}

type VConfPreviewDevice struct {
	Key           string `json:"key"`
	Name          string `json:"name"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	Protocol      string `json:"protocol"`
	IsActive      bool   `json:"isActive"`
	ExistsOnSite  bool   `json:"existsOnSite"`
	SuggestedName string `json:"suggestedName,omitempty"`
	HostAllowed   bool   `json:"hostAllowed"`
}

type VConfPreviewMapping struct {
	Key                string         `json:"key"`
	Name               string         `json:"name"`
	DeviceName         string         `json:"deviceName"`
	ProtocolAttributes map[string]any `json:"protocolAttributes"`
	IsActive           bool           `json:"isActive"`
	ExistsOnSite       bool           `json:"existsOnSite"`
	SuggestedName      string         `json:"suggestedName,omitempty"`
}

type VConfPreviewDashboard struct {
	Key            string   `json:"key"`
	Name           string   `json:"name"`
	PollIntervalMs int      `json:"pollIntervalMs"`
	WidgetCount    int      `json:"widgetCount"`
	RegisterNames  []string `json:"registerNames"`
	ExistsOnSite   bool     `json:"existsOnSite"`
	SuggestedName  string   `json:"suggestedName,omitempty"`
}

type VConfPreviewHistory struct {
	Key                 string `json:"key"`
	RegisterName        string `json:"registerName"`
	DeviceName          string `json:"deviceName"`
	PollIntervalSeconds int    `json:"pollIntervalSeconds"`
	RetentionDays       int    `json:"retentionDays"`
	IsActive            bool   `json:"isActive"`
	ExistsOnSite        bool   `json:"existsOnSite"`
}

type VConfPreviewAlarm struct {
	Key                 string   `json:"key"`
	Name                string   `json:"name"`
	RegisterName        string   `json:"registerName"`
	DeviceName          string   `json:"deviceName"`
	Condition           string   `json:"condition"`
	Threshold           float64  `json:"threshold"`
	Severity            string   `json:"severity"`
	NotifyEmails        []string `json:"notifyEmails"`
	PollIntervalSeconds int      `json:"pollIntervalSeconds"`
	IsActive            bool     `json:"isActive"`
	ExistsOnSite        bool     `json:"existsOnSite"`
	SuggestedName       string   `json:"suggestedName,omitempty"`
}

// VConfSiteNetwork carries the target physical site's VPN mode and allowed host CIDRs
// (LAN subnets for EXTERNAL VPN sites, or existing enabled SITE/MANAGEMENT /32 peers for MANAGED VPN sites).
type VConfSiteNetwork struct {
	VPNMode          string
	LanSubnets       []string
	ManagedEndpoints []string
}

func (n VConfSiteNetwork) IsManagedVPN() bool {
	return strings.EqualFold(strings.TrimSpace(n.VPNMode), "MANAGED")
}

func (n VConfSiteNetwork) AllowedHostCIDRs() []string {
	if n.IsManagedVPN() {
		return n.ManagedEndpoints
	}
	return n.LanSubnets
}

func (n VConfSiteNetwork) HostValidationError(devName, host string) error {
	if n.IsManagedVPN() {
		return api.ValidationErrorf("device %q: host IP %s does not match an existing enabled VPN endpoint on this site", devName, host)
	}
	return api.ValidationErrorf("device %q: host IP %s is outside this site's allowed LAN subnets", devName, host)
}

type VConfPreviewResult struct {
	SourceSiteName         string                  `json:"sourceSiteName,omitempty"`
	ExportedAt             time.Time               `json:"exportedAt"`
	VPNMode                string                  `json:"vpnMode,omitempty"`
	LanSubnets             []string                `json:"lanSubnets"`
	ManagedEndpoints       []string                `json:"managedEndpoints,omitempty"`
	ExistingDeviceNames    []string                `json:"existingDeviceNames"`
	ExistingMappingNames   []string                `json:"existingMappingNames"`
	ExistingDashboardNames []string                `json:"existingDashboardNames"`
	ExistingAlarmNames     []string                `json:"existingAlarmNames"`
	Devices                []VConfPreviewDevice    `json:"devices"`
	Mappings               []VConfPreviewMapping   `json:"mappings"`
	Dashboards             []VConfPreviewDashboard `json:"dashboards"`
	HistoryEntries         []VConfPreviewHistory   `json:"historyEntries"`
	AlarmRules             []VConfPreviewAlarm     `json:"alarmRules"`
}

type ImportVConfInput struct {
	Content              string
	DeviceNames          []string
	RegisterNames        []string
	DashboardNames       []string
	HistoryRegisterNames []string
	AlarmNames           []string
	DeviceHostOverrides  map[string]string
	DevicePortOverrides  map[string]int
	NameOverrides        map[string]string // overlapKey ("device:X", "mapping:Y", ...) -> custom target name
	OverlapActions       map[string]string // overlapKey ("device:X", "mapping:Y", ...) -> "skip" | "rename" | "overwrite"
}

type VConfImportResult struct {
	Created     int `json:"created"`
	Renamed     int `json:"renamed"`
	Overwritten int `json:"overwritten"`
	Skipped     int `json:"skipped"`
}

func cloneMapShallow(src map[string]any) map[string]any {
	if src == nil {
		return map[string]any{}
	}
	out := make(map[string]any, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// exportWidgetToVConf converts a DB widget into a portable vconf.Widget, replacing registerMappingId UUIDs
// with portable register names without mutating the source widget's maps.
func exportWidgetToVConf(w models.Widget, mapNameByID map[uuid.UUID]string) vconf.Widget {
	out := vconf.Widget{
		Name:       w.Name,
		WidgetType: w.WidgetType,
		SortOrder:  w.SortOrder,
		Style:      cloneMapShallow(w.Style),
		Extra:      cloneMapShallow(w.Extra),
	}
	if w.RegisterMappingID != nil && *w.RegisterMappingID != uuid.Nil {
		if rn, ok := mapNameByID[*w.RegisterMappingID]; ok {
			out.RegisterName = rn
		}
	}
	if rawSeries, ok := w.Extra["series"].([]any); ok {
		exportedSeries := make([]any, 0, len(rawSeries))
		for _, item := range rawSeries {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			rawID, _ := m["registerMappingId"].(string)
			if strings.TrimSpace(rawID) == "" {
				rawID, _ = m["mappingId"].(string)
			}
			parsed, err := uuid.Parse(strings.TrimSpace(rawID))
			if err != nil {
				continue
			}
			rn, ok := mapNameByID[parsed]
			if !ok {
				continue
			}
			cloned := cloneMapShallow(m)
			delete(cloned, "registerMappingId")
			delete(cloned, "mappingId")
			cloned["registerName"] = rn
			exportedSeries = append(exportedSeries, cloned)
		}
		out.Extra["series"] = exportedSeries
	}
	return out
}

// bindVConfWidgetToSite converts a portable vconf.Widget back into a models.Widget bound to target-site mapping UUIDs.
func bindVConfWidgetToSite(w vconf.Widget, dashboardID uuid.UUID, mapIDByName map[string]uuid.UUID, now time.Time) (*models.Widget, error) {
	model := &models.Widget{
		ID:          uuid.New(),
		DashboardID: dashboardID,
		Name:        strings.TrimSpace(w.Name),
		WidgetType:  strings.TrimSpace(w.WidgetType),
		SortOrder:   w.SortOrder,
		Style:       cloneMapShallow(w.Style),
		Extra:       cloneMapShallow(w.Extra),
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if w.RegisterName != "" {
		mid, ok := mapIDByName[w.RegisterName]
		if !ok {
			return nil, api.ValidationErrorf("widget %q references register %q which is not available on target site", w.Name, w.RegisterName)
		}
		model.RegisterMappingID = &mid
	}
	if rawSeries, ok := w.Extra["series"].([]any); ok {
		boundSeries := make([]any, 0, len(rawSeries))
		for _, item := range rawSeries {
			m, ok := item.(map[string]any)
			if !ok {
				continue
			}
			rn, _ := m["registerName"].(string)
			rn = strings.TrimSpace(rn)
			if rn == "" {
				return nil, api.ValidationErrorf("graph widget %q has a series entry missing registerName", w.Name)
			}
			mid, ok := mapIDByName[rn]
			if !ok {
				return nil, api.ValidationErrorf("graph widget %q references register %q which is not available on target site", w.Name, rn)
			}
			cloned := cloneMapShallow(m)
			delete(cloned, "registerName")
			delete(cloned, "mappingId")
			cloned["registerMappingId"] = mid.String()
			boundSeries = append(boundSeries, cloned)
		}
		model.Extra["series"] = boundSeries
	}
	if err := validateWidgetConfig(model); err != nil {
		return nil, err
	}
	return model, nil
}

// ExportVConf exports selected physical-site WebView resources (with automatic upward dependency cascade
// so the exported .vconf is always self-contained) into a portable .vconf document.
func (s *Service) ExportVConf(ctx context.Context, siteID uuid.UUID, in ExportVConfInput) (*ExportVConfResult, error) {
	if len(in.DeviceIDs) == 0 && len(in.RegisterMappingIDs) == 0 && len(in.DashboardIDs) == 0 && len(in.HistoryEntryIDs) == 0 && len(in.AlarmRuleIDs) == 0 {
		return nil, api.NewValidationError("select at least one resource to export")
	}

	devs, err := s.ListDevices(ctx, siteID)
	if err != nil {
		return nil, err
	}
	maps, err := s.ListMappings(ctx, siteID)
	if err != nil {
		return nil, err
	}
	dashes, err := s.ListDashboards(ctx, siteID)
	if err != nil {
		return nil, err
	}
	hists, err := s.ListHistoryEntries(ctx, siteID)
	if err != nil {
		return nil, err
	}
	var rules []models.AlarmRule
	if err := s.db.NewSelect().Model(&rules).Where("site_id = ?", siteID).Order("name ASC").Scan(ctx); err != nil {
		return nil, err
	}

	devByID := make(map[uuid.UUID]models.Device, len(devs))
	for _, d := range devs {
		devByID[d.ID] = d
	}
	mapByID := make(map[uuid.UUID]models.RegisterMapping, len(maps))
	mapNameByID := make(map[uuid.UUID]string, len(maps))
	for _, m := range maps {
		mapByID[m.ID] = m
		mapNameByID[m.ID] = m.Name
	}
	dashByID := make(map[uuid.UUID]models.Dashboard, len(dashes))
	for _, d := range dashes {
		dashByID[d.ID] = d
	}
	histByID := make(map[uuid.UUID]models.HistoryEntry, len(hists))
	for _, h := range hists {
		histByID[h.ID] = h
	}
	ruleByID := make(map[uuid.UUID]models.AlarmRule, len(rules))
	for _, r := range rules {
		ruleByID[r.ID] = r
	}

	selDevs := make(map[uuid.UUID]struct{})
	selMaps := make(map[uuid.UUID]struct{})
	selDashes := make(map[uuid.UUID]struct{})
	selHists := make(map[uuid.UUID]struct{})
	selRules := make(map[uuid.UUID]struct{})

	addMap := func(mid uuid.UUID) {
		if m, ok := mapByID[mid]; ok {
			selMaps[mid] = struct{}{}
			if _, ok := devByID[m.DeviceID]; ok {
				selDevs[m.DeviceID] = struct{}{}
			}
		}
	}

	for _, id := range in.DeviceIDs {
		if _, ok := devByID[id]; ok {
			selDevs[id] = struct{}{}
		}
	}
	for _, id := range in.RegisterMappingIDs {
		addMap(id)
	}
	for _, id := range in.DashboardIDs {
		if d, ok := dashByID[id]; ok {
			selDashes[id] = struct{}{}
			for _, w := range d.Widgets {
				for _, mid := range extractWidgetMappingIDs(w.RegisterMappingID, w.Extra) {
					addMap(mid)
				}
			}
		}
	}
	for _, id := range in.HistoryEntryIDs {
		if h, ok := histByID[id]; ok {
			selHists[id] = struct{}{}
			addMap(h.RegisterMappingID)
		}
	}
	for _, id := range in.AlarmRuleIDs {
		if r, ok := ruleByID[id]; ok {
			selRules[id] = struct{}{}
			addMap(r.RegisterMappingID)
		}
	}

	now := time.Now().UTC()
	siteName := ""
	if s.cache != nil {
		siteName = strings.TrimSpace(s.cache.SiteName(siteID))
	}

	doc := vconf.Document{
		Format:         vconf.FormatIdentifier,
		Version:        vconf.CurrentVersion,
		ExportedAt:     now,
		SourceSiteName: siteName,
		Devices:        make([]vconf.Device, 0, len(selDevs)),
		Mappings:       make([]vconf.Mapping, 0, len(selMaps)),
		Dashboards:     make([]vconf.Dashboard, 0, len(selDashes)),
		HistoryEntries: make([]vconf.HistoryEntry, 0, len(selHists)),
		AlarmRules:     make([]vconf.AlarmRule, 0, len(selRules)),
	}

	for _, d := range devs {
		if _, ok := selDevs[d.ID]; !ok {
			continue
		}
		doc.Devices = append(doc.Devices, vconf.Device{
			Name:     d.Name,
			Host:     d.Host,
			Port:     d.Port,
			Protocol: d.Protocol,
			IsActive: d.IsActive,
		})
	}
	for _, m := range maps {
		if _, ok := selMaps[m.ID]; !ok {
			continue
		}
		dev := devByID[m.DeviceID]
		doc.Mappings = append(doc.Mappings, vconf.Mapping{
			DeviceName:         dev.Name,
			Name:               m.Name,
			ProtocolAttributes: cloneMapShallow(m.ProtocolAttributes),
			IsActive:           m.IsActive,
		})
	}
	existingMaps := make(map[uuid.UUID]struct{}, len(mapByID))
	for id := range mapByID {
		existingMaps[id] = struct{}{}
	}
	for _, d := range dashes {
		if _, ok := selDashes[d.ID]; !ok {
			continue
		}
		d = filterDashboardWidgetsToLinkedMappings(d, existingMaps)
		widgets := make([]vconf.Widget, 0, len(d.Widgets))
		for _, w := range d.Widgets {
			widgets = append(widgets, exportWidgetToVConf(w, mapNameByID))
		}
		doc.Dashboards = append(doc.Dashboards, vconf.Dashboard{
			Name:           d.Name,
			IsDefault:      d.IsDefault,
			SortOrder:      d.SortOrder,
			PollIntervalMs: d.PollIntervalMs,
			Layout:         cloneMapShallow(d.Layout),
			Widgets:        widgets,
		})
	}
	for _, h := range hists {
		if _, ok := selHists[h.ID]; !ok {
			continue
		}
		rn, ok := mapNameByID[h.RegisterMappingID]
		if !ok {
			continue
		}
		doc.HistoryEntries = append(doc.HistoryEntries, vconf.HistoryEntry{
			RegisterName:        rn,
			PollIntervalSeconds: h.PollIntervalSeconds,
			RetentionDays:       h.RetentionDays,
			IsActive:            h.IsActive,
		})
	}
	for _, r := range rules {
		if _, ok := selRules[r.ID]; !ok {
			continue
		}
		rn, ok := mapNameByID[r.RegisterMappingID]
		if !ok {
			continue
		}
		emails := make([]string, len(r.NotifyEmails))
		copy(emails, r.NotifyEmails)
		doc.AlarmRules = append(doc.AlarmRules, vconf.AlarmRule{
			RegisterName:              rn,
			Name:                      r.Name,
			Condition:                 r.Condition,
			Threshold:                 r.Threshold,
			ClearDeadband:             r.ClearDeadband,
			HoldSeconds:               r.HoldSeconds,
			PollIntervalSeconds:       r.PollIntervalSeconds,
			Severity:                  r.Severity,
			NotifyEmails:              emails,
			NotifyOnClear:             r.NotifyOnClear,
			EmailSubjectTemplate:      r.EmailSubjectTemplate,
			EmailBodyTemplate:         r.EmailBodyTemplate,
			ClearEmailSubjectTemplate: r.ClearEmailSubjectTemplate,
			ClearEmailBodyTemplate:    r.ClearEmailBodyTemplate,
			EmailTimezone:             r.EmailTimezone,
			EmailIncludeDetails:       r.EmailIncludeDetails,
			IsActive:                  r.IsActive,
		})
	}

	if len(doc.Devices) == 0 && len(doc.Mappings) == 0 && len(doc.Dashboards) == 0 && len(doc.HistoryEntries) == 0 && len(doc.AlarmRules) == 0 {
		return nil, api.NewValidationError("no matching resources found on this site to export")
	}

	return &ExportVConfResult{
		Filename: vconf.SlugFilename(siteName, now),
		Document: doc,
	}, nil
}

// PreviewVConf parses a .vconf file and annotates every resource with overlap status and device host/endpoint compatibility.
func (s *Service) PreviewVConf(ctx context.Context, siteID uuid.UUID, netCfg VConfSiteNetwork, raw []byte) (*VConfPreviewResult, error) {
	doc, err := vconf.Parse(raw)
	if err != nil {
		return nil, err
	}

	devs, err := s.ListDevices(ctx, siteID)
	if err != nil {
		return nil, err
	}
	maps, err := s.ListMappings(ctx, siteID)
	if err != nil {
		return nil, err
	}
	dashes, err := s.ListDashboards(ctx, siteID)
	if err != nil {
		return nil, err
	}
	hists, err := s.ListHistoryEntries(ctx, siteID)
	if err != nil {
		return nil, err
	}
	var rules []models.AlarmRule
	if err := s.db.NewSelect().Model(&rules).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		return nil, err
	}

	existingDevs := make(map[string]models.Device, len(devs))
	devNameByID := make(map[uuid.UUID]string, len(devs))
	for _, d := range devs {
		existingDevs[d.Name] = d
		devNameByID[d.ID] = d.Name
	}
	existingMaps := make(map[string]models.RegisterMapping, len(maps))
	mapNameByID := make(map[uuid.UUID]string, len(maps))
	for _, m := range maps {
		existingMaps[m.Name] = m
		mapNameByID[m.ID] = m.Name
	}
	existingDashes := make(map[string]struct{}, len(dashes))
	for _, d := range dashes {
		existingDashes[d.Name] = struct{}{}
	}
	existingHistByRegName := make(map[string]struct{}, len(hists))
	for _, h := range hists {
		if rn, ok := mapNameByID[h.RegisterMappingID]; ok {
			existingHistByRegName[rn] = struct{}{}
		}
	}
	existingAlarms := make(map[string]struct{}, len(rules))
	for _, r := range rules {
		existingAlarms[r.Name] = struct{}{}
	}

	docMapDev := make(map[string]string, len(doc.Mappings))
	for _, m := range doc.Mappings {
		docMapDev[m.Name] = m.DeviceName
	}
	resolveRegDeviceName := func(regName string) string {
		if dn, ok := docMapDev[regName]; ok {
			return dn
		}
		if existing, ok := existingMaps[regName]; ok {
			return devNameByID[existing.DeviceID]
		}
		return ""
	}

	subnetsOut := make([]string, len(netCfg.LanSubnets))
	copy(subnetsOut, netCfg.LanSubnets)

	managedIPsOut := make([]string, 0, len(netCfg.ManagedEndpoints))
	for _, cidr := range netCfg.ManagedEndpoints {
		ip := strings.TrimSpace(cidr)
		if idx := strings.IndexByte(ip, '/'); idx >= 0 {
			ip = ip[:idx]
		}
		if ip != "" {
			managedIPsOut = append(managedIPsOut, ip)
		}
	}
	allowedHostCIDRs := netCfg.AllowedHostCIDRs()

	existingDevNamesList := make([]string, 0, len(devs))
	for _, d := range devs {
		existingDevNamesList = append(existingDevNamesList, d.Name)
	}
	existingMapNamesList := make([]string, 0, len(maps))
	for _, m := range maps {
		existingMapNamesList = append(existingMapNamesList, m.Name)
	}
	existingDashNamesList := make([]string, 0, len(dashes))
	for _, d := range dashes {
		existingDashNamesList = append(existingDashNamesList, d.Name)
	}
	existingAlarmNamesList := make([]string, 0, len(rules))
	for _, r := range rules {
		existingAlarmNamesList = append(existingAlarmNamesList, r.Name)
	}

	out := &VConfPreviewResult{
		SourceSiteName:         doc.SourceSiteName,
		ExportedAt:             doc.ExportedAt,
		VPNMode:                strings.TrimSpace(netCfg.VPNMode),
		LanSubnets:             subnetsOut,
		ManagedEndpoints:       managedIPsOut,
		ExistingDeviceNames:    existingDevNamesList,
		ExistingMappingNames:   existingMapNamesList,
		ExistingDashboardNames: existingDashNamesList,
		ExistingAlarmNames:     existingAlarmNamesList,
		Devices:                make([]VConfPreviewDevice, 0, len(doc.Devices)),
		Mappings:               make([]VConfPreviewMapping, 0, len(doc.Mappings)),
		Dashboards:             make([]VConfPreviewDashboard, 0, len(doc.Dashboards)),
		HistoryEntries:         make([]VConfPreviewHistory, 0, len(doc.HistoryEntries)),
		AlarmRules:             make([]VConfPreviewAlarm, 0, len(doc.AlarmRules)),
	}

	usedDevNames := make(map[string]struct{}, len(existingDevs)+len(doc.Devices))
	for name := range existingDevs {
		usedDevNames[name] = struct{}{}
	}
	for _, d := range doc.Devices {
		usedDevNames[d.Name] = struct{}{}
	}
	usedMapNames := make(map[string]struct{}, len(existingMaps)+len(doc.Mappings))
	for name := range existingMaps {
		usedMapNames[name] = struct{}{}
	}
	for _, m := range doc.Mappings {
		usedMapNames[m.Name] = struct{}{}
	}
	usedDashNames := make(map[string]struct{}, len(existingDashes)+len(doc.Dashboards))
	for name := range existingDashes {
		usedDashNames[name] = struct{}{}
	}
	for _, d := range doc.Dashboards {
		usedDashNames[d.Name] = struct{}{}
	}
	usedAlarmNames := make(map[string]struct{}, len(existingAlarms)+len(doc.AlarmRules))
	for name := range existingAlarms {
		usedAlarmNames[name] = struct{}{}
	}
	for _, r := range doc.AlarmRules {
		usedAlarmNames[r.Name] = struct{}{}
	}

	for _, d := range doc.Devices {
		_, exists := existingDevs[d.Name]
		_, ipErr := netip.ParseAddr(d.Host)
		hostAllowed := ipErr == nil && !wireguard.IsMikroTikManagementPort(d.Port) && (s.devDirectDial || wireguard.ContainsHost(d.Host, allowedHostCIDRs))
		var suggested string
		if exists {
			suggested = uniqueVConfImportName("device", d.Name, usedDevNames)
		}
		out.Devices = append(out.Devices, VConfPreviewDevice{
			Key:           vconf.OverlapKey("device", d.Name),
			Name:          d.Name,
			Host:          d.Host,
			Port:          d.Port,
			Protocol:      d.Protocol,
			IsActive:      d.IsActive,
			ExistsOnSite:  exists,
			SuggestedName: suggested,
			HostAllowed:   hostAllowed,
		})
	}
	for _, m := range doc.Mappings {
		_, exists := existingMaps[m.Name]
		var suggested string
		if exists {
			suggested = uniqueVConfImportName("mapping", m.Name, usedMapNames)
		}
		out.Mappings = append(out.Mappings, VConfPreviewMapping{
			Key:                vconf.OverlapKey("mapping", m.Name),
			Name:               m.Name,
			DeviceName:         m.DeviceName,
			ProtocolAttributes: m.ProtocolAttributes,
			IsActive:           m.IsActive,
			ExistsOnSite:       exists,
			SuggestedName:      suggested,
		})
	}
	for _, d := range doc.Dashboards {
		_, exists := existingDashes[d.Name]
		var suggested string
		if exists {
			suggested = uniqueVConfImportName("dashboard", d.Name, usedDashNames)
		}
		out.Dashboards = append(out.Dashboards, VConfPreviewDashboard{
			Key:            vconf.OverlapKey("dashboard", d.Name),
			Name:           d.Name,
			PollIntervalMs: d.PollIntervalMs,
			WidgetCount:    len(d.Widgets),
			RegisterNames:  vconf.DashboardReferencedRegisterNames(d),
			ExistsOnSite:   exists,
			SuggestedName:  suggested,
		})
	}
	for _, h := range doc.HistoryEntries {
		_, exists := existingHistByRegName[h.RegisterName]
		out.HistoryEntries = append(out.HistoryEntries, VConfPreviewHistory{
			Key:                 vconf.OverlapKey("history", h.RegisterName),
			RegisterName:        h.RegisterName,
			DeviceName:          resolveRegDeviceName(h.RegisterName),
			PollIntervalSeconds: h.PollIntervalSeconds,
			RetentionDays:       h.RetentionDays,
			IsActive:            h.IsActive,
			ExistsOnSite:        exists,
		})
	}
	for _, r := range doc.AlarmRules {
		_, exists := existingAlarms[r.Name]
		var suggested string
		if exists {
			suggested = uniqueVConfImportName("alarm", r.Name, usedAlarmNames)
		}
		out.AlarmRules = append(out.AlarmRules, VConfPreviewAlarm{
			Key:                 vconf.OverlapKey("alarm", r.Name),
			Name:                r.Name,
			RegisterName:        r.RegisterName,
			DeviceName:          resolveRegDeviceName(r.RegisterName),
			Condition:           r.Condition,
			Threshold:           r.Threshold,
			Severity:            r.Severity,
			NotifyEmails:        r.NotifyEmails,
			PollIntervalSeconds: r.PollIntervalSeconds,
			IsActive:            r.IsActive,
			ExistsOnSite:        exists,
			SuggestedName:       suggested,
		})
	}
	return out, nil
}

type vconfSelectedBatch struct {
	devices    []vconf.Device
	mappings   []vconf.Mapping
	dashboards []vconf.Dashboard
	histories  []vconf.HistoryEntry
	alarms     []vconf.AlarmRule
}

// resolveVConfSelectionCascade expands upward dependencies within doc so any selected
// dashboard/history/alarm pulls in its required registers & devices from doc.
func resolveVConfSelectionCascade(doc *vconf.Document, in ImportVConfInput) (*vconfSelectedBatch, error) {
	devByName := make(map[string]vconf.Device, len(doc.Devices))
	for _, d := range doc.Devices {
		devByName[d.Name] = d
	}
	mapByName := make(map[string]vconf.Mapping, len(doc.Mappings))
	for _, m := range doc.Mappings {
		mapByName[m.Name] = m
	}
	dashByName := make(map[string]vconf.Dashboard, len(doc.Dashboards))
	for _, d := range doc.Dashboards {
		dashByName[d.Name] = d
	}
	histByReg := make(map[string]vconf.HistoryEntry, len(doc.HistoryEntries))
	for _, h := range doc.HistoryEntries {
		histByReg[h.RegisterName] = h
	}
	alarmByName := make(map[string]vconf.AlarmRule, len(doc.AlarmRules))
	for _, a := range doc.AlarmRules {
		alarmByName[a.Name] = a
	}

	selDevs := make(map[string]struct{})
	selMaps := make(map[string]struct{})
	selDashes := make(map[string]struct{})
	selHists := make(map[string]struct{})
	selAlarms := make(map[string]struct{})

	addMap := func(name string) {
		if m, ok := mapByName[name]; ok {
			selMaps[name] = struct{}{}
			if _, hasDev := devByName[m.DeviceName]; hasDev {
				selDevs[m.DeviceName] = struct{}{}
			}
		}
	}

	for _, n := range in.DeviceNames {
		if _, ok := devByName[n]; !ok {
			return nil, api.ValidationErrorf("device %q not found in .vconf file", n)
		}
		selDevs[n] = struct{}{}
	}
	for _, n := range in.RegisterNames {
		if _, ok := mapByName[n]; !ok {
			return nil, api.ValidationErrorf("register %q not found in .vconf file", n)
		}
		addMap(n)
	}
	for _, n := range in.DashboardNames {
		d, ok := dashByName[n]
		if !ok {
			return nil, api.ValidationErrorf("dashboard %q not found in .vconf file", n)
		}
		selDashes[n] = struct{}{}
		for _, rn := range vconf.DashboardReferencedRegisterNames(d) {
			addMap(rn)
		}
	}
	for _, rn := range in.HistoryRegisterNames {
		if _, ok := histByReg[rn]; !ok {
			return nil, api.ValidationErrorf("history entry for register %q not found in .vconf file", rn)
		}
		selHists[rn] = struct{}{}
		addMap(rn)
	}
	for _, n := range in.AlarmNames {
		a, ok := alarmByName[n]
		if !ok {
			return nil, api.ValidationErrorf("alarm rule %q not found in .vconf file", n)
		}
		selAlarms[n] = struct{}{}
		addMap(a.RegisterName)
	}

	batch := &vconfSelectedBatch{}
	for _, d := range doc.Devices {
		if _, ok := selDevs[d.Name]; ok {
			batch.devices = append(batch.devices, d)
		}
	}
	for _, m := range doc.Mappings {
		if _, ok := selMaps[m.Name]; ok {
			batch.mappings = append(batch.mappings, m)
		}
	}
	for _, d := range doc.Dashboards {
		if _, ok := selDashes[d.Name]; ok {
			batch.dashboards = append(batch.dashboards, d)
		}
	}
	for _, h := range doc.HistoryEntries {
		if _, ok := selHists[h.RegisterName]; ok {
			batch.histories = append(batch.histories, h)
		}
	}
	for _, a := range doc.AlarmRules {
		if _, ok := selAlarms[a.Name]; ok {
			batch.alarms = append(batch.alarms, a)
		}
	}
	if len(batch.devices) == 0 && len(batch.mappings) == 0 && len(batch.dashboards) == 0 && len(batch.histories) == 0 && len(batch.alarms) == 0 {
		return nil, api.NewValidationError("select at least one resource to import")
	}
	return batch, nil
}

// uniqueVConfImportName produces a deterministic collision-free name ("<base> (2)", "<base> (3)", ...)
// within the category's name limit and marks it used in the provided set.
func uniqueVConfImportName(category, base string, used map[string]struct{}) string {
	prefix := []rune(strings.TrimSpace(base))
	for n := 2; ; n++ {
		suffix := fmt.Sprintf(" (%d)", n)
		for !vconf.ValidName(category, string(prefix)+suffix) {
			prefix = prefix[:len(prefix)-1]
		}
		candidate := strings.TrimSpace(string(prefix)) + suffix
		if _, taken := used[candidate]; !taken {
			used[candidate] = struct{}{}
			return candidate
		}
	}
}

// resolveTargetImportName resolves the final unique name for a newly created or renamed import item,
// honoring optional user-supplied NameOverrides while preventing collisions with existing or already-assigned names.
func resolveTargetImportName(
	category, originalName string,
	exists bool,
	act string,
	overrides map[string]string,
	existingSet map[string]struct{},
	assignedSet map[string]struct{},
	reservedAutoSet map[string]struct{},
) (string, error) {
	custom := strings.TrimSpace(overrides[vconf.OverlapKey(category, originalName)])
	if exists && act == "rename" {
		if custom == "" {
			cand := uniqueVConfImportName(category, originalName, reservedAutoSet)
			assignedSet[cand] = struct{}{}
			return cand, nil
		}
		if !vconf.ValidName(category, custom) {
			return "", api.ValidationErrorf("%s %q: target name is too long", category, originalName)
		}
		if _, taken := existingSet[custom]; taken {
			return "", api.ValidationErrorf("%s %q: target name %q already exists on this site", category, originalName, custom)
		}
		if _, taken := assignedSet[custom]; taken {
			return "", api.ValidationErrorf("%s %q: duplicate target name %q in import", category, originalName, custom)
		}
		assignedSet[custom] = struct{}{}
		reservedAutoSet[custom] = struct{}{}
		return custom, nil
	}

	target := strings.TrimSpace(originalName)
	if custom != "" {
		target = custom
	}
	if !vconf.ValidName(category, target) {
		return "", api.ValidationErrorf("%s %q: target name is empty or too long", category, originalName)
	}
	if _, taken := existingSet[target]; taken {
		return "", api.ValidationErrorf("%s %q: target name %q already exists on this site", category, originalName, target)
	}
	if _, taken := assignedSet[target]; taken {
		return "", api.ValidationErrorf("%s %q: duplicate target name %q in import", category, originalName, target)
	}
	assignedSet[target] = struct{}{}
	reservedAutoSet[target] = struct{}{}
	return target, nil
}

func resolveOverlapAction(actions map[string]string, category, key string, allowRename bool) (string, error) {
	act := strings.ToLower(strings.TrimSpace(actions[vconf.OverlapKey(category, key)]))
	if act == "skip" || act == "overwrite" || (allowRename && act == "rename") {
		return act, nil
	}
	if allowRename {
		return "", api.ValidationErrorf("overlap detected for %s %q: specify 'skip', 'rename', or 'overwrite'", category, key)
	}
	return "", api.ValidationErrorf("overlap detected for %s %q: specify 'skip' or 'overwrite'", category, key)
}

// ImportVConf atomically imports selected/cascaded resources from a .vconf file into a physical site,
// applying per-device IP/port/name overrides and per-item Skip/Rename/Overwrite overlap decisions.
type vconfQuotaSnapshot struct {
	existingDevByName   map[string]models.Device
	existingMapByName   map[string]models.RegisterMapping
	existingDashByName  map[string]models.Dashboard
	existingHistByMapID map[uuid.UUID]models.HistoryEntry
	existingAlarmByName map[string]models.AlarmRule
	curDevCount         int
	curDashCount        int
	curAlarmCount       int
	mapCountByDevice    map[uuid.UUID]int
	histCountByDevice   map[uuid.UUID]int
}

type vconfQuotaLimits struct {
	maxDevices        int
	maxRegsPerDevice  int
	maxDashboards     int
	maxHistsPerDevice int
	maxAlarms         int
}

// precheckVConfImportQuotas simulates the full .vconf batch against remaining site and per-device
// quotas before any database write occurs, failing fast when remaining capacity is insufficient.
func precheckVConfImportQuotas(
	batch *vconfSelectedBatch,
	overlapActions map[string]string,
	snap vconfQuotaSnapshot,
	lim vconfQuotaLimits,
) error {
	resolvedDevKeyByDocName := make(map[string]string, len(snap.existingDevByName)+len(batch.devices))
	devDisplayNameByKey := make(map[string]string, len(snap.existingDevByName)+len(batch.devices))
	regCountByDevKey := make(map[string]int, len(snap.mapCountByDevice)+len(batch.devices))
	histCountByDevKey := make(map[string]int, len(snap.histCountByDevice)+len(batch.devices))

	for name, d := range snap.existingDevByName {
		key := d.ID.String()
		resolvedDevKeyByDocName[name] = key
		devDisplayNameByKey[key] = d.Name
	}
	for devID, cnt := range snap.mapCountByDevice {
		regCountByDevKey[devID.String()] = cnt
	}
	for devID, cnt := range snap.histCountByDevice {
		histCountByDevKey[devID.String()] = cnt
	}

	// 1. Devices
	newDevs := 0
	for idx, d := range batch.devices {
		existing, exists := snap.existingDevByName[d.Name]
		act := ""
		if exists {
			var err error
			act, err = resolveOverlapAction(overlapActions, "device", d.Name, true)
			if err != nil {
				return err
			}
			if act == "skip" {
				continue
			}
		}
		if exists && act == "overwrite" {
			resolvedDevKeyByDocName[d.Name] = existing.ID.String()
			continue
		}
		newDevs++
		key := fmt.Sprintf("new:%d:%s", idx, d.Name)
		resolvedDevKeyByDocName[d.Name] = key
		devDisplayNameByKey[key] = d.Name
	}
	if rem, ok := checkRemainingBatchQuota(snap.curDevCount, lim.maxDevices, newDevs); !ok {
		return fmt.Errorf("%w: importing %d devices exceeds remaining site device quota (%d remaining, %d/%d used)", ErrQuotaExceeded, newDevs, rem, snap.curDevCount, lim.maxDevices)
	}

	// 2. Register mappings (per device)
	resolvedMapKeyByDocName := make(map[string]string, len(snap.existingMapByName)+len(batch.mappings))
	mapDevKeyByMapKey := make(map[string]string, len(snap.existingMapByName)+len(batch.mappings))
	hasHistByMapKey := make(map[string]bool, len(snap.existingHistByMapID)+len(batch.histories))
	for name, m := range snap.existingMapByName {
		key := m.ID.String()
		resolvedMapKeyByDocName[name] = key
		mapDevKeyByMapKey[key] = m.DeviceID.String()
	}
	for mid := range snap.existingHistByMapID {
		hasHistByMapKey[mid.String()] = true
	}

	addedRegs := make(map[string]int)
	removedRegs := make(map[string]int)
	addedHists := make(map[string]int)
	removedHists := make(map[string]int)

	for idx, m := range batch.mappings {
		existing, exists := snap.existingMapByName[m.Name]
		act := ""
		if exists {
			var err error
			act, err = resolveOverlapAction(overlapActions, "mapping", m.Name, true)
			if err != nil {
				return err
			}
			if act == "skip" {
				continue
			}
		}
		devKey, ok := resolvedDevKeyByDocName[m.DeviceName]
		if !ok {
			return api.ValidationErrorf("register %q references device %q which does not exist on target site", m.Name, m.DeviceName)
		}
		if exists && act == "overwrite" {
			mapKey := existing.ID.String()
			resolvedMapKeyByDocName[m.Name] = mapKey
			oldDevKey := mapDevKeyByMapKey[mapKey]
			if oldDevKey != devKey {
				removedRegs[oldDevKey]++
				addedRegs[devKey]++
				mapDevKeyByMapKey[mapKey] = devKey
				if hasHistByMapKey[mapKey] {
					removedHists[oldDevKey]++
					addedHists[devKey]++
				}
			}
		} else {
			newMapKey := fmt.Sprintf("new:%d:%s", idx, m.Name)
			resolvedMapKeyByDocName[m.Name] = newMapKey
			mapDevKeyByMapKey[newMapKey] = devKey
			addedRegs[devKey]++
		}
	}

	regDevKeys := make([]string, 0, len(addedRegs))
	for k := range addedRegs {
		regDevKeys = append(regDevKeys, k)
	}
	sort.Slice(regDevKeys, func(i, j int) bool {
		return devDisplayNameByKey[regDevKeys[i]] < devDisplayNameByKey[regDevKeys[j]]
	})
	for _, devKey := range regDevKeys {
		added := addedRegs[devKey]
		if added == 0 {
			continue
		}
		cur := regCountByDevKey[devKey]
		effectiveUsed := max(0, cur-removedRegs[devKey])
		if rem, ok := checkRemainingBatchQuota(effectiveUsed, lim.maxRegsPerDevice, added); !ok {
			return fmt.Errorf("%w: importing %d registers for device %q exceeds remaining device register quota (%d remaining, %d/%d used)",
				ErrQuotaExceeded, added, devDisplayNameByKey[devKey], rem, cur, lim.maxRegsPerDevice)
		}
	}

	// 3. Dashboards
	newDashes := 0
	for _, d := range batch.dashboards {
		_, exists := snap.existingDashByName[d.Name]
		act := ""
		if exists {
			var err error
			act, err = resolveOverlapAction(overlapActions, "dashboard", d.Name, true)
			if err != nil {
				return err
			}
			if act == "skip" {
				continue
			}
		}
		if len(d.Widgets) > maxWidgetsPerDashboard {
			return fmt.Errorf("%w: dashboard %q has %d tiles (max %d)", ErrQuotaExceeded, d.Name, len(d.Widgets), maxWidgetsPerDashboard)
		}
		if exists && act == "overwrite" {
			continue
		}
		newDashes++
	}
	if rem, ok := checkRemainingBatchQuota(snap.curDashCount, lim.maxDashboards, newDashes); !ok {
		return fmt.Errorf("%w: importing %d dashboards exceeds remaining site dashboard quota (%d remaining, %d/%d used)", ErrQuotaExceeded, newDashes, rem, snap.curDashCount, lim.maxDashboards)
	}

	// 4. History entries (per device)
	for _, h := range batch.histories {
		mapKey, ok := resolvedMapKeyByDocName[h.RegisterName]
		if !ok {
			return api.ValidationErrorf("history entry references register %q which does not exist on target site", h.RegisterName)
		}
		if hasHistByMapKey[mapKey] {
			act, err := resolveOverlapAction(overlapActions, "history", h.RegisterName, false)
			if err != nil {
				return err
			}
			if act == "skip" {
				continue
			}
			continue
		}
		devKey := mapDevKeyByMapKey[mapKey]
		hasHistByMapKey[mapKey] = true
		addedHists[devKey]++
	}

	histDevKeys := make([]string, 0, len(addedHists))
	for k := range addedHists {
		histDevKeys = append(histDevKeys, k)
	}
	sort.Slice(histDevKeys, func(i, j int) bool {
		return devDisplayNameByKey[histDevKeys[i]] < devDisplayNameByKey[histDevKeys[j]]
	})
	for _, devKey := range histDevKeys {
		added := addedHists[devKey]
		if added == 0 {
			continue
		}
		cur := histCountByDevKey[devKey]
		effectiveUsed := max(0, cur-removedHists[devKey])
		if rem, ok := checkRemainingBatchQuota(effectiveUsed, lim.maxHistsPerDevice, added); !ok {
			return fmt.Errorf("%w: importing %d history entries for device %q exceeds remaining device history quota (%d remaining, %d/%d used)",
				ErrQuotaExceeded, added, devDisplayNameByKey[devKey], rem, cur, lim.maxHistsPerDevice)
		}
	}

	// 5. Alarm rules
	newAlarms := 0
	for _, a := range batch.alarms {
		_, exists := snap.existingAlarmByName[a.Name]
		act := ""
		if exists {
			var err error
			act, err = resolveOverlapAction(overlapActions, "alarm", a.Name, true)
			if err != nil {
				return err
			}
			if act == "skip" || act == "overwrite" {
				continue
			}
		}
		newAlarms++
	}
	if rem, ok := checkRemainingBatchQuota(snap.curAlarmCount, lim.maxAlarms, newAlarms); !ok {
		return fmt.Errorf("%w: importing %d alarm rules exceeds remaining site alarm rule quota (%d remaining, %d/%d used)", ErrQuotaExceeded, newAlarms, rem, snap.curAlarmCount, lim.maxAlarms)
	}

	return nil
}

func (s *Service) ImportVConf(ctx context.Context, siteID uuid.UUID, netCfg VConfSiteNetwork, in ImportVConfInput) (*VConfImportResult, error) {
	doc, err := vconf.Parse([]byte(in.Content))
	if err != nil {
		return nil, err
	}
	batch, err := resolveVConfSelectionCascade(doc, in)
	if err != nil {
		return nil, err
	}
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}

	maxDevs := maxDevicesPerSite
	if lim.MaxDevices != nil {
		maxDevs = *lim.MaxDevices
	}
	maxRegsPerDevice := effectiveMaxMappingsPerDevice(lim)
	maxDashes := maxDashboardsPerSite
	maxAlarms := maxAlarmRulesPerSite
	maxHistsPerDevice := effectiveMaxHistoryPerDevice(lim)

	result := &VConfImportResult{}
	var deactivatedRules, changedRules []uuid.UUID
	now := time.Now().UTC()

	err = s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		for _, lockKey := range []string{"devices", "mappings", "dashboards", "history_entries", "alarm_rules"} {
			if err := wdb.LockSiteQuota(ctx, tx, siteID, lockKey); err != nil {
				return err
			}
		}

		// Load current target-site state inside the locked transaction.
		var curDevs []models.Device
		if err := tx.NewSelect().Model(&curDevs).Where("site_id = ?", siteID).Scan(ctx); err != nil {
			return err
		}
		var curMaps []models.RegisterMapping
		if err := tx.NewSelect().Model(&curMaps).Where("site_id = ?", siteID).Scan(ctx); err != nil {
			return err
		}
		var curDashes []models.Dashboard
		if err := tx.NewSelect().Model(&curDashes).Where("site_id = ?", siteID).Scan(ctx); err != nil {
			return err
		}
		var curHists []models.HistoryEntry
		if err := tx.NewSelect().Model(&curHists).Where("site_id = ?", siteID).Scan(ctx); err != nil {
			return err
		}
		var curAlarms []models.AlarmRule
		if err := tx.NewSelect().Model(&curAlarms).Where("site_id = ?", siteID).Scan(ctx); err != nil {
			return err
		}

		existingDevByName := make(map[string]models.Device, len(curDevs))
		existingDevNameSet := make(map[string]struct{}, len(curDevs))
		assignedDevNameSet := make(map[string]struct{}, len(batch.devices))
		resolvedDevByDocName := make(map[string]models.Device, len(curDevs)+len(batch.devices))
		usedDevNames := make(map[string]struct{}, len(curDevs)+len(doc.Devices))
		for _, d := range curDevs {
			existingDevByName[d.Name] = d
			existingDevNameSet[d.Name] = struct{}{}
			resolvedDevByDocName[d.Name] = d
			usedDevNames[d.Name] = struct{}{}
		}
		for _, d := range doc.Devices {
			usedDevNames[d.Name] = struct{}{}
		}

		existingMapByName := make(map[string]models.RegisterMapping, len(curMaps))
		existingMapNameSet := make(map[string]struct{}, len(curMaps))
		assignedMapNameSet := make(map[string]struct{}, len(batch.mappings))
		resolvedMapIDByDocName := make(map[string]uuid.UUID, len(curMaps)+len(batch.mappings))
		usedMapNames := make(map[string]struct{}, len(curMaps)+len(doc.Mappings))
		mapCountByDevice := make(map[uuid.UUID]int, len(curDevs)+len(batch.devices))
		mapDeviceByID := make(map[uuid.UUID]uuid.UUID, len(curMaps)+len(batch.mappings))
		for _, m := range curMaps {
			existingMapByName[m.Name] = m
			existingMapNameSet[m.Name] = struct{}{}
			resolvedMapIDByDocName[m.Name] = m.ID
			usedMapNames[m.Name] = struct{}{}
			mapCountByDevice[m.DeviceID]++
			mapDeviceByID[m.ID] = m.DeviceID
		}
		for _, m := range doc.Mappings {
			usedMapNames[m.Name] = struct{}{}
		}

		existingDashByName := make(map[string]models.Dashboard, len(curDashes))
		existingDashNameSet := make(map[string]struct{}, len(curDashes))
		assignedDashNameSet := make(map[string]struct{}, len(batch.dashboards))
		usedDashNames := make(map[string]struct{}, len(curDashes)+len(doc.Dashboards))
		for _, d := range curDashes {
			existingDashByName[d.Name] = d
			existingDashNameSet[d.Name] = struct{}{}
			usedDashNames[d.Name] = struct{}{}
		}
		for _, d := range doc.Dashboards {
			usedDashNames[d.Name] = struct{}{}
		}

		histByMapID := make(map[uuid.UUID]models.HistoryEntry, len(curHists))
		histCountByDevice := make(map[uuid.UUID]int, len(curDevs)+len(batch.devices))
		for _, h := range curHists {
			histByMapID[h.RegisterMappingID] = h
			if devID, ok := mapDeviceByID[h.RegisterMappingID]; ok {
				histCountByDevice[devID]++
			}
		}

		existingAlarmByName := make(map[string]models.AlarmRule, len(curAlarms))
		existingAlarmNameSet := make(map[string]struct{}, len(curAlarms))
		assignedAlarmNameSet := make(map[string]struct{}, len(batch.alarms))
		usedAlarmNames := make(map[string]struct{}, len(curAlarms)+len(doc.AlarmRules))
		for _, a := range curAlarms {
			existingAlarmByName[a.Name] = a
			existingAlarmNameSet[a.Name] = struct{}{}
			usedAlarmNames[a.Name] = struct{}{}
		}
		for _, a := range doc.AlarmRules {
			usedAlarmNames[a.Name] = struct{}{}
		}

		// Pre-calculate remaining quota across the entire batch before executing any writes.
		if err := precheckVConfImportQuotas(batch, in.OverlapActions, vconfQuotaSnapshot{
			existingDevByName:   existingDevByName,
			existingMapByName:   existingMapByName,
			existingDashByName:  existingDashByName,
			existingHistByMapID: histByMapID,
			existingAlarmByName: existingAlarmByName,
			curDevCount:         len(curDevs),
			curDashCount:        len(curDashes),
			curAlarmCount:       len(curAlarms),
			mapCountByDevice:    mapCountByDevice,
			histCountByDevice:   histCountByDevice,
		}, vconfQuotaLimits{
			maxDevices:        maxDevs,
			maxRegsPerDevice:  maxRegsPerDevice,
			maxDashboards:     maxDashes,
			maxHistsPerDevice: maxHistsPerDevice,
			maxAlarms:         maxAlarms,
		}); err != nil {
			return err
		}

		// 1. Devices
		for _, d := range batch.devices {
			host := strings.TrimSpace(d.Host)
			if override, ok := in.DeviceHostOverrides[d.Name]; ok && strings.TrimSpace(override) != "" {
				host = strings.TrimSpace(override)
			}

			existing, exists := existingDevByName[d.Name]
			act := ""
			if exists {
				var err error
				act, err = resolveOverlapAction(in.OverlapActions, "device", d.Name, true)
				if err != nil {
					return err
				}
				if act == "skip" {
					result.Skipped++
					continue
				}
			}

			if _, err := netip.ParseAddr(host); err != nil {
				return api.ValidationErrorf("device %q: invalid IP address %q", d.Name, host)
			}
			if !s.devDirectDial && !wireguard.ContainsHost(host, netCfg.AllowedHostCIDRs()) {
				return netCfg.HostValidationError(d.Name, host)
			}
			proto := strings.TrimSpace(d.Protocol)
			if proto == "" {
				proto = provider.ProtocolModbusTCP
			}
			if _, err := s.providers.Get(proto); err != nil {
				return api.WrapValidationError(err)
			}
			port := d.Port
			if ovPort, ok := in.DevicePortOverrides[d.Name]; ok && ovPort > 0 {
				port = ovPort
			}
			if port == 0 {
				port = 502
			}
			if port < 1 || port > 65535 {
				return api.ValidationErrorf("device %q: port must be between 1 and 65535", d.Name)
			}
			if wireguard.IsMikroTikManagementPort(port) {
				return api.ValidationErrorf("device %q: port %d is a reserved router management port", d.Name, port)
			}

			if exists && act == "overwrite" {
				existing.Host = host
				existing.Port = port
				existing.Protocol = proto
				existing.IsActive = d.IsActive
				existing.UpdatedAt = now
				if _, err := tx.NewUpdate().Model(&existing).
					Column("host", "port", "protocol", "is_active", "updated_at").
					WherePK().Exec(ctx); err != nil {
					return err
				}
				resolvedDevByDocName[d.Name] = existing
				result.Overwritten++
			} else {
				targetName, err := resolveTargetImportName(
					"device", d.Name, exists, act, in.NameOverrides,
					existingDevNameSet, assignedDevNameSet, usedDevNames,
				)
				if err != nil {
					return err
				}
				rec := models.Device{
					ID:        uuid.New(),
					SiteID:    siteID,
					Name:      targetName,
					Host:      host,
					Port:      port,
					Protocol:  proto,
					IsActive:  d.IsActive,
					CreatedAt: now,
					UpdatedAt: now,
				}
				if _, err := tx.NewInsert().Model(&rec).Exec(ctx); err != nil {
					return err
				}
				resolvedDevByDocName[d.Name] = rec
				if exists && act == "rename" {
					result.Renamed++
				} else {
					result.Created++
				}
			}
		}

		// 2. Register Mappings
		for _, m := range batch.mappings {
			existing, exists := existingMapByName[m.Name]
			act := ""
			if exists {
				var err error
				act, err = resolveOverlapAction(in.OverlapActions, "mapping", m.Name, true)
				if err != nil {
					return err
				}
				if act == "skip" {
					result.Skipped++
					continue
				}
			}

			dev, ok := resolvedDevByDocName[m.DeviceName]
			if !ok {
				return api.ValidationErrorf("register %q references device %q which does not exist on target site", m.Name, m.DeviceName)
			}
			prov, err := s.providers.Get(dev.Protocol)
			if err != nil {
				return api.WrapValidationError(err)
			}
			normAttrs, err := prov.ValidateAttributes(m.ProtocolAttributes)
			if err != nil {
				return api.ValidationErrorf("register %q: %v", m.Name, err)
			}

			if exists && act == "overwrite" {
				if existing.DeviceID != dev.ID {
					if _, hasHist := histByMapID[existing.ID]; hasHist {
						histCountByDevice[existing.DeviceID]--
						histCountByDevice[dev.ID]++
					}
					mapCountByDevice[existing.DeviceID]--
					mapCountByDevice[dev.ID]++
					mapDeviceByID[existing.ID] = dev.ID
				}
				existing.DeviceID = dev.ID
				existing.ProtocolAttributes = normAttrs
				existing.IsActive = m.IsActive
				existing.UpdatedAt = now
				if _, err := tx.NewUpdate().Model(&existing).
					Column("device_id", "protocol_attributes", "is_active", "updated_at").
					WherePK().Exec(ctx); err != nil {
					return err
				}
				resolvedMapIDByDocName[m.Name] = existing.ID
				result.Overwritten++
			} else {
				targetName, err := resolveTargetImportName(
					"mapping", m.Name, exists, act, in.NameOverrides,
					existingMapNameSet, assignedMapNameSet, usedMapNames,
				)
				if err != nil {
					return err
				}
				rec := models.RegisterMapping{
					ID:                 uuid.New(),
					DeviceID:           dev.ID,
					SiteID:             siteID,
					Name:               targetName,
					ProtocolAttributes: normAttrs,
					IsActive:           m.IsActive,
					CreatedAt:          now,
					UpdatedAt:          now,
				}
				if _, err := tx.NewInsert().Model(&rec).Exec(ctx); err != nil {
					return err
				}
				mapCountByDevice[dev.ID]++
				mapDeviceByID[rec.ID] = dev.ID
				resolvedMapIDByDocName[m.Name] = rec.ID
				if exists && act == "rename" {
					result.Renamed++
				} else {
					result.Created++
				}
			}
		}

		// 3. Dashboards + Widgets
		newDashCount := 0
		hasExistingDefault := false
		for _, cd := range curDashes {
			if cd.IsDefault {
				hasExistingDefault = true
				break
			}
		}
		for _, d := range batch.dashboards {
			existing, exists := existingDashByName[d.Name]
			act := ""
			if exists {
				var err error
				act, err = resolveOverlapAction(in.OverlapActions, "dashboard", d.Name, true)
				if err != nil {
					return err
				}
				if act == "skip" {
					result.Skipped++
					continue
				}
			}

			pollMs := d.PollIntervalMs
			if pollMs == 0 {
				pollMs = 1000
			}
			if pollMs < 1000 || pollMs > 60000 {
				return api.ValidationErrorf("dashboard %q: pollIntervalMs must be between 1000 and 60000", d.Name)
			}
			layout := cloneMapShallow(d.Layout)
			if err := validateJSONSize(layout, "layout", maxJSONFieldBytes); err != nil {
				return err
			}
			if len(d.Widgets) > maxWidgetsPerDashboard {
				return fmt.Errorf("%w: dashboard %q has %d tiles (max %d)", ErrQuotaExceeded, d.Name, len(d.Widgets), maxWidgetsPerDashboard)
			}

			var targetDashID uuid.UUID
			if exists && act == "overwrite" {
				targetDashID = existing.ID
				existing.Layout = layout
				existing.PollIntervalMs = pollMs
				existing.UpdatedAt = now
				if _, err := tx.NewUpdate().Model(&existing).
					Column("layout", "poll_interval_ms", "updated_at").
					WherePK().Exec(ctx); err != nil {
					return err
				}
				if _, err := tx.NewDelete().Model((*models.Widget)(nil)).Where("dashboard_id = ?", targetDashID).Exec(ctx); err != nil {
					return err
				}
				result.Overwritten++
			} else {
				newDashCount++
				if len(curDashes)+newDashCount > maxDashes {
					return fmt.Errorf("%w: importing dashboards exceeds site limit (%d)", ErrQuotaExceeded, maxDashes)
				}
				targetDashID = uuid.New()
				targetName, err := resolveTargetImportName(
					"dashboard", d.Name, exists, act, in.NameOverrides,
					existingDashNameSet, assignedDashNameSet, usedDashNames,
				)
				if err != nil {
					return err
				}
				isDef := !hasExistingDefault && d.IsDefault
				if isDef {
					hasExistingDefault = true
				}
				rec := models.Dashboard{
					ID:             targetDashID,
					SiteID:         siteID,
					Name:           targetName,
					Layout:         layout,
					IsDefault:      isDef,
					SortOrder:      len(curDashes) + newDashCount - 1,
					PollIntervalMs: pollMs,
					CreatedAt:      now,
					UpdatedAt:      now,
				}
				if _, err := tx.NewInsert().Model(&rec).Exec(ctx); err != nil {
					return err
				}
				if exists && act == "rename" {
					result.Renamed++
				} else {
					result.Created++
				}
			}

			if len(d.Widgets) > 0 {
				widgetsToInsert := make([]models.Widget, 0, len(d.Widgets))
				for idx, w := range d.Widgets {
					bound, err := bindVConfWidgetToSite(w, targetDashID, resolvedMapIDByDocName, now)
					if err != nil {
						return err
					}
					bound.SortOrder = idx
					widgetsToInsert = append(widgetsToInsert, *bound)
				}
				if _, err := tx.NewInsert().Model(&widgetsToInsert).Exec(ctx); err != nil {
					return err
				}
			}
		}

		// 4. History Entries
		for _, h := range batch.histories {
			mid, ok := resolvedMapIDByDocName[h.RegisterName]
			if !ok {
				return api.ValidationErrorf("history entry references register %q which does not exist on target site", h.RegisterName)
			}
			existing, exists := histByMapID[mid]
			if exists {
				act, err := resolveOverlapAction(in.OverlapActions, "history", h.RegisterName, false)
				if err != nil {
					return err
				}
				if act == "skip" {
					result.Skipped++
					continue
				}
			}

			pollSec := h.PollIntervalSeconds
			if pollSec < 1 {
				pollSec = 60
			}
			if lim.MinHistoryPollSeconds != nil && pollSec < *lim.MinHistoryPollSeconds {
				pollSec = *lim.MinHistoryPollSeconds
			}
			if pollSec > 86400 {
				pollSec = 86400
			}
			retDays := h.RetentionDays
			if retDays < 1 {
				retDays = 30
			}
			if lim.MaxHistoryRetentionDays != nil && retDays > *lim.MaxHistoryRetentionDays {
				retDays = *lim.MaxHistoryRetentionDays
			}
			if retDays > 365 {
				retDays = 365
			}

			if exists {
				existing.PollIntervalSeconds = pollSec
				existing.RetentionDays = retDays
				existing.IsActive = h.IsActive
				existing.UpdatedAt = now
				if _, err := tx.NewUpdate().Model(&existing).
					Column("poll_interval_seconds", "retention_days", "is_active", "updated_at").
					WherePK().Exec(ctx); err != nil {
					return err
				}
				histByMapID[mid] = existing
				result.Overwritten++
			} else {
				devID := mapDeviceByID[mid]
				rec := models.HistoryEntry{
					ID:                  uuid.New(),
					SiteID:              siteID,
					RegisterMappingID:   mid,
					PollIntervalSeconds: pollSec,
					RetentionDays:       retDays,
					IsActive:            h.IsActive,
					CreatedAt:           now,
					UpdatedAt:           now,
				}
				if _, err := tx.NewInsert().Model(&rec).Exec(ctx); err != nil {
					return err
				}
				histByMapID[mid] = rec
				histCountByDevice[devID]++
				result.Created++
			}
		}

		// 5. Alarm Rules (preserving NotifyEmails and templates)
		for _, a := range batch.alarms {
			existing, exists := existingAlarmByName[a.Name]
			act := ""
			if exists {
				var err error
				act, err = resolveOverlapAction(in.OverlapActions, "alarm", a.Name, true)
				if err != nil {
					return err
				}
				if act == "skip" {
					result.Skipped++
					continue
				}
			}

			mid, ok := resolvedMapIDByDocName[a.RegisterName]
			if !ok {
				return api.ValidationErrorf("alarm rule %q references register %q which does not exist on target site", a.Name, a.RegisterName)
			}
			cond, err := validateCondition(a.Condition)
			if err != nil {
				return err
			}
			sev, err := validateSeverity(a.Severity)
			if err != nil {
				return err
			}
			emails, err := normalizeEmails(a.NotifyEmails)
			if err != nil {
				return err
			}
			deadband := a.ClearDeadband
			if deadband < 0 {
				return api.ValidationErrorf("alarm rule %q: clear deadband cannot be negative", a.Name)
			}
			if cond == models.AlarmCondEQ || cond == models.AlarmCondNEQ {
				deadband = 0
			}
			holdSec := a.HoldSeconds
			if holdSec < 0 || holdSec > 86400 {
				return api.ValidationErrorf("alarm rule %q: hold seconds must be between 0 and 86400", a.Name)
			}
			pollSec := a.PollIntervalSeconds
			if pollSec == 0 {
				pollSec = 10
			}
			if pollSec < 1 || pollSec > 3600 {
				return api.ValidationErrorf("alarm rule %q: poll interval must be between 1 and 3600 seconds", a.Name)
			}
			if err := validateAlarmEmailTemplates(
				a.EmailSubjectTemplate,
				a.EmailBodyTemplate,
				a.ClearEmailSubjectTemplate,
				a.ClearEmailBodyTemplate,
			); err != nil {
				return err
			}
			emailTZ, err := alarm.ValidateTimezone(a.EmailTimezone)
			if err != nil {
				return api.ValidationErrorf("alarm rule %q: %v", a.Name, err)
			}

			if exists && act == "overwrite" {
				if existing.IsActive && !a.IsActive {
					deactivatedRules = append(deactivatedRules, existing.ID)
				} else if existing.RegisterMappingID != mid || existing.Condition != cond || existing.Threshold != a.Threshold {
					changedRules = append(changedRules, existing.ID)
				}
				existing.RegisterMappingID = mid
				existing.Condition = cond
				existing.Threshold = a.Threshold
				existing.ClearDeadband = deadband
				existing.HoldSeconds = holdSec
				existing.PollIntervalSeconds = pollSec
				existing.Severity = sev
				existing.NotifyEmails = emails
				existing.NotifyOnClear = a.NotifyOnClear
				existing.EmailSubjectTemplate = strings.TrimSpace(a.EmailSubjectTemplate)
				existing.EmailBodyTemplate = strings.TrimSpace(a.EmailBodyTemplate)
				existing.ClearEmailSubjectTemplate = strings.TrimSpace(a.ClearEmailSubjectTemplate)
				existing.ClearEmailBodyTemplate = strings.TrimSpace(a.ClearEmailBodyTemplate)
				existing.EmailTimezone = emailTZ
				existing.EmailIncludeDetails = a.EmailIncludeDetails
				existing.IsActive = a.IsActive
				existing.UpdatedAt = now
				if _, err := tx.NewUpdate().Model(&existing).
					Column(
						"register_mapping_id", "condition", "threshold", "clear_deadband",
						"hold_seconds", "poll_interval_seconds", "severity", "notify_emails",
						"notify_on_clear", "email_subject_template", "email_body_template",
						"clear_email_subject_template", "clear_email_body_template",
						"email_timezone", "email_include_details", "is_active", "updated_at",
					).WherePK().Exec(ctx); err != nil {
					return err
				}
				result.Overwritten++
			} else {
				targetName, err := resolveTargetImportName(
					"alarm", a.Name, exists, act, in.NameOverrides,
					existingAlarmNameSet, assignedAlarmNameSet, usedAlarmNames,
				)
				if err != nil {
					return err
				}
				rec := models.AlarmRule{
					ID:                        uuid.New(),
					SiteID:                    siteID,
					RegisterMappingID:         mid,
					Name:                      targetName,
					Condition:                 cond,
					Threshold:                 a.Threshold,
					ClearDeadband:             deadband,
					HoldSeconds:               holdSec,
					PollIntervalSeconds:       pollSec,
					Severity:                  sev,
					NotifyEmails:              emails,
					NotifyOnClear:             a.NotifyOnClear,
					EmailSubjectTemplate:      strings.TrimSpace(a.EmailSubjectTemplate),
					EmailBodyTemplate:         strings.TrimSpace(a.EmailBodyTemplate),
					ClearEmailSubjectTemplate: strings.TrimSpace(a.ClearEmailSubjectTemplate),
					ClearEmailBodyTemplate:    strings.TrimSpace(a.ClearEmailBodyTemplate),
					EmailTimezone:             emailTZ,
					EmailIncludeDetails:       a.EmailIncludeDetails,
					IsActive:                  a.IsActive,
					CreatedAt:                 now,
					UpdatedAt:                 now,
				}
				if _, err := tx.NewInsert().Model(&rec).Exec(ctx); err != nil {
					return err
				}
				if exists && act == "rename" {
					result.Renamed++
				} else {
					result.Created++
				}
			}
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	if s.alarmEng != nil {
		for _, id := range deactivatedRules {
			s.alarmEng.HandleRuleDeactivated(ctx, id)
		}
		for _, id := range changedRules {
			s.alarmEng.ClearRulePending(ctx, id)
		}
	}
	if result.Created > 0 || result.Renamed > 0 || result.Overwritten > 0 {
		s.reloadAsync()
	}
	return result, nil
}
