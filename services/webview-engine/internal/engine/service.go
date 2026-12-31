package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/sitecache"
	"wiredeck/pkg/sitesweep"
	"wiredeck/pkg/valkey"
	"wiredeck/services/webview-engine/internal/alarm"
	"wiredeck/services/webview-engine/internal/history"
	"wiredeck/services/webview-engine/internal/importer"
	"wiredeck/services/webview-engine/internal/provider"
)

const (
	maxDevicesPerSite        = 100
	maxMappingsPerSite       = 2000
	maxDashboardsPerSite     = 50
	maxWidgetsPerDashboard   = 100
	maxAlarmRulesPerSite     = 200
	maxHistoryEntriesPerSite = 100
	MaxHistorySeries         = 20
	maxJSONFieldBytes        = 16 * 1024 // 16 KiB per JSONB layout/style/extra field
)

// WebviewLimits are the limits in force on a site: its own settings, or the defaults. Dashboards, tiles and
// alarm rules are fixed platform limits.
type WebviewLimits struct {
	MaxDevices              int `json:"maxDevices"`
	MaxRegisters            int `json:"maxRegisters"`
	MaxHistoryEntries       int `json:"maxHistoryEntries"`
	MaxDashboards           int `json:"maxDashboards"`
	MaxWidgetsPerDashboard  int `json:"maxWidgetsPerDashboard"`
	MaxAlarmRules           int `json:"maxAlarmRules"`
	MinHistoryPollSeconds   int `json:"minHistoryPollSeconds"`
	MaxHistoryRetentionDays int `json:"maxHistoryRetentionDays"`
}

func effectiveLimits(lim internalclient.SiteLimits) WebviewLimits {
	return WebviewLimits{
		MaxDevices:              effectiveMaxDevices(lim),
		MaxRegisters:            effectiveMaxMappings(lim),
		MaxHistoryEntries:       effectiveMaxHistoryEntries(lim),
		MaxDashboards:           maxDashboardsPerSite,
		MaxWidgetsPerDashboard:  maxWidgetsPerDashboard,
		MaxAlarmRules:           maxAlarmRulesPerSite,
		MinHistoryPollSeconds:   lim.EffectiveMinHistoryPollSeconds(),
		MaxHistoryRetentionDays: lim.EffectiveMaxHistoryRetentionDays(),
	}
}

// GetWebviewLimits returns the limits that creating entries on the site is checked against.
func (s *Service) GetWebviewLimits(siteID uuid.UUID) (WebviewLimits, error) {
	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return WebviewLimits{}, err
	}
	return effectiveLimits(lim), nil
}

func effectiveMaxDevices(lim internalclient.SiteLimits) int {
	if lim.MaxDevices != nil {
		return *lim.MaxDevices
	}
	return maxDevicesPerSite
}

func effectiveMaxMappings(lim internalclient.SiteLimits) int {
	if lim.MaxRegisters != nil {
		return *lim.MaxRegisters
	}
	return maxMappingsPerSite
}

func effectiveMaxHistoryEntries(lim internalclient.SiteLimits) int {
	if lim.MaxHistoryEntries != nil {
		return *lim.MaxHistoryEntries
	}
	return maxHistoryEntriesPerSite
}

func checkRemainingBatchQuota(used, limit, incoming int) (remaining int, ok bool) {
	remaining = max(0, limit-used)
	return remaining, incoming <= remaining
}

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
