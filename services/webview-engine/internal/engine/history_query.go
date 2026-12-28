package engine

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/services/webview-engine/internal/history"
	"wiredeck/services/webview-engine/internal/models"
)

type HistoryKeyInfo struct {
	EntryID             uuid.UUID `json:"entryId"`
	RegisterMappingID   uuid.UUID `json:"registerMappingId"`
	DeviceID            uuid.UUID `json:"deviceId"`
	DeviceName          string    `json:"deviceName"`
	Protocol            string    `json:"protocol"`
	RegisterName        string    `json:"registerName"`
	DataType            string    `json:"dataType"`
	Unit                string    `json:"unit"`
	Precision           int       `json:"precision"`
	PollIntervalSeconds int       `json:"pollIntervalSeconds"`
	RetentionDays       int       `json:"retentionDays"`
	IsActive            bool      `json:"isActive"`
}

type HistorySeries struct {
	RegisterMappingID uuid.UUID              `json:"registerMappingId"`
	DeviceName        string                 `json:"deviceName"`
	RegisterName      string                 `json:"registerName"`
	Unit              string                 `json:"unit"`
	Precision         int                    `json:"precision"`
	Points            []history.HistoryPoint `json:"points"`
}

type HistoryQueryResponse struct {
	Resolution string          `json:"resolution"`
	From       time.Time       `json:"from"`
	To         time.Time       `json:"to"`
	Series     []HistorySeries `json:"series"`
}

func (s *Service) ListHistoryKeys(ctx context.Context, siteID uuid.UUID) ([]HistoryKeyInfo, error) {
	entries, err := s.ListHistoryEntries(ctx, siteID)
	if err != nil {
		return nil, err
	}
	if len(entries) == 0 {
		return []HistoryKeyInfo{}, nil
	}
	mappings, err := s.ListMappings(ctx, siteID)
	if err != nil {
		return nil, err
	}
	devices, err := s.ListDevices(ctx, siteID)
	if err != nil {
		return nil, err
	}

	devByID := make(map[uuid.UUID]models.Device, len(devices))
	for _, d := range devices {
		devByID[d.ID] = d
	}
	mapByID := make(map[uuid.UUID]models.RegisterMapping, len(mappings))
	for _, m := range mappings {
		mapByID[m.ID] = m
	}

	out := make([]HistoryKeyInfo, 0, len(entries))
	for _, he := range entries {
		m, ok := mapByID[he.RegisterMappingID]
		if !ok {
			continue
		}
		dev := devByID[m.DeviceID]
		unit := ""
		prec := 0
		if u, ok := m.ProtocolAttributes["unit"].(string); ok {
			unit = strings.TrimSpace(u)
		}
		if p, ok := m.ProtocolAttributes["precision"].(float64); ok {
			prec = int(p)
		} else if p, ok := m.ProtocolAttributes["precision"].(int); ok {
			prec = p
		}
		if prec < -5 {
			prec = -5
		} else if prec > 5 {
			prec = 5
		}
		out = append(out, HistoryKeyInfo{
			EntryID:             he.ID,
			RegisterMappingID:   m.ID,
			DeviceID:            m.DeviceID,
			DeviceName:          dev.Name,
			Protocol:            dev.Protocol,
			RegisterName:        m.Name,
			DataType:            dataTypeOf(m),
			Unit:                unit,
			Precision:           prec,
			PollIntervalSeconds: he.PollIntervalSeconds,
			RetentionDays:       he.RetentionDays,
			IsActive:            he.IsActive,
		})
	}
	return out, nil
}

func (s *Service) QueryHistory(ctx context.Context, siteID uuid.UUID, mappingIDs []uuid.UUID, from, to time.Time) (*HistoryQueryResponse, error) {
	if len(uniqueUUIDs(mappingIDs)) > MaxHistorySeries {
		return nil, api.ValidationErrorf("at most %d series may be queried at once", MaxHistorySeries)
	}
	histStore := s.getHistoryStore()
	if histStore == nil {
		return nil, history.ErrHistoryUnavailable
	}
	from = from.UTC()
	to = to.UTC()
	if lim := s.siteLimits(siteID); lim.MaxHistoryRetentionDays != nil && *lim.MaxHistoryRetentionDays > 0 {
		earliest := time.Now().UTC().Add(-time.Duration(*lim.MaxHistoryRetentionDays) * 24 * time.Hour)
		if from.Before(earliest) {
			from = earliest
		}
	}
	keys, err := s.ListHistoryKeys(ctx, siteID)
	if err != nil {
		return nil, err
	}
	keyByMapping := make(map[uuid.UUID]HistoryKeyInfo, len(keys))
	for _, k := range keys {
		keyByMapping[k.RegisterMappingID] = k
	}

	// Only allow querying mappings that belong to this site
	validIDs := make([]uuid.UUID, 0, len(mappingIDs))
	seen := make(map[uuid.UUID]struct{}, len(mappingIDs))
	for _, id := range mappingIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		if _, ok := keyByMapping[id]; ok {
			seen[id] = struct{}{}
			validIDs = append(validIDs, id)
		}
	}

	if !to.After(from) {
		series := make([]HistorySeries, 0, len(validIDs))
		for _, id := range validIDs {
			k := keyByMapping[id]
			series = append(series, HistorySeries{
				RegisterMappingID: id,
				DeviceName:        k.DeviceName,
				RegisterName:      k.RegisterName,
				Unit:              k.Unit,
				Precision:         k.Precision,
				Points:            []history.HistoryPoint{},
			})
		}
		resName, _, _ := history.ChooseResolution(0, 0)
		return &HistoryQueryResponse{
			Resolution: resName,
			From:       from,
			To:         to,
			Series:     series,
		}, nil
	}

	res, err := histStore.Query(ctx, siteID, validIDs, from, to)
	if err != nil {
		return nil, err
	}

	series := make([]HistorySeries, 0, len(validIDs))
	for _, id := range validIDs {
		k := keyByMapping[id]
		pts := res.Series[id]
		if pts == nil {
			pts = []history.HistoryPoint{}
		}
		series = append(series, HistorySeries{
			RegisterMappingID: id,
			DeviceName:        k.DeviceName,
			RegisterName:      k.RegisterName,
			Unit:              k.Unit,
			Precision:         k.Precision,
			Points:            pts,
		})
	}
	return &HistoryQueryResponse{
		Resolution: res.Resolution,
		From:       from.UTC(),
		To:         to.UTC(),
		Series:     series,
	}, nil
}
