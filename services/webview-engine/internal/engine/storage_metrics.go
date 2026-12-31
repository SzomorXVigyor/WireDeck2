package engine

import (
	"context"
	"math"
	"sort"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/services/webview-engine/internal/models"
)

// GetTSDBUsage returns the TimescaleDB footprint and per-site sample/storage usage,
// enriched with OLTP configured history_entries counts and cached in Valkey for 60s.
// HistoryEntryStorageEstimate projects steady-state storage for a single archived register entry.
type HistoryEntryStorageEstimate struct {
	EntryID                uuid.UUID `json:"entryId"`
	RegisterMappingID      uuid.UUID `json:"registerMappingId"`
	DeviceName             string    `json:"deviceName"`
	RegisterName           string    `json:"registerName"`
	PollIntervalSeconds    int       `json:"pollIntervalSeconds"`
	EffectivePollSeconds   int       `json:"effectivePollSeconds"`
	RetentionDays          int       `json:"retentionDays"`
	EffectiveRetentionDays int       `json:"effectiveRetentionDays"`
	IsActive               bool      `json:"isActive"`
	EstimatedRawBytes      int64     `json:"estimatedRawBytes"`
	EstimatedAggBytes      int64     `json:"estimatedAggBytes"`
	EstimatedTotalBytes    int64     `json:"estimatedTotalBytes"`
}

// SiteStorageMetrics reports a site's current history storage usage, projected steady-state allocation, and configured limits.
type SiteStorageMetrics struct {
	HistoryAvailable        bool                          `json:"historyAvailable"`
	UsedBytes               int64                         `json:"usedBytes"`
	UsedRawBytes            int64                         `json:"usedRawBytes"`
	UsedAgg1mBytes          int64                         `json:"usedAgg1mBytes"`
	UsedAgg1hBytes          int64                         `json:"usedAgg1hBytes"`
	RawSamples              int64                         `json:"rawSamples"`
	Agg1mBuckets            int64                         `json:"agg1mBuckets"`
	Agg1hBuckets            int64                         `json:"agg1hBuckets"`
	OldestSampleAt          *time.Time                    `json:"oldestSampleAt,omitempty"`
	NewestSampleAt          *time.Time                    `json:"newestSampleAt,omitempty"`
	AllocatedBytes               int64                         `json:"allocatedBytes"`
	MaxStorageBytes              *int64                        `json:"maxStorageBytes,omitempty"`
	TotalRegisters          int                           `json:"totalRegisters"`
	MaxRegisters            *int                          `json:"maxRegisters,omitempty"`
	EffectiveMaxRegisters   int                           `json:"effectiveMaxRegisters"`
	TotalDevices            int                           `json:"totalDevices"`
	MaxDevices                   int                           `json:"maxDevices"`
	TotalDashboards              int                           `json:"totalDashboards"`
	MaxDashboards                int                           `json:"maxDashboards"`
	TotalAlarmRules              int                           `json:"totalAlarmRules"`
	MaxAlarmRules                int                           `json:"maxAlarmRules"`
	ActiveHistoryEntries    int                           `json:"activeHistoryEntries"`
	TotalHistoryEntries     int                           `json:"totalHistoryEntries"`
	MaxHistoryEntries       *int                          `json:"maxHistoryEntries,omitempty"`
	EffectiveMaxHistory     int                           `json:"effectiveMaxHistory"`
	MinHistoryPollSeconds   *int                          `json:"minHistoryPollSeconds,omitempty"`
	MaxHistoryRetentionDays *int                          `json:"maxHistoryRetentionDays,omitempty"`
	Entries                 []HistoryEntryStorageEstimate `json:"entries"`
	CollectedAt             time.Time                     `json:"collectedAt"`
}

// EstimateHistoryEntryBytes estimates steady-state TimescaleDB storage (raw + 1m/1h rollups,
// compressed after 7 days, raw dropped after 30 days) for a single archived register.
func EstimateHistoryEntryBytes(pollSec, retentionDays int) (rawBytes, aggBytes, totalBytes int64) {
	if pollSec < 1 {
		pollSec = 60
	}
	if retentionDays < 1 {
		retentionDays = 30
	}
	const compressAfterDays = 7
	rawDays := retentionDays
	if rawDays > 30 {
		rawDays = 30
	}
	rawSamplesPerDay := 86400.0 / float64(pollSec)
	rawUncompDays := min(rawDays, compressAfterDays)
	rawCompDays := max(0, rawDays-compressAfterDays)
	rawBytes = int64(math.Round(rawSamplesPerDay * (float64(rawUncompDays)*170.0 + float64(rawCompDays)*14.0)))

	agg1mPerDay := 86400.0 / float64(max(pollSec, 60))
	agg1hPerDay := 86400.0 / float64(max(pollSec, 3600))
	aggUncompDays := min(retentionDays, compressAfterDays)
	aggCompDays := max(0, retentionDays-compressAfterDays)
	aggBytes = int64(math.Round((agg1mPerDay + agg1hPerDay) * (float64(aggUncompDays)*240.0 + float64(aggCompDays)*22.0)))
	return rawBytes, aggBytes, rawBytes + aggBytes
}

// GetSiteStorageMetrics returns history storage usage, projected steady-state allocation, and limits scoped to siteID.
func (s *Service) GetSiteStorageMetrics(ctx context.Context, siteID uuid.UUID) (*SiteStorageMetrics, error) {
	lim := s.siteLimits(siteID)
	effMaxRegs := effectiveMaxMappings(lim)
	effMaxHist := effectiveMaxHistoryEntries(lim)
	effMaxDevs := maxDevicesPerSite
	if lim.MaxDevices != nil {
		effMaxDevs = *lim.MaxDevices
	}
	out := &SiteStorageMetrics{
		MaxRegisters:            lim.MaxRegisters,
		EffectiveMaxRegisters:   effMaxRegs,
		MaxDevices:              effMaxDevs,
		MaxDashboards:           maxDashboardsPerSite,
		MaxAlarmRules:           maxAlarmRulesPerSite,
		MaxHistoryEntries:       lim.MaxHistoryEntries,
		EffectiveMaxHistory:     effMaxHist,
		MinHistoryPollSeconds:   lim.MinHistoryPollSeconds,
		MaxHistoryRetentionDays: lim.MaxHistoryRetentionDays,
		Entries:                 []HistoryEntryStorageEstimate{},
		CollectedAt:             time.Now().UTC(),
	}
	if lim.MaxStorageMB != nil {
		b := *lim.MaxStorageMB * 1024 * 1024
		out.MaxStorageBytes = &b
	}

	if report, err := s.GetTSDBUsage(ctx); err == nil && report != nil {
		out.HistoryAvailable = report.Available
		out.CollectedAt = report.CollectedAt
		for _, su := range report.Sites {
			if su.SiteID == siteID {
				out.UsedBytes = su.EstimatedTotalBytes
				out.UsedRawBytes = su.EstimatedRawBytes
				out.UsedAgg1mBytes = su.EstimatedAgg1mBytes
				out.UsedAgg1hBytes = su.EstimatedAgg1hBytes
				out.RawSamples = su.RawSamples
				out.Agg1mBuckets = su.Agg1mBuckets
				out.Agg1hBuckets = su.Agg1hBuckets
				out.OldestSampleAt = su.OldestSampleAt
				out.NewestSampleAt = su.NewestSampleAt
				break
			}
		}
	}

	regCount, err := s.db.NewSelect().Model((*models.RegisterMapping)(nil)).Where("site_id = ?", siteID).Count(ctx)
	if err != nil {
		return nil, err
	}
	out.TotalRegisters = int(regCount)

	devCount, err := s.db.NewSelect().Model((*models.Device)(nil)).Where("site_id = ?", siteID).Count(ctx)
	if err != nil {
		return nil, err
	}
	out.TotalDevices = int(devCount)

	dashCount, err := s.db.NewSelect().Model((*models.Dashboard)(nil)).Where("site_id = ?", siteID).Count(ctx)
	if err != nil {
		return nil, err
	}
	out.TotalDashboards = int(dashCount)

	alarmCount, err := s.db.NewSelect().Model((*models.AlarmRule)(nil)).Where("site_id = ?", siteID).Count(ctx)
	if err != nil {
		return nil, err
	}
	out.TotalAlarmRules = int(alarmCount)

	var entries []models.HistoryEntry
	if err := s.db.NewSelect().Model(&entries).Where("site_id = ?", siteID).Order("created_at ASC").Scan(ctx); err != nil {
		return nil, err
	}
	out.TotalHistoryEntries = len(entries)
	if len(entries) == 0 {
		return out, nil
	}

	var mappings []models.RegisterMapping
	if err := s.db.NewSelect().Model(&mappings).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		return nil, err
	}
	mapByID := make(map[uuid.UUID]models.RegisterMapping, len(mappings))
	for _, m := range mappings {
		mapByID[m.ID] = m
	}

	var devices []models.Device
	if err := s.db.NewSelect().Model(&devices).Where("site_id = ?", siteID).Scan(ctx); err != nil {
		return nil, err
	}
	devByID := make(map[uuid.UUID]models.Device, len(devices))
	for _, d := range devices {
		devByID[d.ID] = d
	}

	out.Entries = make([]HistoryEntryStorageEstimate, 0, len(entries))
	for _, he := range entries {
		m := mapByID[he.RegisterMappingID]
		d := devByID[m.DeviceID]

		effPoll := he.PollIntervalSeconds
		if effPoll < 1 {
			effPoll = 60
		}
		if lim.MinHistoryPollSeconds != nil && effPoll < *lim.MinHistoryPollSeconds {
			effPoll = *lim.MinHistoryPollSeconds
		}

		effRet := he.RetentionDays
		if effRet < 1 {
			effRet = 30
		}
		if lim.MaxHistoryRetentionDays != nil && effRet > *lim.MaxHistoryRetentionDays {
			effRet = *lim.MaxHistoryRetentionDays
		}

		rawB, aggB, totB := EstimateHistoryEntryBytes(effPoll, effRet)
		if he.IsActive {
			out.ActiveHistoryEntries++
			out.AllocatedBytes += totB
		}

		out.Entries = append(out.Entries, HistoryEntryStorageEstimate{
			EntryID:                he.ID,
			RegisterMappingID:      he.RegisterMappingID,
			DeviceName:             d.Name,
			RegisterName:           m.Name,
			PollIntervalSeconds:    he.PollIntervalSeconds,
			EffectivePollSeconds:   effPoll,
			RetentionDays:          he.RetentionDays,
			EffectiveRetentionDays: effRet,
			IsActive:               he.IsActive,
			EstimatedRawBytes:      rawB,
			EstimatedAggBytes:      aggB,
			EstimatedTotalBytes:    totB,
		})
	}

	sort.Slice(out.Entries, func(i, j int) bool {
		if out.Entries[i].IsActive != out.Entries[j].IsActive {
			return out.Entries[i].IsActive
		}
		return out.Entries[i].EstimatedTotalBytes > out.Entries[j].EstimatedTotalBytes
	})
	return out, nil
}

func (s *Service) GetTSDBUsage(ctx context.Context) (*internalclient.TSDBUsageReport, error) {
	if s.vk != nil {
		if cached, ok, err := valkey.GetJSON[internalclient.TSDBUsageReport](ctx, s.vk, valkey.KeyTSDBUsageCache()); err == nil && ok {
			return &cached, nil
		}
	}

	histStore := s.getHistoryStore()
	if histStore == nil {
		return &internalclient.TSDBUsageReport{
			Available:   false,
			Sites:       []internalclient.SiteTSDBUsage{},
			CollectedAt: time.Now().UTC(),
		}, nil
	}

	report, err := histStore.GetUsageReport(ctx)
	if err != nil {
		return nil, err
	}

	// Merge configured/active history_entries counts per site from OLTP.
	if s.db != nil {
		var entryCounts []struct {
			SiteID     uuid.UUID `bun:"site_id"`
			Configured int       `bun:"configured"`
			Active     int       `bun:"active"`
		}
		if err := s.db.NewSelect().
			Model((*models.HistoryEntry)(nil)).
			Column("site_id").
			ColumnExpr("COUNT(*)::int AS configured").
			ColumnExpr("COUNT(*) FILTER (WHERE is_active)::int AS active").
			Group("site_id").
			Scan(ctx, &entryCounts); err == nil {
			idxBySite := make(map[uuid.UUID]int, len(report.Sites))
			for i := range report.Sites {
				idxBySite[report.Sites[i].SiteID] = i
			}
			for _, ec := range entryCounts {
				if idx, ok := idxBySite[ec.SiteID]; ok {
					report.Sites[idx].ConfiguredSeries = ec.Configured
					report.Sites[idx].ActiveSeries = ec.Active
				} else {
					report.Sites = append(report.Sites, internalclient.SiteTSDBUsage{
						SiteID:           ec.SiteID,
						ConfiguredSeries: ec.Configured,
						ActiveSeries:     ec.Active,
					})
				}
			}
		}
	}

	sort.Slice(report.Sites, func(i, j int) bool {
		if report.Sites[i].EstimatedTotalBytes != report.Sites[j].EstimatedTotalBytes {
			return report.Sites[i].EstimatedTotalBytes > report.Sites[j].EstimatedTotalBytes
		}
		if report.Sites[i].RawSamples != report.Sites[j].RawSamples {
			return report.Sites[i].RawSamples > report.Sites[j].RawSamples
		}
		return report.Sites[i].ConfiguredSeries > report.Sites[j].ConfiguredSeries
	})

	if s.vk != nil {
		_ = s.vk.SetJSON(ctx, valkey.KeyTSDBUsageCache(), report, valkey.TTLTSDBUsageCache)
	}
	return report, nil
}
