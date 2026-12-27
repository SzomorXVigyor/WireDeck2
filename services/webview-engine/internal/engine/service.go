package engine

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wdb "wiredeck/pkg/db"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
	"wiredeck/pkg/sitesweep"
	"wiredeck/pkg/valkey"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/webview-engine/internal/alarm"
	"wiredeck/services/webview-engine/internal/history"
	"wiredeck/services/webview-engine/internal/importer"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/provider"
)

const (
	maxDevicesPerSite        = 100
	maxMappingsPerSite       = 2000
	maxDashboardsPerSite     = 50
	maxWidgetsPerDashboard   = 100
	maxAlarmRulesPerSite     = 200
	maxHistoryEntriesPerSite = maxMappingsPerSite
	MaxHistorySeries         = 20
	maxJSONFieldBytes        = 16 * 1024 // 16 KiB per JSONB layout/style/extra field
)

var (
	ErrNotFound         = errors.New("not found")
	ErrConflict         = errors.New("entry already exists on this site")
	ErrHostOutOfSubnets = errors.New("device host IP is outside the site's allowed LAN subnets")
	ErrReadOnlyMapping  = errors.New("register mapping is read-only")
	ErrWriteForbidden   = errors.New("user does not have write permission on this site")
	// ErrSiteInactive maps to 409: an inactive site's runner is stopped, so writes are refused up front instead
	// of failing with a 502 after a tunnel dial timeout.
	ErrSiteInactive        = fmt.Errorf("%w: site is inactive, device writes are paused", ErrConflict)
	ErrInvalidTicket       = errors.New("invalid or expired WebSocket ticket")
	ErrForbidden           = errors.New("site WebView access denied")
	ErrQuotaExceeded       = errors.New("site quota exceeded")
	ErrLimitsUnavailable   = errors.New("site limits are temporarily unavailable, please retry")
	ErrDeviceCommunication = errors.New("failed to communicate with device")
	ErrRateLimited         = errors.New("too many requests")
	ErrMailerUnavailable   = errors.New("email notifications are not configured on this server")
)

type Service struct {
	reloadQueued atomic.Bool
	reloadRunMu  sync.Mutex
	db           *bun.DB
	providers    *provider.Registry
	importers    *importer.Registry
	cache        *sitecache.Cache
	hub          *TelemetryHub
	scheduler    *Scheduler
	histMu       sync.RWMutex
	// lastHistoryPrune is only touched by the hourly maintenance goroutine.
	lastHistoryPrune time.Time
	orphanSweep      sitesweep.Sweeper
	histStore        history.Store
	alarmEng         *alarm.Engine
	mailer           alarm.Mailer
	vk               *valkey.Client
	devDirectDial    bool

	testEmailMu   sync.Mutex
	testEmailLast map[string]time.Time

	writeRateMu    sync.Mutex
	writeRateTimes map[writeRateKey][]time.Time

	pulseWG     sync.WaitGroup
	pulseStopCh chan struct{}
	pulseOnce   sync.Once
}

func (s *Service) SetHistoryStore(store history.Store) {
	s.histMu.Lock()
	s.histStore = store
	s.histMu.Unlock()
}

func (s *Service) getHistoryStore() history.Store {
	s.histMu.RLock()
	st := s.histStore
	s.histMu.RUnlock()
	return st
}

func (s *Service) SetAlarmEngine(eng *alarm.Engine) {
	s.alarmEng = eng
}

func (s *Service) SetMailer(m alarm.Mailer) {
	s.mailer = m
}

func (s *Service) SetValkey(vk *valkey.Client) {
	s.vk = vk
}

// ResolveDeviceName looks up a device's display name for alarm email templates (best-effort, short timeout).
func (s *Service) ResolveDeviceName(deviceID uuid.UUID) string {
	if s.db == nil || deviceID == uuid.Nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var name string
	if err := s.db.NewSelect().Table("devices").Column("name").Where("id = ?", deviceID).Scan(ctx, &name); err != nil {
		return ""
	}
	return name
}

func NewService(
	db *bun.DB,
	providers *provider.Registry,
	cache *sitecache.Cache,
	hub *TelemetryHub,
	scheduler *Scheduler,
	devDirectDial bool,
) *Service {
	s := &Service{
		db:            db,
		providers:     providers,
		importers:     importer.NewDefaultRegistry(),
		cache:         cache,
		hub:           hub,
		scheduler:     scheduler,
		devDirectDial: devDirectDial,
		pulseStopCh:   make(chan struct{}),
	}
	if hub != nil && db != nil {
		hub.SetSiteMappingFilter(s.FilterSiteMappingIDs)
		hub.SetPortalMappingFilter(s.FilterPortalMappingIDs)
		hub.SetPortalAlarmProjector(s.ProjectAlarmForPortalWS)
	}
	if hub != nil && cache != nil {
		hub.SetAuthzRechecker(func(ctx context.Context, siteID, userID uuid.UUID) (AuthzRecheckResult, error) {
			res, err := cache.CheckAuthz(ctx, siteID, userID)
			if err != nil {
				return AuthzRecheckResult{}, err
			}
			isOp := res.IsPlatformAdmin || res.Role == "SITE_OPERATOR"
			hideOp := !isOp
			if isOp && res.Capabilities != nil {
				hideOp = false
			} else if res.Capabilities != nil && res.Capabilities.Alarms.HideOperatorIdentity {
				hideOp = true
			}
			return AuthzRecheckResult{
				Allowed:              res.Allowed && res.IsActive && res.WebviewEnabled,
				AllowedEndpoints:     append([]string(nil), res.AllowedEndpoints...),
				DisplayName:          res.DisplayName,
				HideOperatorIdentity: hideOp,
			}, nil
		})
	}
	return s
}

func validateJSONSize(v any, field string, maxBytes int) error {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return api.ValidationErrorf("invalid %s JSON payload", field)
	}
	if len(b) > maxBytes {
		return api.ValidationErrorf("%s exceeds maximum allowed size (%d bytes)", field, maxBytes)
	}
	return nil
}

// FilterSiteMappingIDs returns only the subset of ids that belong to siteID.
func (s *Service) FilterSiteMappingIDs(ctx context.Context, siteID uuid.UUID, ids []uuid.UUID) ([]uuid.UUID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	uniq := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		uniq = append(uniq, id)
	}
	var allowed []uuid.UUID
	if err := s.db.NewSelect().
		Table("register_mappings").
		Column("id").
		Where("site_id = ? AND id IN (?)", siteID, bun.List(uniq)).
		Scan(ctx, &allowed); err != nil {
		return nil, err
	}
	return allowed, nil
}

// reloadAsync refreshes scheduler config and alarm rules after a mutation. Bursts of mutations coalesce: at most one
// reload runs and one more is queued; the queued run starts after the current one and so sees every change.
// Failures are logged and retried by the scheduler's 30s and the alarm engine's 60s periodic reloads.
func (s *Service) reloadAsync() {
	if s.scheduler == nil && s.alarmEng == nil {
		return
	}
	if !s.reloadQueued.CompareAndSwap(false, true) {
		return
	}
	go func() {
		s.reloadRunMu.Lock()
		defer s.reloadRunMu.Unlock()
		s.reloadQueued.Store(false) // changes from here on queue another run
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s.scheduler != nil {
			if err := s.scheduler.ReloadConfig(ctx); err != nil {
				slog.Warn("scheduler_reload_after_change_failed", "error", err)
			}
		}
		if s.alarmEng != nil {
			if err := s.alarmEng.ReloadRules(ctx); err != nil {
				slog.Warn("alarm_reload_after_change_failed", "error", err)
			}
		}
	}()
}

// History entries (per-register key, poll interval, retention)

func (s *Service) ListHistoryEntries(ctx context.Context, siteID uuid.UUID) ([]models.HistoryEntry, error) {
	var list []models.HistoryEntry
	err := s.db.NewSelect().Model(&list).Where("site_id = ?", siteID).Order("created_at ASC").Scan(ctx)
	return list, err
}

func (s *Service) siteLimits(siteID uuid.UUID) internalclient.SiteLimits {
	if s.cache == nil {
		return internalclient.SiteLimits{}
	}
	return s.cache.GetSiteLimits(siteID)
}

// requireSiteLimits fails closed on mutating quota-enforced calls if limits have not yet been synced from core-iam.
func (s *Service) requireSiteLimits(siteID uuid.UUID) (internalclient.SiteLimits, error) {
	if s.cache == nil || s.devDirectDial {
		return internalclient.SiteLimits{}, nil
	}
	lim, ok := s.cache.GetSiteLimitsChecked(siteID)
	if !ok {
		return internalclient.SiteLimits{}, ErrLimitsUnavailable
	}
	return lim, nil
}

func (s *Service) CreateHistoryEntry(ctx context.Context, siteID, mappingID uuid.UUID, pollSec, retentionDays int) (*models.HistoryEntry, error) {
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}
	maxEntries := maxHistoryEntriesPerSite
	if lim.MaxRegisters != nil {
		maxEntries = *lim.MaxRegisters
	}
	if pollSec < 1 {
		pollSec = 60
		if lim.MinHistoryPollSeconds != nil && pollSec < *lim.MinHistoryPollSeconds {
			pollSec = *lim.MinHistoryPollSeconds
		}
	}
	if lim.MinHistoryPollSeconds != nil && pollSec < *lim.MinHistoryPollSeconds {
		return nil, fmt.Errorf("%w: minimum history poll interval for this site is %d seconds", ErrQuotaExceeded, *lim.MinHistoryPollSeconds)
	}
	if retentionDays < 1 {
		retentionDays = 30
		if lim.MaxHistoryRetentionDays != nil && retentionDays > *lim.MaxHistoryRetentionDays {
			retentionDays = *lim.MaxHistoryRetentionDays
		}
	}
	if lim.MaxHistoryRetentionDays != nil && retentionDays > *lim.MaxHistoryRetentionDays {
		return nil, fmt.Errorf("%w: maximum history retention for this site is %d days", ErrQuotaExceeded, *lim.MaxHistoryRetentionDays)
	}
	now := time.Now().UTC()
	he := &models.HistoryEntry{
		ID:                  uuid.New(),
		SiteID:              siteID,
		RegisterMappingID:   mappingID,
		PollIntervalSeconds: pollSec,
		RetentionDays:       retentionDays,
		IsActive:            true,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, siteID, "history_entries"); err != nil {
			return err
		}
		exists, err := tx.NewSelect().Model((*models.RegisterMapping)(nil)).
			Where("id = ? AND site_id = ?", mappingID, siteID).Exists(ctx)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		entryCount, err := tx.NewSelect().Model((*models.HistoryEntry)(nil)).Where("site_id = ?", siteID).Count(ctx)
		if err != nil {
			return err
		}
		if int(entryCount) >= maxEntries {
			return fmt.Errorf("%w: at most %d history entries per site", ErrQuotaExceeded, maxEntries)
		}
		if _, err := tx.NewInsert().Model(he).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.reloadAsync()
	return he, nil
}

func (s *Service) UpdateHistoryEntry(ctx context.Context, siteID, entryID uuid.UUID, pollSec *int, retentionDays *int, isActive *bool) (*models.HistoryEntry, error) {
	he := new(models.HistoryEntry)
	if err := s.db.NewSelect().Model(he).Where("id = ? AND site_id = ?", entryID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}
	if pollSec != nil {
		// Allow preserving an unchanged legacy interval (e.g. when pausing an older entry);
		// runtime clamping in the scheduler/ingester still enforces MinHistoryPollSeconds.
		if lim.MinHistoryPollSeconds != nil && *pollSec < *lim.MinHistoryPollSeconds && *pollSec != he.PollIntervalSeconds {
			return nil, fmt.Errorf("%w: minimum history poll interval for this site is %d seconds", ErrQuotaExceeded, *lim.MinHistoryPollSeconds)
		}
		he.PollIntervalSeconds = *pollSec
	}
	if retentionDays != nil {
		if lim.MaxHistoryRetentionDays != nil && *retentionDays > *lim.MaxHistoryRetentionDays && *retentionDays != he.RetentionDays {
			return nil, fmt.Errorf("%w: maximum history retention for this site is %d days", ErrQuotaExceeded, *lim.MaxHistoryRetentionDays)
		}
		he.RetentionDays = *retentionDays
	}
	if isActive != nil {
		he.IsActive = *isActive
	}
	he.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(he).WherePK().Exec(ctx); err != nil {
		return nil, err
	}
	s.reloadAsync()
	return he, nil
}

func (s *Service) DeleteHistoryEntry(ctx context.Context, siteID, entryID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.HistoryEntry)(nil)).
		Where("id = ? AND site_id = ?", entryID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	s.reloadAsync()
	return nil
}

// Devices CRUD

func (s *Service) ListDevices(ctx context.Context, siteID uuid.UUID) ([]models.Device, error) {
	var list []models.Device
	err := s.db.NewSelect().Model(&list).Where("site_id = ?", siteID).Order("name ASC").Scan(ctx)
	return list, err
}

type CreateDeviceInput struct {
	SiteID     uuid.UUID
	Name       string
	Host       string
	Port       int
	Protocol   string
	LanSubnets []string
}

func (s *Service) CreateDevice(ctx context.Context, in CreateDeviceInput) (*models.Device, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 100 {
		return nil, api.NewValidationError("device name must be between 1 and 100 characters")
	}
	host := strings.TrimSpace(in.Host)
	if _, err := netip.ParseAddr(host); err != nil {
		return nil, api.NewValidationError("host must be a valid IPv4 or IPv6 address")
	}
	if !s.devDirectDial && !wireguard.ContainsHost(host, in.LanSubnets) {
		return nil, ErrHostOutOfSubnets
	}
	proto := in.Protocol
	if proto == "" {
		proto = provider.ProtocolModbusTCP
	}
	if _, err := s.providers.Get(proto); err != nil {
		return nil, api.WrapValidationError(err)
	}
	port := in.Port
	if port == 0 {
		port = 502
	}
	if port < 1 || port > 65535 {
		return nil, api.NewValidationError("port must be between 1 and 65535")
	}
	if wireguard.IsMikroTikManagementPort(port) {
		return nil, api.NewValidationError("router management ports (21, 22, 23, 80, 443, 8291, 8728, 8729) are reserved and cannot be used as device ports")
	}
	lim, err := s.requireSiteLimits(in.SiteID)
	if err != nil {
		return nil, err
	}
	maxDevs := maxDevicesPerSite
	if lim.MaxDevices != nil {
		maxDevs = *lim.MaxDevices
	}
	now := time.Now().UTC()
	dev := &models.Device{
		ID:        uuid.New(),
		SiteID:    in.SiteID,
		Name:      name,
		Host:      host,
		Port:      port,
		Protocol:  proto,
		IsActive:  true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, in.SiteID, "devices"); err != nil {
			return err
		}
		devCount, err := tx.NewSelect().Model((*models.Device)(nil)).Where("site_id = ?", in.SiteID).Count(ctx)
		if err != nil {
			return err
		}
		if int(devCount) >= maxDevs {
			return fmt.Errorf("%w: device limit reached (%d/%d)", ErrQuotaExceeded, devCount, maxDevs)
		}
		if _, err := tx.NewInsert().Model(dev).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.reloadAsync()
	return dev, nil
}

type UpdateDeviceInput struct {
	Name       *string
	Host       *string
	Port       *int
	Protocol   *string
	IsActive   *bool
	LanSubnets []string
}

func (s *Service) UpdateDevice(ctx context.Context, siteID, deviceID uuid.UUID, in UpdateDeviceInput) (*models.Device, error) {
	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ? AND site_id = ?", deviceID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" || len(name) > 100 {
			return nil, api.NewValidationError("device name must be between 1 and 100 characters")
		}
		dev.Name = name
	}
	if in.Host != nil {
		h := strings.TrimSpace(*in.Host)
		if _, err := netip.ParseAddr(h); err != nil {
			return nil, api.NewValidationError("host must be a valid IPv4 or IPv6 address")
		}
		if !s.devDirectDial && !wireguard.ContainsHost(h, in.LanSubnets) {
			return nil, ErrHostOutOfSubnets
		}
		dev.Host = h
	}
	if in.Port != nil {
		if *in.Port < 1 || *in.Port > 65535 {
			return nil, api.NewValidationError("port must be between 1 and 65535")
		}
		if wireguard.IsMikroTikManagementPort(*in.Port) {
			return nil, api.NewValidationError("router management ports (21, 22, 23, 80, 443, 8291, 8728, 8729) are reserved and cannot be used as device ports")
		}
		dev.Port = *in.Port
	}
	if in.Protocol != nil {
		if _, err := s.providers.Get(*in.Protocol); err != nil {
			return nil, api.WrapValidationError(err)
		}
		dev.Protocol = *in.Protocol
	}
	if in.IsActive != nil {
		dev.IsActive = *in.IsActive
	}
	dev.UpdatedAt = time.Now().UTC()

	if _, err := s.db.NewUpdate().Model(dev).
		Column("name", "host", "port", "protocol", "is_active", "updated_at").
		WherePK().Exec(ctx); err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	s.reloadAsync()
	return dev, nil
}

func (s *Service) DeleteDevice(ctx context.Context, siteID, deviceID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.Device)(nil)).Where("id = ? AND site_id = ?", deviceID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	// Cascade delete sets alarm_events.rule_id = NULL; reload rules synchronously so orphaned ACTIVE alarms clear immediately.
	if s.alarmEng != nil {
		_ = s.alarmEng.ReloadRules(ctx)
	}
	s.reloadAsync()
	return nil
}

// Register mappings CRUD (protocolAttributes validated by provider)

func (s *Service) ListMappings(ctx context.Context, siteID uuid.UUID) ([]models.RegisterMapping, error) {
	var list []models.RegisterMapping
	err := s.db.NewSelect().Model(&list).Where("site_id = ?", siteID).Order("name ASC").Scan(ctx)
	return list, err
}

func (s *Service) CreateMapping(ctx context.Context, siteID, deviceID uuid.UUID, name string, rawAttrs map[string]any) (*models.RegisterMapping, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" || len(trimmedName) > 100 {
		return nil, api.NewValidationError("register name must be between 1 and 100 characters")
	}
	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ? AND site_id = ?", deviceID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	prov, err := s.providers.Get(dev.Protocol)
	if err != nil {
		return nil, api.WrapValidationError(err)
	}
	normAttrs, err := prov.ValidateAttributes(rawAttrs)
	if err != nil {
		return nil, api.WrapValidationError(err)
	}
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}
	maxRegs := maxMappingsPerSite
	if lim.MaxRegisters != nil {
		maxRegs = *lim.MaxRegisters
	}

	now := time.Now().UTC()
	m := &models.RegisterMapping{
		ID:                 uuid.New(),
		DeviceID:           deviceID,
		SiteID:             siteID,
		Name:               trimmedName,
		ProtocolAttributes: normAttrs,
		IsActive:           true,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, siteID, "mappings"); err != nil {
			return err
		}
		mapCount, err := tx.NewSelect().Model((*models.RegisterMapping)(nil)).Where("site_id = ?", siteID).Count(ctx)
		if err != nil {
			return err
		}
		if int(mapCount) >= maxRegs {
			return fmt.Errorf("%w: register limit reached (%d/%d)", ErrQuotaExceeded, mapCount, maxRegs)
		}
		if _, err := tx.NewInsert().Model(m).Exec(ctx); err != nil {
			if strings.Contains(err.Error(), "duplicate key") {
				return ErrConflict
			}
			return err
		}
		return nil
	}); err != nil {
		return nil, err
	}
	s.reloadAsync()
	return m, nil
}

type UpdateMappingInput struct {
	DeviceID           *uuid.UUID
	Name               *string
	ProtocolAttributes map[string]any
	IsActive           *bool
}

func (s *Service) UpdateMapping(ctx context.Context, siteID, mappingID uuid.UUID, in UpdateMappingInput) (*models.RegisterMapping, error) {
	m := new(models.RegisterMapping)
	if err := s.db.NewSelect().Model(m).Where("id = ? AND site_id = ?", mappingID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if in.DeviceID != nil {
		m.DeviceID = *in.DeviceID
	}
	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ? AND site_id = ?", m.DeviceID, siteID).Scan(ctx); err != nil {
		return nil, ErrNotFound
	}
	if in.Name != nil {
		trimmedName := strings.TrimSpace(*in.Name)
		if trimmedName == "" || len(trimmedName) > 100 {
			return nil, api.NewValidationError("register name must be between 1 and 100 characters")
		}
		m.Name = trimmedName
	}
	if in.ProtocolAttributes != nil {
		prov, err := s.providers.Get(dev.Protocol)
		if err != nil {
			return nil, api.WrapValidationError(err)
		}
		normAttrs, err := prov.ValidateAttributes(in.ProtocolAttributes)
		if err != nil {
			return nil, api.WrapValidationError(err)
		}
		m.ProtocolAttributes = normAttrs
	}
	if in.IsActive != nil {
		m.IsActive = *in.IsActive
	}
	m.UpdatedAt = time.Now().UTC()

	if _, err := s.db.NewUpdate().Model(m).
		Column("device_id", "name", "protocol_attributes", "is_active", "updated_at").
		WherePK().Exec(ctx); err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	s.reloadAsync()
	return m, nil
}

func (s *Service) DeleteMapping(ctx context.Context, siteID, mappingID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.RegisterMapping)(nil)).
		Where("id = ? AND site_id = ?", mappingID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	if s.alarmEng != nil {
		_ = s.alarmEng.ReloadRules(ctx)
	}
	s.reloadAsync()
	return nil
}

// TestRead performs a live single-register read via the device's protocol Provider.
func (s *Service) TestRead(ctx context.Context, siteID, mappingID uuid.UUID) (*ValueSample, error) {
	m := new(models.RegisterMapping)
	if err := s.db.NewSelect().Model(m).Where("id = ? AND site_id = ?", mappingID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ?", m.DeviceID).Scan(ctx); err != nil {
		return nil, ErrNotFound
	}
	prov, err := s.providers.Get(dev.Protocol)
	if err != nil {
		return nil, err
	}
	val, err := prov.ReadOne(ctx, *dev, *m)
	if err != nil {
		return &ValueSample{SiteID: siteID, MappingID: mappingID, Quality: QualityBad, Error: err.Error(), Timestamp: time.Now().UTC()}, nil
	}
	sample := ValueSample{SiteID: siteID, MappingID: mappingID, Value: &val, Quality: QualityGood, Timestamp: time.Now().UTC()}
	s.hub.Publish([]ValueSample{sample})
	return &sample, nil
}

// Dashboards and widgets CRUD and reorder

func (s *Service) ListDashboards(ctx context.Context, siteID uuid.UUID) ([]models.Dashboard, error) {
	var list []models.Dashboard
	err := s.db.NewSelect().Model(&list).
		Relation("Widgets", func(q *bun.SelectQuery) *bun.SelectQuery {
			return q.Order("sort_order ASC", "created_at ASC")
		}).
		Where("db.site_id = ? AND db.portal_id IS NULL", siteID).
		Order("db.sort_order ASC", "db.created_at ASC").
		Scan(ctx)
	return list, err
}

func (s *Service) CreateDashboard(ctx context.Context, siteID uuid.UUID, name string, isDefault bool, pollIntervalMs int, layout map[string]any) (*models.Dashboard, error) {
	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" || len(trimmedName) > 100 {
		return nil, api.NewValidationError("dashboard name must be between 1 and 100 characters")
	}
	if pollIntervalMs < 1000 {
		pollIntervalMs = 1000
	} else if pollIntervalMs > 60000 {
		pollIntervalMs = 60000
	}
	if layout == nil {
		layout = map[string]any{}
	}
	if err := validateJSONSize(layout, "layout", maxJSONFieldBytes); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	d := &models.Dashboard{
		ID:             uuid.New(),
		SiteID:         siteID,
		Name:           trimmedName,
		Layout:         layout,
		IsDefault:      isDefault,
		PollIntervalMs: pollIntervalMs,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, siteID, "dashboards"); err != nil {
			return err
		}
		cnt, err := tx.NewSelect().Model((*models.Dashboard)(nil)).Where("site_id = ? AND portal_id IS NULL", siteID).Count(ctx)
		if err != nil {
			return err
		}
		if cnt >= maxDashboardsPerSite {
			return fmt.Errorf("%w: at most %d dashboards per site", ErrQuotaExceeded, maxDashboardsPerSite)
		}
		d.SortOrder = int(cnt)
		if isDefault {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("is_default = FALSE, updated_at = ?", now).
				Where("site_id = ? AND portal_id IS NULL AND is_default = TRUE", siteID).
				Exec(ctx); err != nil {
				return err
			}
		}
		_, err = tx.NewInsert().Model(d).Exec(ctx)
		return err
	})
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	return d, nil
}

func (s *Service) UpdateDashboard(ctx context.Context, siteID, dashboardID uuid.UUID, name *string, isDefault *bool, sortOrder *int, pollIntervalMs *int, layout map[string]any) (*models.Dashboard, error) {
	d := new(models.Dashboard)
	if err := s.db.NewSelect().Model(d).Where("id = ? AND site_id = ? AND portal_id IS NULL", dashboardID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if name != nil {
		trimmedName := strings.TrimSpace(*name)
		if trimmedName == "" || len(trimmedName) > 100 {
			return nil, api.NewValidationError("dashboard name must be between 1 and 100 characters")
		}
		d.Name = trimmedName
	}
	if isDefault != nil {
		d.IsDefault = *isDefault
	}
	if sortOrder != nil {
		d.SortOrder = *sortOrder
	}
	if pollIntervalMs != nil {
		v := *pollIntervalMs
		if v < 1000 {
			v = 1000
		} else if v > 60000 {
			v = 60000
		}
		d.PollIntervalMs = v
	}
	if layout != nil {
		if err := validateJSONSize(layout, "layout", maxJSONFieldBytes); err != nil {
			return nil, err
		}
		d.Layout = layout
	}
	now := time.Now().UTC()
	d.UpdatedAt = now
	err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if isDefault != nil && *isDefault {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("is_default = FALSE, updated_at = ?", now).
				Where("site_id = ? AND portal_id IS NULL AND id <> ? AND is_default = TRUE", siteID, dashboardID).
				Exec(ctx); err != nil {
				return err
			}
		}
		_, err := tx.NewUpdate().Model(d).
			Column("name", "layout", "is_default", "sort_order", "poll_interval_ms", "updated_at").
			WherePK().Exec(ctx)
		return err
	})
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") {
			return nil, ErrConflict
		}
		return nil, err
	}
	return d, nil
}

func (s *Service) ReorderDashboards(ctx context.Context, siteID uuid.UUID, orderedIDs []uuid.UUID) error {
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()
		for idx, id := range orderedIDs {
			if _, err := tx.NewUpdate().Model((*models.Dashboard)(nil)).
				Set("sort_order = ?, updated_at = ?", idx, now).
				Where("id = ? AND site_id = ? AND portal_id IS NULL", id, siteID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) DeleteDashboard(ctx context.Context, siteID, dashboardID uuid.UUID) error {
	res, err := s.db.NewDelete().Model((*models.Dashboard)(nil)).
		Where("id = ? AND site_id = ? AND portal_id IS NULL", dashboardID, siteID).Exec(ctx)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func validateWidgetConfig(w *models.Widget) error {
	w.Name = strings.TrimSpace(w.Name)
	if w.Name == "" || len(w.Name) > 100 {
		return api.NewValidationError("tile title must be between 1 and 100 characters")
	}
	if err := validateJSONSize(w.Style, "style", maxJSONFieldBytes); err != nil {
		return err
	}
	if err := validateJSONSize(w.Extra, "extra", maxJSONFieldBytes); err != nil {
		return err
	}
	switch w.WidgetType {
	case "multistate_display", "multistate_selector":
		return validateMultiStateWidgetExtra(w.Extra)
	case "lamp", "display", "switch", "button", "number_input", "graph":
	default:
		return api.ValidationErrorf("tile %q has an unknown type %q", w.Name, w.WidgetType)
	}
	if w.WidgetType != "graph" || w.Extra == nil {
		return nil
	}
	if rawSeries, ok := w.Extra["series"]; ok && rawSeries != nil {
		list, ok := rawSeries.([]any)
		if !ok {
			return api.NewValidationError("graph series must be a list of registers")
		}
		if len(list) == 0 || len(list) > 5 {
			return api.NewValidationError("graph tile supports between 1 and 5 registers")
		}
		seen := make(map[string]struct{}, len(list))
		for _, item := range list {
			entry, ok := item.(map[string]any)
			if !ok {
				return api.NewValidationError("invalid graph series entry")
			}
			rawID, _ := entry["registerMappingId"].(string)
			rawID = strings.TrimSpace(rawID)
			if _, err := uuid.Parse(rawID); err != nil {
				return api.NewValidationError("each graph series must reference a valid register")
			}
			if _, dup := seen[rawID]; dup {
				return api.NewValidationError("duplicate registers are not allowed in the same graph tile")
			}
			seen[rawID] = struct{}{}
			if lbl, ok := entry["label"].(string); ok && len(strings.TrimSpace(lbl)) > 64 {
				return api.NewValidationError("graph series label must be 64 characters or fewer")
			}
			if u, ok := entry["unit"].(string); ok && len(strings.TrimSpace(u)) > 32 {
				return api.NewValidationError("graph series unit must be 32 characters or fewer")
			}
			if rawPrec, ok := entry["precision"]; ok && rawPrec != nil {
				if p, ok := rawPrec.(float64); !ok || math.Trunc(p) != p || p < -5 || p > 5 {
					return api.NewValidationError("graph series precision must be an integer between -5 and 5")
				}
			}
		}
	}
	if rawRange, ok := w.Extra["timeRange"].(string); ok && strings.TrimSpace(rawRange) != "" {
		switch strings.TrimSpace(rawRange) {
		case "5m", "15m", "1h", "6h", "24h", "7d":
		default:
			return api.NewValidationError("graph timeRange must be one of 5m, 15m, 1h, 6h, 24h, 7d")
		}
	}
	yMin, hasMin := w.Extra["yMin"].(float64)
	yMax, hasMax := w.Extra["yMax"].(float64)
	if hasMin && (math.IsNaN(yMin) || math.IsInf(yMin, 0)) {
		return api.NewValidationError("graph Y-axis min must be a finite number")
	}
	if hasMax && (math.IsNaN(yMax) || math.IsInf(yMax, 0)) {
		return api.NewValidationError("graph Y-axis max must be a finite number")
	}
	if hasMin && hasMax && yMin >= yMax {
		return api.NewValidationError("graph Y-axis min must be less than max")
	}
	return nil
}

const maxMultiStateEntries = 10

func isValidWidgetStateColor(raw string) bool {
	c := strings.TrimSpace(raw)
	if c == "" {
		return true
	}
	switch c {
	case "tile_accent", "default", "emerald", "sky", "amber", "rose", "slate", "indigo":
		return true
	}
	if len(c) != 7 || c[0] != '#' {
		return false
	}
	for i := 1; i < 7; i++ {
		ch := c[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

func toFiniteFloat64(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

func validateMultiStateWidgetExtra(extra map[string]any) error {
	if extra == nil {
		return api.NewValidationError("multistate tile requires between 1 and 10 states")
	}
	rawStates, ok := extra["states"]
	if !ok || rawStates == nil {
		return api.NewValidationError("multistate tile requires between 1 and 10 states")
	}
	list, ok := rawStates.([]any)
	if !ok {
		return api.NewValidationError("multistate states must be a list")
	}
	if len(list) == 0 || len(list) > maxMultiStateEntries {
		return api.NewValidationError(fmt.Sprintf("multistate tile supports between 1 and %d states", maxMultiStateEntries))
	}
	seenValues := make(map[float64]struct{}, len(list))
	for _, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			return api.NewValidationError("invalid multistate entry")
		}
		val, ok := toFiniteFloat64(entry["value"])
		if !ok {
			return api.NewValidationError("each state must define a finite numeric register value")
		}
		if val == 0 {
			val = 0 // normalize -0 to +0 for duplicate checks
		}
		if _, dup := seenValues[val]; dup {
			return api.NewValidationError("duplicate register values are not allowed in the same multistate tile")
		}
		seenValues[val] = struct{}{}

		text, ok := entry["text"].(string)
		if !ok {
			return api.NewValidationError("each state must define a non-empty text label")
		}
		trimmedText := strings.TrimSpace(text)
		if trimmedText == "" || utf8.RuneCountInString(trimmedText) > 64 {
			return api.NewValidationError("state text must be between 1 and 64 characters")
		}
		if rawColor, exists := entry["color"]; exists && rawColor != nil {
			colorStr, ok := rawColor.(string)
			if !ok || !isValidWidgetStateColor(colorStr) {
				return api.NewValidationError("state color must be a valid preset or #rrggbb hex value")
			}
		}
	}
	return nil
}

func collectWidgetMappingIDs(w *models.Widget) ([]uuid.UUID, error) {
	seen := make(map[uuid.UUID]struct{})
	var ids []uuid.UUID
	add := func(id uuid.UUID) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if w.RegisterMappingID != nil {
		add(*w.RegisterMappingID)
	}
	if w.Extra != nil {
		if rawSeries, ok := w.Extra["series"]; ok && rawSeries != nil {
			if list, ok := rawSeries.([]any); ok {
				for _, item := range list {
					if entry, ok := item.(map[string]any); ok {
						if rawID, ok := entry["registerMappingId"].(string); ok && strings.TrimSpace(rawID) != "" {
							parsed, err := uuid.Parse(strings.TrimSpace(rawID))
							if err != nil {
								return nil, api.NewValidationError("each graph series must reference a valid register")
							}
							add(parsed)
						}
					}
				}
			}
		}
	}
	return ids, nil
}

func (s *Service) validateWidgetMappingsBelongToSite(ctx context.Context, siteID uuid.UUID, w *models.Widget) error {
	ids, err := collectWidgetMappingIDs(w)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	allowed, err := s.FilterSiteMappingIDs(ctx, siteID, ids)
	if err != nil {
		return err
	}
	if len(allowed) != len(ids) {
		return api.NewValidationError("one or more referenced register mappings do not belong to this site")
	}
	return nil
}

func (s *Service) CreateWidget(ctx context.Context, siteID, dashboardID uuid.UUID, w *models.Widget) (*models.Widget, error) {
	w.ID = uuid.New()
	w.DashboardID = dashboardID
	if err := validateWidgetConfig(w); err != nil {
		return nil, err
	}
	if err := s.validateWidgetMappingsBelongToSite(ctx, siteID, w); err != nil {
		return nil, err
	}
	if w.Style == nil {
		w.Style = map[string]any{}
	}
	if w.Extra == nil {
		w.Extra = map[string]any{}
	}
	w.CreatedAt = time.Now().UTC()
	w.UpdatedAt = w.CreatedAt

	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if err := wdb.LockSiteQuota(ctx, tx, dashboardID, "widgets"); err != nil {
			return err
		}
		exists, err := tx.NewSelect().Model((*models.Dashboard)(nil)).
			Where("id = ? AND site_id = ?", dashboardID, siteID).Exists(ctx)
		if err != nil || !exists {
			return ErrNotFound
		}
		cnt, err := tx.NewSelect().Model((*models.Widget)(nil)).Where("dashboard_id = ?", dashboardID).Count(ctx)
		if err != nil {
			return err
		}
		if cnt >= maxWidgetsPerDashboard {
			return fmt.Errorf("%w: at most %d widgets per dashboard", ErrQuotaExceeded, maxWidgetsPerDashboard)
		}
		if w.SortOrder == 0 {
			w.SortOrder = int(cnt)
		}
		_, err = tx.NewInsert().Model(w).Exec(ctx)
		return err
	}); err != nil {
		return nil, err
	}
	return w, nil
}

func (s *Service) UpdateWidget(ctx context.Context, siteID, widgetID uuid.UUID, patch func(*models.Widget)) (*models.Widget, error) {
	w := new(models.Widget)
	err := s.db.NewSelect().Model(w).
		Join("JOIN dashboards AS d ON d.id = w.dashboard_id").
		Where("w.id = ? AND d.site_id = ?", widgetID, siteID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	patch(w)
	if err := validateWidgetConfig(w); err != nil {
		return nil, err
	}
	if err := s.validateWidgetMappingsBelongToSite(ctx, siteID, w); err != nil {
		return nil, err
	}
	w.UpdatedAt = time.Now().UTC()
	if _, err := s.db.NewUpdate().Model(w).
		Column("name", "widget_type", "register_mapping_id", "sort_order", "style", "extra", "updated_at").
		WherePK().Exec(ctx); err != nil {
		return nil, err
	}
	return w, nil
}

func (s *Service) ReorderWidgets(ctx context.Context, siteID, dashboardID uuid.UUID, orderedIDs []uuid.UUID) error {
	exists, err := s.db.NewSelect().Model((*models.Dashboard)(nil)).
		Where("id = ? AND site_id = ?", dashboardID, siteID).Exists(ctx)
	if err != nil || !exists {
		return ErrNotFound
	}
	return s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()
		for idx, id := range orderedIDs {
			if _, err := tx.NewUpdate().Model((*models.Widget)(nil)).
				Set("sort_order = ?, updated_at = ?", idx, now).
				Where("id = ? AND dashboard_id = ?", id, dashboardID).
				Exec(ctx); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Service) DeleteWidget(ctx context.Context, siteID, widgetID uuid.UUID) error {
	w := new(models.Widget)
	err := s.db.NewSelect().Model(w).
		Join("JOIN dashboards AS d ON d.id = w.dashboard_id").
		Where("w.id = ? AND d.site_id = ?", widgetID, siteID).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}
	_, err = s.db.NewDelete().Model((*models.Widget)(nil)).Where("id = ?", widgetID).Exec(ctx)
	return err
}

// REST register write with optional server-side button pulse reset (1 -> triggerTimeMs -> 0)

func (s *Service) WriteRegister(ctx context.Context, siteID, userID uuid.UUID, authz *internalclient.SiteAuthzResponse, mappingID uuid.UUID, value float64, pulseMs int) error {
	// Any member the route's authz check let through may write; only the mapping's own access mode limits it.
	if authz == nil {
		return ErrWriteForbidden
	}
	if !s.devDirectDial && !authz.IsActive {
		slog.Warn("register_write_audit", "user_id", userID, "site_id", siteID, "mapping_id", mappingID, "value", value, "result", "site_inactive")
		return ErrSiteInactive
	}
	if err := s.checkWriteRateLimit(siteID, userID, time.Now().UTC()); err != nil {
		return err
	}
	if pulseMs < 0 {
		pulseMs = 0
	} else if pulseMs > 60000 {
		pulseMs = 60000
	}

	m := new(models.RegisterMapping)
	if err := s.db.NewSelect().Model(m).Where("id = ? AND site_id = ? AND is_active = TRUE", mappingID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return err
	}

	unit, precision, dataType := extractMappingAuditMeta(m.ProtocolAttributes)
	var portalID *uuid.UUID
	if authz.ScopeType == "PORTAL" && authz.PortalID != nil {
		pid := *authz.PortalID
		portalID = &pid
	}
	// Platform Admin writes are intentionally excluded from site operator audit logs.
	shouldAudit := !authz.IsPlatformAdmin
	newAuditRow := func(auditID uuid.UUID, dev *models.Device, status string, writeErr error) *models.WebviewWriteAudit {
		mid := m.ID
		row := &models.WebviewWriteAudit{
			ID:                auditID,
			SiteID:            siteID,
			PortalID:          portalID,
			RegisterMappingID: &mid,
			RegisterName:      m.Name,
			Unit:              unit,
			Precision:         precision,
			DataType:          dataType,
			Value:             value,
			PulseMs:           pulseMs,
			Status:            status,
			ErrorMessage:      safeWriteAuditError(writeErr),
			UserID:            userID,
			UserRole:          authz.AuditRole(),
		}
		if dev != nil {
			did := dev.ID
			row.DeviceID = &did
			row.DeviceName = dev.Name
		}
		return row
	}

	if mode, _ := m.ProtocolAttributes["accessMode"].(string); mode == "READ" {
		if shouldAudit {
			s.recordWriteAudit(newAuditRow(uuid.New(), nil, models.WriteAuditStatusFailed, ErrReadOnlyMapping))
		}
		return ErrReadOnlyMapping
	}

	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ? AND is_active = TRUE", m.DeviceID).Scan(ctx); err != nil {
		return ErrNotFound
	}
	prov, err := s.providers.Get(dev.Protocol)
	if err != nil {
		return err
	}

	if err := prov.WriteOne(ctx, *dev, *m, value); err != nil {
		slog.Warn("register_write_audit", "user_id", userID, "site_id", siteID, "mapping_id", mappingID, "value", value, "result", "error", "error", err.Error())
		if api.IsValidationError(err) {
			if shouldAudit {
				s.recordWriteAudit(newAuditRow(uuid.New(), dev, models.WriteAuditStatusFailed, err))
			}
			return err
		}
		commErr := fmt.Errorf("%w: %v", ErrDeviceCommunication, err)
		if shouldAudit {
			s.recordWriteAudit(newAuditRow(uuid.New(), dev, models.WriteAuditStatusFailed, commErr))
		}
		return commErr
	}

	slog.Info("register_write_audit", "user_id", userID, "site_id", siteID, "mapping_id", mappingID, "value", value, "pulse_ms", pulseMs, "result", "ok")

	vCopy := value
	s.hub.Publish([]ValueSample{{
		SiteID:    siteID,
		MappingID: mappingID,
		Value:     &vCopy,
		Quality:   QualityGood,
		Timestamp: time.Now().UTC(),
	}})

	auditID := uuid.New()
	auditSaved := make(chan struct{})

	// Start the server-side pulse reset timer BEFORE saving the audit row so a slow DB insert
	// never extends how long the physical output stays active.
	if pulseMs > 0 {
		devCopy := *dev
		mapCopy := *m
		s.pulseWG.Add(1)
		go func() {
			defer s.pulseWG.Done()
			timer := time.NewTimer(time.Duration(pulseMs) * time.Millisecond)
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-s.pulseStopCh:
				// Service is shutting down: reset output to 0 immediately rather than leaving it latched at 1.
			}
			backoffs := []time.Duration{500 * time.Millisecond, 1 * time.Second}
			var lastErr error
			for attempt := 0; attempt <= len(backoffs); attempt++ {
				rctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				lastErr = prov.WriteOne(rctx, devCopy, mapCopy, 0)
				cancel()
				if lastErr == nil {
					slog.Info("register_write_audit", "user_id", userID, "site_id", siteID, "mapping_id", mappingID, "value", 0, "attempt", attempt+1, "result", "pulse_reset_ok")
					zero := 0.0
					s.hub.Publish([]ValueSample{{
						SiteID:    siteID,
						MappingID: mappingID,
						Value:     &zero,
						Quality:   QualityGood,
						Timestamp: time.Now().UTC(),
					}})
					return
				}
				slog.Warn("register_pulse_reset_attempt_failed", "site_id", siteID, "mapping_id", mappingID, "attempt", attempt+1, "error", lastErr.Error())
				if attempt < len(backoffs) {
					time.Sleep(backoffs[attempt])
				}
			}
			slog.Error("register_pulse_reset_failed_permanently", "site_id", siteID, "mapping_id", mappingID, "error", lastErr.Error())
			if shouldAudit {
				<-auditSaved
				s.markWriteAuditPulseFailed(auditID)
			}
		}()
	}

	if shouldAudit {
		s.recordWriteAudit(newAuditRow(auditID, dev, models.WriteAuditStatusOK, nil))
	}
	close(auditSaved)

	return nil
}

// WaitPulseResets signals any in-flight button pulse timers to immediately reset outputs to 0
// and waits for all reset writes to finish or ctx to expire during graceful shutdown.
func (s *Service) WaitPulseResets(ctx context.Context) {
	s.pulseOnce.Do(func() {
		if s.pulseStopCh != nil {
			close(s.pulseStopCh)
		}
	})
	done := make(chan struct{})
	go func() {
		s.pulseWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		slog.Warn("pulse_resets_shutdown_timeout")
	}
}

// WebSocket ticket prep (pre-upgrade auth)

func (s *Service) IssueWSTicket(scopeID, userID uuid.UUID, az *internalclient.SiteAuthzResponse) (string, time.Time, error) {
	physSiteID := scopeID
	t := WSTicket{
		UserID:  userID,
		SiteID:  physSiteID,
		ScopeID: scopeID,
	}
	if az != nil {
		if az.SiteID != uuid.Nil {
			t.SiteID = az.SiteID
		}
		if az.ScopeType == "PORTAL" && az.PortalID != nil {
			pid := *az.PortalID
			t.PortalID = &pid
			t.AllowedEndpoints = append([]string(nil), az.AllowedEndpoints...)
			t.DisplayName = az.DisplayName
			if az.Capabilities != nil {
				t.HideOperatorIdentity = az.Capabilities.Alarms.HideOperatorIdentity
			}
		}
	}
	return s.hub.IssueScopedTicket(t)
}

func (s *Service) PrepareWS(ctx context.Context, rawTicket string) (WSTicket, error) {
	ticket, err := s.hub.ConsumeTicket(rawTicket)
	if err != nil {
		return WSTicket{}, ErrInvalidTicket
	}
	scopeID := ticket.ScopeID
	if scopeID == uuid.Nil {
		scopeID = ticket.SiteID
	}
	authz, err := s.cache.CheckAuthz(ctx, scopeID, ticket.UserID)
	if err != nil || !authz.Allowed || !authz.WebviewEnabled || (!s.devDirectDial && !authz.IsActive) {
		return WSTicket{}, ErrForbidden
	}
	if authz.ScopeType == "PORTAL" && authz.PortalID != nil {
		pid := *authz.PortalID
		ticket.SiteID = authz.SiteID
		ticket.ScopeID = pid
		ticket.PortalID = &pid
		ticket.AllowedEndpoints = append([]string(nil), authz.AllowedEndpoints...)
		ticket.DisplayName = authz.DisplayName
		isOp := authz.IsPlatformAdmin || authz.Role == "SITE_OPERATOR"
		ticket.HideOperatorIdentity = !isOp
		if !isOp && authz.Capabilities != nil && authz.Capabilities.Alarms.HideOperatorIdentity {
			ticket.HideOperatorIdentity = true
		}
	}
	return ticket, nil
}

// Lifecycle drain, member revocation, and site deletion

func (s *Service) DrainSite(siteID uuid.UUID) {
	s.providers.DrainSite(siteID)
	s.hub.DisconnectSite(siteID)
}

// HandleMemberRemoved immediately disconnects the user's active telemetry WebSockets on that site.
func (s *Service) HandleMemberRemoved(siteID, userID uuid.UUID) {
	if s.hub != nil {
		s.hub.DisconnectUserSite(siteID, userID)
	}
}

// HandleUserRevoked disconnects all of the user's active telemetry WebSockets.
func (s *Service) HandleUserRevoked(userID uuid.UUID) {
	if s.hub != nil {
		s.hub.DisconnectUser(userID)
	}
}

func (s *Service) DeleteSiteData(ctx context.Context, siteID uuid.UUID) error {
	s.DrainSite(siteID)
	if s.alarmEng != nil {
		s.alarmEng.PurgeSiteMemory(siteID)
		s.alarmEng.DeleteSitePendingStates(ctx, siteID)
	}
	if s.db != nil {
		if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
			for _, model := range []any{
				(*models.WebviewWriteAudit)(nil),
				(*models.AlarmEvent)(nil),
				(*models.AlarmRule)(nil),
				(*models.HistoryEntry)(nil),
				(*models.Dashboard)(nil),
				(*models.Device)(nil),
			} {
				if _, err := tx.NewDelete().Model(model).Where("site_id = ?", siteID).Exec(ctx); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("delete site OLTP data: %w", err)
		}
	}
	if histStore := s.getHistoryStore(); histStore != nil {
		if err := histStore.DeleteSiteHistory(ctx, siteID); err != nil {
			slog.Warn("delete_site_tsdb_history_failed", "site_id", siteID, "error", err)
			return fmt.Errorf("delete site TSDB history: %w", err)
		}
	}
	if s.vk != nil {
		_ = s.vk.Del(ctx,
			valkey.KeyTSDBUsageCache(),
			valkey.KeyWebviewLatest(siteID),
			valkey.KeyWebviewRuntime(siteID),
		)
	}
	s.reloadAsync()
	return nil
}

// SweepOrphanedSites removes residual OLTP and TSDB data for sites that no longer exist in core-iam
// (e.g. if a previous site-delete hook failed while webview-engine or TSDB was temporarily down).
// SweepOrphanedSites deletes local data of sites core-iam no longer knows (known comes from the last successful
// runtime-state sync), covering a site-delete cleanup call that never arrived.
func (s *Service) SweepOrphanedSites(ctx context.Context, known map[uuid.UUID]struct{}) {
	if s.db == nil {
		return
	}
	var localIDs []uuid.UUID
	if err := s.db.NewRaw(`
		SELECT DISTINCT site_id FROM devices
		UNION
		SELECT DISTINCT site_id FROM dashboards
		UNION
		SELECT DISTINCT site_id FROM alarm_rules
		UNION
		SELECT DISTINCT site_id FROM alarm_events
		UNION
		SELECT DISTINCT site_id FROM history_entries
		UNION
		SELECT DISTINCT site_id FROM webview_write_audits
	`).Scan(ctx, &localIDs); err != nil {
		slog.Warn("orphan_site_sweep_query_failed", "error", err)
		return
	}
	if histStore := s.getHistoryStore(); histStore != nil {
		if report, err := histStore.GetUsageReport(ctx); err == nil && report != nil {
			for _, st := range report.Sites {
				localIDs = append(localIDs, st.SiteID)
			}
		}
	}
	s.orphanSweep.Run(ctx, known, localIDs, s.DeleteSiteData)
}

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
	AllocatedBytes          int64                         `json:"allocatedBytes"`
	MaxStorageBytes         *int64                        `json:"maxStorageBytes,omitempty"`
	TotalRegisters          int                           `json:"totalRegisters"`
	MaxRegisters            *int                          `json:"maxRegisters,omitempty"`
	EffectiveMaxRegisters   int                           `json:"effectiveMaxRegisters"`
	TotalDevices            int                           `json:"totalDevices"`
	MaxDevices              int                           `json:"maxDevices"`
	TotalDashboards         int                           `json:"totalDashboards"`
	MaxDashboards           int                           `json:"maxDashboards"`
	TotalAlarmRules         int                           `json:"totalAlarmRules"`
	MaxAlarmRules           int                           `json:"maxAlarmRules"`
	ActiveHistoryEntries    int                           `json:"activeHistoryEntries"`
	TotalHistoryEntries     int                           `json:"totalHistoryEntries"`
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
	effMaxRegs := maxMappingsPerSite
	effMaxHist := maxHistoryEntriesPerSite
	effMaxDevs := maxDevicesPerSite
	if lim.MaxRegisters != nil {
		effMaxRegs = *lim.MaxRegisters
		effMaxHist = *lim.MaxRegisters
	}
	if lim.MaxDevices != nil {
		effMaxDevs = *lim.MaxDevices
	}
	out := &SiteStorageMetrics{
		MaxRegisters:            lim.MaxRegisters,
		EffectiveMaxRegisters:   effMaxRegs,
		MaxDevices:              effMaxDevs,
		MaxDashboards:           maxDashboardsPerSite,
		MaxAlarmRules:           maxAlarmRulesPerSite,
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

	dashCount, err := s.db.NewSelect().Model((*models.Dashboard)(nil)).Where("site_id = ? AND portal_id IS NULL", siteID).Count(ctx)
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
		if err := s.db.NewRaw(`
			SELECT
				site_id,
				COUNT(*)::int AS configured,
				COUNT(*) FILTER (WHERE is_active)::int AS active
			FROM history_entries
			GROUP BY site_id
		`).Scan(ctx, &entryCounts); err == nil {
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

// History query and per-entry retention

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

func dedupeUUIDs(ids []uuid.UUID) []uuid.UUID {
	if len(ids) <= 1 {
		return ids
	}
	out := make([]uuid.UUID, 0, len(ids))
	seen := make(map[uuid.UUID]struct{}, len(ids))
	for _, id := range ids {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func (s *Service) QueryHistory(ctx context.Context, siteID uuid.UUID, mappingIDs []uuid.UUID, from, to time.Time) (*HistoryQueryResponse, error) {
	if len(dedupeUUIDs(mappingIDs)) > MaxHistorySeries {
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

// alarmEventRetention is how long CLEARED alarm events are kept; ACTIVE events are never purged.
const alarmEventRetention = 365 * 24 * time.Hour

// PurgeOldAlarmEvents deletes CLEARED alarm events triggered more than alarmEventRetention ago.
func (s *Service) PurgeOldAlarmEvents(ctx context.Context) {
	if s.db == nil {
		return
	}
	res, err := s.db.NewDelete().Model((*models.AlarmEvent)(nil)).
		Where("state = ? AND triggered_at < ?", models.AlarmStateCleared, time.Now().UTC().Add(-alarmEventRetention)).
		Exec(ctx)
	if err != nil {
		slog.Warn("alarm_event_retention_purge_failed", "error", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		slog.Info("alarm_event_retention_purged", "deleted", n)
	}
}

// Per-entry history retention is enforced loosely: deletes on compressed chunks cost CPU and I/O, storage is cheap.
// Pruning runs weekly, batches every entry with the same retention into one statement per table, and keeps a week
// of slack so each chunk is touched about once. Data lives 7-14 days past its retention.
const (
	historyPruneEvery = 7 * 24 * time.Hour
	historyPruneSlack = 7 * 24 * time.Hour
)

type historyPrune struct {
	cutoff     time.Time
	mappingIDs []uuid.UUID
	raw        bool // raw rows too; from RawRetention on, the global raw policy is already at least as strict
}

// planHistoryPrunes groups entries by retention. Entries at or beyond the global aggregate retention need nothing.
func planHistoryPrunes(entries []models.HistoryEntry, now time.Time) []historyPrune {
	byDays := make(map[int][]uuid.UUID)
	for _, he := range entries {
		keep := time.Duration(he.RetentionDays) * 24 * time.Hour
		if keep >= history.AggregateRetention {
			continue
		}
		byDays[he.RetentionDays] = append(byDays[he.RetentionDays], he.RegisterMappingID)
	}
	days := make([]int, 0, len(byDays))
	for d := range byDays {
		days = append(days, d)
	}
	slices.Sort(days)
	plan := make([]historyPrune, 0, len(days))
	for _, d := range days {
		keep := time.Duration(d) * 24 * time.Hour
		plan = append(plan, historyPrune{
			cutoff:     now.UTC().Add(-keep - historyPruneSlack).Truncate(24 * time.Hour),
			mappingIDs: byDays[d],
			raw:        keep < history.RawRetention,
		})
	}
	return plan
}

// PruneExpiredHistory is called hourly but only does work once per historyPruneEvery (and once after a restart).
func (s *Service) PruneExpiredHistory(ctx context.Context) {
	histStore := s.getHistoryStore()
	if histStore == nil || s.db == nil {
		return
	}
	if !s.lastHistoryPrune.IsZero() && time.Since(s.lastHistoryPrune) < historyPruneEvery {
		return
	}
	var entries []models.HistoryEntry
	if err := s.db.NewSelect().Model(&entries).Column("site_id", "register_mapping_id", "retention_days").Scan(ctx); err != nil {
		slog.Warn("history_prune_list_failed", "error", err)
		return
	}
	// A site's history retention limit caps the retention of each of its entries.
	for i := range entries {
		if lim := s.siteLimits(entries[i].SiteID); lim.MaxHistoryRetentionDays != nil && *lim.MaxHistoryRetentionDays > 0 && *lim.MaxHistoryRetentionDays < entries[i].RetentionDays {
			entries[i].RetentionDays = *lim.MaxHistoryRetentionDays
		}
	}
	s.lastHistoryPrune = time.Now()
	for _, p := range planHistoryPrunes(entries, time.Now()) {
		if err := histStore.PruneMappingsBefore(ctx, p.mappingIDs, p.cutoff, p.raw); err != nil {
			slog.Warn("history_prune_failed", "cutoff", p.cutoff, "mappings", len(p.mappingIDs), "error", err)
			continue
		}
		slog.Info("history_pruned", "cutoff", p.cutoff, "mappings", len(p.mappingIDs), "raw", p.raw)
	}
}

// dataTypeOf returns the normalized dataType stored in a mapping's protocol attributes.
func dataTypeOf(m models.RegisterMapping) string {
	dt, _ := m.ProtocolAttributes["dataType"].(string)
	return dt
}
