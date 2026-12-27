package service

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/internalclient"
	"wiredeck/pkg/valkey"
	"wiredeck/services/core-iam/internal/models"
)

type ActiveVncSessionView struct {
	valkey.VncActiveSession
	UserEmail string `json:"userEmail,omitempty"`
}

type SiteCacheMetrics struct {
	WebviewSampleCount    int   `json:"webviewSampleCount"`
	GoodSamples           int   `json:"goodSamples"`
	StaleSamples          int   `json:"staleSamples"`
	BadSamples            int   `json:"badSamples"`
	SampleCacheTTLSeconds int64 `json:"sampleCacheTtlSeconds"`
	AuthzCacheEntries     int   `json:"authzCacheEntries"`
}

type SiteTSDBMetrics struct {
	Available          bool  `json:"available"`
	DatabaseBytes      int64 `json:"databaseBytes"`
	TrackedTablesBytes int64 `json:"trackedTablesBytes"`
	internalclient.SiteTSDBUsage
}

type SiteRuntimeMetrics struct {
	Site              models.Site                 `json:"-"`
	Webview           *valkey.WebviewRuntime      `json:"webview,omitempty"`
	Cache             SiteCacheMetrics            `json:"cache"`
	TSDB              *SiteTSDBMetrics            `json:"tsdb,omitempty"`
	VncActiveSessions []ActiveVncSessionView      `json:"vncActiveSessions"`
	PendingAlarms     []valkey.AlarmPendingRecord `json:"pendingAlarms"`
	CollectedAt       time.Time                   `json:"collectedAt"`
}

// GetTSDBUsage returns per-site TimescaleDB storage and sample usage (Platform Admin).
// Reads directly from the shared 60s Valkey cache when warm, falling back to webview-engine internal API.
func (s *IAMService) GetTSDBUsage(ctx context.Context) (*internalclient.TSDBUsageReport, error) {
	if s.vk != nil {
		if cached, ok, err := valkey.GetJSON[internalclient.TSDBUsageReport](ctx, s.vk, valkey.KeyTSDBUsageCache()); err == nil && ok {
			return &cached, nil
		}
	}
	if s.webview == nil || s.webview.BaseURL == "" {
		return &internalclient.TSDBUsageReport{
			Available:   false,
			Sites:       []internalclient.SiteTSDBUsage{},
			CollectedAt: time.Now().UTC(),
		}, nil
	}
	var report internalclient.TSDBUsageReport
	if _, err := s.webview.DoJSON(ctx, http.MethodGet, "/internal/history/usage", nil, &report); err != nil {
		return nil, err
	}
	if report.Sites == nil {
		report.Sites = []internalclient.SiteTSDBUsage{}
	}
	return &report, nil
}

// GetSiteRuntimeMetrics aggregates application-level Valkey runtime telemetry for a single site (Platform Admin).
func (s *IAMService) GetSiteRuntimeMetrics(ctx context.Context, siteID uuid.UUID) (*SiteRuntimeMetrics, error) {
	site, err := s.GetSiteByID(ctx, siteID)
	if err != nil {
		return nil, err
	}

	out := &SiteRuntimeMetrics{
		Site: *site,
		Cache: SiteCacheMetrics{
			SampleCacheTTLSeconds: -2,
		},
		VncActiveSessions: []ActiveVncSessionView{},
		PendingAlarms:     []valkey.AlarmPendingRecord{},
		CollectedAt:       time.Now().UTC(),
	}

	if s.vk == nil {
		return out, nil
	}

	userIDSet := make(map[uuid.UUID]struct{})

	if wv, ok, err := valkey.GetJSON[valkey.WebviewRuntime](ctx, s.vk, valkey.KeyWebviewRuntime(siteID)); err == nil && ok {
		for _, sess := range wv.Sessions {
			userIDSet[sess.UserID] = struct{}{}
		}
		out.Webview = &wv
	}

	if sampleMap, err := valkey.HGetAllJSON[valkey.CachedSample](ctx, s.vk, valkey.KeyWebviewLatest(siteID)); err == nil && len(sampleMap) > 0 {
		out.Cache.WebviewSampleCount = len(sampleMap)
		for _, sm := range sampleMap {
			switch sm.Quality {
			case "GOOD":
				out.Cache.GoodSamples++
			case "STALE":
				out.Cache.StaleSamples++
			default:
				out.Cache.BadSamples++
			}
		}
	}
	if ttl, err := s.vk.TTLSeconds(ctx, valkey.KeyWebviewLatest(siteID)); err == nil {
		out.Cache.SampleCacheTTLSeconds = ttl
	}
	if authzCount, err := s.vk.CountByPrefix(ctx, valkey.PrefixAuthzSite(siteID)); err == nil {
		out.Cache.AuthzCacheEntries = authzCount
	}

	var vncRaw []valkey.VncActiveSession
	if sessMap, err := valkey.HGetAllJSON[valkey.VncActiveSession](ctx, s.vk, valkey.KeyVncActiveSessions(siteID)); err == nil && len(sessMap) > 0 {
		for _, sess := range sessMap {
			userIDSet[sess.UserID] = struct{}{}
			vncRaw = append(vncRaw, sess)
		}
	}

	// Resolve user emails once across both WebView WS sessions and active VNC sessions.
	userEmails := make(map[uuid.UUID]string, len(userIDSet))
	if len(userIDSet) > 0 {
		ids := make([]uuid.UUID, 0, len(userIDSet))
		for uid := range userIDSet {
			ids = append(ids, uid)
		}
		var users []models.User
		if err := s.db.NewSelect().Model(&users).Column("id", "email").Where("id IN (?)", bun.List(ids)).Scan(ctx); err == nil {
			for _, u := range users {
				userEmails[u.ID] = u.Email
			}
		}
	}

	if out.Webview != nil {
		for i := range out.Webview.Sessions {
			out.Webview.Sessions[i].UserEmail = userEmails[out.Webview.Sessions[i].UserID]
		}
	}
	for _, sess := range vncRaw {
		out.VncActiveSessions = append(out.VncActiveSessions, ActiveVncSessionView{
			VncActiveSession: sess,
			UserEmail:        userEmails[sess.UserID],
		})
	}

	if pendMap, err := valkey.HGetAllJSON[valkey.AlarmPendingRecord](ctx, s.vk, valkey.KeyAlarmPending()); err == nil {
		for _, rec := range pendMap {
			if rec.SiteID == siteID {
				out.PendingAlarms = append(out.PendingAlarms, rec)
			}
		}
	}

	if report, err := s.GetTSDBUsage(ctx); err == nil && report != nil {
		siteTSDB := &SiteTSDBMetrics{
			Available:          report.Available,
			DatabaseBytes:      report.DatabaseBytes,
			TrackedTablesBytes: report.TrackedTablesBytes,
			SiteTSDBUsage: internalclient.SiteTSDBUsage{
				SiteID: siteID,
			},
		}
		for _, item := range report.Sites {
			if item.SiteID == siteID {
				siteTSDB.SiteTSDBUsage = item
				break
			}
		}
		out.TSDB = siteTSDB
	}

	return out, nil
}
