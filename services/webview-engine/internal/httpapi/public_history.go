package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/pkg/sitecache"
	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/models"
)

// registerHistoryRoutes adds the site limits, storage metrics, the write audit trail and history entries (Site Operator).
func registerHistoryRoutes(opGroup huma.API, svc *engine.Service, cache *sitecache.Cache) {
	// Limits in force on the site. The UI disables its add buttons with them. Cheap, unlike the storage metrics.
	type WebviewLimitsOutput struct {
		Body engine.WebviewLimits
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorGetLimits",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/limits",
		Summary:     "Get the WebView limits in force on a site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*WebviewLimitsOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, mapError(engine.ErrForbidden)
		}
		limits, err := svc.GetWebviewLimits(physSiteID)
		if err != nil {
			return nil, mapError(err)
		}
		return &WebviewLimitsOutput{Body: limits}, nil
	})

	// Site history storage metrics (used, projected steady-state allocation, configured limits)
	type SiteStorageMetricsOutput struct {
		Body engine.SiteStorageMetrics
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorGetStorageMetrics",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/storage-metrics",
		Summary:     "Get site history storage usage, projected allocation, and quota limits (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*SiteStorageMetricsOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, mapError(engine.ErrForbidden)
		}
		metrics, err := svc.GetSiteStorageMetrics(ctx, physSiteID)
		if err != nil {
			return nil, mapError(err)
		}
		return &SiteStorageMetricsOutput{Body: *metrics}, nil
	})

	// Operational WebView write audit trail (Site Member & Site Operator register writes)
	type WriteAuditDTO struct {
		ID                uuid.UUID  `json:"id"`
		SiteID            uuid.UUID  `json:"siteId"`
		DeviceID          *uuid.UUID `json:"deviceId,omitempty"`
		DeviceName        string     `json:"deviceName"`
		RegisterMappingID *uuid.UUID `json:"registerMappingId,omitempty"`
		RegisterName      string     `json:"registerName"`
		Unit              string     `json:"unit,omitempty"`
		Precision         int        `json:"precision"`
		DataType          string     `json:"dataType,omitempty"`
		Value             float64    `json:"value"`
		PulseMs           int        `json:"pulseMs,omitempty"`
		Status            string     `json:"status"`
		ErrorMessage      string     `json:"errorMessage,omitempty"`
		UserID            uuid.UUID  `json:"userId"`
		UserEmail         string     `json:"userEmail,omitempty"`
		UserRole          string     `json:"userRole,omitempty"`
		CreatedAt         time.Time  `json:"createdAt"`
	}
	type ListWriteAuditsInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Limit  int       `query:"limit" minimum:"0" maximum:"200"`
		Before string    `query:"before" doc:"Optional RFC3339 cursor timestamp (returns writes created before this timestamp)"`
		Role   string    `query:"role" enum:",SITE_MEMBER,SITE_OPERATOR"`
		Q      string    `query:"q" maxLength:"120"`
	}
	type ListWriteAuditsOutput struct {
		Body struct {
			Entries       []WriteAuditDTO `json:"entries"`
			UsersResolved bool            `json:"usersResolved"`
			HasMore       bool            `json:"hasMore"`
			NextBefore    *time.Time      `json:"nextBefore,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListWriteAudits",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/write-audits",
		Summary:     "List recent operational WebView register writes for this site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ListWriteAuditsInput) (*ListWriteAuditsOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var before *time.Time
		if rawBefore := strings.TrimSpace(in.Before); rawBefore != "" {
			parsed, err := time.Parse(time.RFC3339Nano, rawBefore)
			if err != nil {
				return nil, huma.Error400BadRequest("invalid before timestamp (RFC3339 required)")
			}
			u := parsed.UTC()
			before = &u
		}
		var matchingUserIDs []uuid.UUID
		emailSearchFailed := false
		if q := strings.TrimSpace(in.Q); q != "" && cache != nil {
			if ids, err := cache.SearchUserIDsByEmail(ctx, q); err == nil {
				matchingUserIDs = ids
			} else {
				emailSearchFailed = true
				slog.Warn("webview_write_audits_user_search_failed", "site_id", physSiteID, "error", err)
			}
		}
		rows, hasMore, err := svc.ListWriteAudits(ctx, engine.ListWriteAuditsFilter{
			SiteID:          physSiteID,
			PortalID:        portalID,
			Role:            in.Role,
			Query:           in.Q,
			MatchingUserIDs: matchingUserIDs,
			Before:          before,
			Limit:           in.Limit,
		})
		if err != nil {
			return nil, mapError(err)
		}
		userIDs := make([]uuid.UUID, 0, len(rows))
		for _, r := range rows {
			userIDs = append(userIDs, r.UserID)
		}
		emails, lookupResolved := svc.LookupUserEmails(ctx, userIDs)
		out := &ListWriteAuditsOutput{}
		out.Body.UsersResolved = !emailSearchFailed && lookupResolved
		out.Body.HasMore = hasMore
		if hasMore && len(rows) > 0 {
			nb := rows[len(rows)-1].CreatedAt.UTC()
			out.Body.NextBefore = &nb
		}
		out.Body.Entries = make([]WriteAuditDTO, len(rows))
		for i, r := range rows {
			out.Body.Entries[i] = WriteAuditDTO{
				ID:                r.ID,
				SiteID:            r.SiteID,
				DeviceID:          r.DeviceID,
				DeviceName:        r.DeviceName,
				RegisterMappingID: r.RegisterMappingID,
				RegisterName:      r.RegisterName,
				Unit:              r.Unit,
				Precision:         r.Precision,
				DataType:          r.DataType,
				Value:             r.Value,
				PulseMs:           r.PulseMs,
				Status:            r.Status,
				ErrorMessage:      r.ErrorMessage,
				UserID:            r.UserID,
				UserEmail:         emails[r.UserID],
				UserRole:          r.UserRole,
				CreatedAt:         r.CreatedAt,
			}
		}
		return out, nil
	})

	// History entries (selected keys, poll interval, retention)
	type ListHistoryEntriesOutput struct {
		Body struct {
			Entries []HistoryEntryDTO `json:"entries"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListHistoryEntries",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/history-entries",
		Summary:     "List selected register history storage entries (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListHistoryEntriesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.HistoryEntry
		var err error
		if portalID != nil {
			res, rErr := svc.ListPortalLinkedResources(ctx, physSiteID, *portalID, subnets)
			if rErr != nil {
				return nil, mapError(rErr)
			}
			list = res.HistoryEntries
		} else {
			list, err = svc.ListHistoryEntries(ctx, physSiteID)
			if err != nil {
				return nil, mapError(err)
			}
		}
		lim, limitsKnown := cache.GetSiteLimitsChecked(physSiteID)
		out := &ListHistoryEntriesOutput{}
		out.Body.Entries = make([]HistoryEntryDTO, len(list))
		for i, he := range list {
			// Polling and cleanup clamp an entry that is older than its site limit: return what they really use.
			if limitsKnown {
				he.PollIntervalSeconds = max(he.PollIntervalSeconds, lim.EffectiveMinHistoryPollSeconds())
				he.RetentionDays = min(he.RetentionDays, lim.EffectiveMaxHistoryRetentionDays())
			}
			out.Body.Entries[i] = toHistoryEntryDTO(he)
		}
		return out, nil
	})

	type CreateHistoryEntryInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			RegisterMappingID   uuid.UUID `json:"registerMappingId" format:"uuid"`
			PollIntervalSeconds int       `json:"pollIntervalSeconds" minimum:"1" maximum:"86400"`
			RetentionDays       int       `json:"retentionDays" minimum:"1" maximum:"365"`
		}
	}
	type HistoryEntryOutput struct {
		Body HistoryEntryDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateHistoryEntry",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/history-entries",
		Summary:       "Add a register to scheduled history archival (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateHistoryEntryInput) (*HistoryEntryOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("history entries must be created on the parent site and imported into this sub-site")
		}
		he, err := svc.CreateHistoryEntry(ctx, physSiteID, in.Body.RegisterMappingID, in.Body.PollIntervalSeconds, in.Body.RetentionDays)
		if err != nil {
			return nil, mapError(err)
		}
		return &HistoryEntryOutput{Body: toHistoryEntryDTO(*he)}, nil
	})

	type UpdateHistoryEntryInput struct {
		SiteID  uuid.UUID `path:"siteId" format:"uuid"`
		EntryID uuid.UUID `path:"entryId" format:"uuid"`
		Body    struct {
			PollIntervalSeconds *int  `json:"pollIntervalSeconds,omitempty" minimum:"1" maximum:"86400"`
			RetentionDays       *int  `json:"retentionDays,omitempty" minimum:"1" maximum:"365"`
			IsActive            *bool `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateHistoryEntry",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/history-entries/{entryId}",
		Summary:     "Update poll interval, retention, or active state of a history entry (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateHistoryEntryInput) (*HistoryEntryOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, errSubSiteReadOnly()
		}
		he, err := svc.UpdateHistoryEntry(ctx, physSiteID, in.EntryID, in.Body.PollIntervalSeconds, in.Body.RetentionDays, in.Body.IsActive)
		if err != nil {
			return nil, mapError(err)
		}
		return &HistoryEntryOutput{Body: toHistoryEntryDTO(*he)}, nil
	})

	type HistoryEntryIDInput struct {
		SiteID  uuid.UUID `path:"siteId" format:"uuid"`
		EntryID uuid.UUID `path:"entryId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteHistoryEntry",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/history-entries/{entryId}",
		Summary:       "Remove a register from scheduled history archival or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *HistoryEntryIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalHistoryEntry(ctx, physSiteID, *portalID, in.EntryID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteHistoryEntry(ctx, physSiteID, in.EntryID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})
}
