package engine

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/services/webview-engine/internal/models"
)

const (
	writeAuditRetention = 365 * 24 * time.Hour

	// Per-(siteID, userID) write rate limit: prevents a member from flooding PLC writes or pushing
	// earlier audit entries out of view while staying generous for normal HMI interactions.
	writeRateWindow = 10 * time.Second
	writeRateLimit  = 30
)

type writeRateKey struct {
	siteID uuid.UUID
	userID uuid.UUID
}

func (s *Service) checkWriteRateLimit(siteID, userID uuid.UUID, now time.Time) error {
	s.writeRateMu.Lock()
	defer s.writeRateMu.Unlock()

	if s.writeRateTimes == nil {
		s.writeRateTimes = make(map[writeRateKey][]time.Time)
	}
	cutoff := now.Add(-writeRateWindow)
	if len(s.writeRateTimes) > 2000 {
		for k, ts := range s.writeRateTimes {
			kept := ts[:0]
			for _, t := range ts {
				if t.After(cutoff) {
					kept = append(kept, t)
				}
			}
			if len(kept) == 0 {
				delete(s.writeRateTimes, k)
			} else {
				s.writeRateTimes[k] = kept
			}
		}
	}

	key := writeRateKey{siteID: siteID, userID: userID}
	prev := s.writeRateTimes[key]
	kept := prev[:0]
	for _, t := range prev {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= writeRateLimit {
		s.writeRateTimes[key] = kept
		return ErrRateLimited
	}
	s.writeRateTimes[key] = append(kept, now)
	return nil
}

func extractMappingAuditMeta(attrs map[string]any) (unit string, precision int, dataType string) {
	if attrs == nil {
		return "", 0, ""
	}
	if u, ok := attrs["unit"].(string); ok {
		unit = strings.TrimSpace(u)
	}
	if dt, ok := attrs["dataType"].(string); ok {
		dataType = strings.TrimSpace(dt)
	}
	switch p := attrs["precision"].(type) {
	case float64:
		if !math.IsNaN(p) && !math.IsInf(p, 0) {
			precision = int(p)
		}
	case int:
		precision = p
	case int64:
		precision = int(p)
	}
	return unit, precision, dataType
}

// safeWriteAuditError maps write failure errors to safe, operator-facing audit messages
// without leaking internal runner URLs or private infrastructure details.
func safeWriteAuditError(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, ErrReadOnlyMapping):
		return "read-only register"
	case api.IsValidationError(err):
		msg := strings.TrimSpace(err.Error())
		if len(msg) > 200 {
			return msg[:200]
		}
		return msg
	case errors.Is(err, ErrDeviceCommunication):
		return "device communication failed"
	default:
		return "write failed"
	}
}

// recordWriteAudit persists a WebView write audit row on a best-effort basis after the PLC write.
// Unlike VNC (which fails closed before opening a session), the physical register write has already
// executed here, so a transient OLTP write error is logged rather than failing the completed command.
func (s *Service) recordWriteAudit(row *models.WebviewWriteAudit) {
	if s.db == nil || row == nil {
		return
	}
	if row.ID == uuid.Nil {
		row.ID = uuid.New()
	}
	if row.CreatedAt.IsZero() {
		row.CreatedAt = time.Now().UTC()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := s.db.NewInsert().Model(row).Exec(ctx); err != nil {
		slog.Warn("webview_write_audit_insert_failed", "site_id", row.SiteID, "mapping_id", row.RegisterMappingID, "error", err)
	}
}

func (s *Service) markWriteAuditPulseFailed(auditID uuid.UUID) {
	if s.db == nil || auditID == uuid.Nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := s.db.NewUpdate().Model((*models.WebviewWriteAudit)(nil)).
		Set("status = ?", models.WriteAuditStatusFailed).
		Set("error_message = ?", "pulse reset failed (output may remain active)").
		Where("id = ?", auditID).
		Exec(ctx); err != nil {
		slog.Warn("webview_write_audit_pulse_fail_update_failed", "audit_id", auditID, "error", err)
	}
}

type ListWriteAuditsFilter struct {
	SiteID          uuid.UUID
	PortalID        *uuid.UUID
	Role            string
	Query           string
	MatchingUserIDs []uuid.UUID
	Before          *time.Time
	Limit           int
}

func escapeILIKE(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ListWriteAudits returns operational register write audit entries strictly scoped to either
// the physical site (portal_id IS NULL) or a specific sub-site portal (portal_id = *PortalID),
// with server-side role/text filtering and keyset cursor pagination.
func (s *Service) ListWriteAudits(ctx context.Context, f ListWriteAuditsFilter) ([]models.WebviewWriteAudit, bool, error) {
	limit := f.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var list []models.WebviewWriteAudit
	q := s.db.NewSelect().Model(&list).Where("wwa.site_id = ?", f.SiteID)
	if f.PortalID != nil {
		q = q.Where("wwa.portal_id = ?", *f.PortalID)
	} else {
		q = q.Where("wwa.portal_id IS NULL")
	}
	if role := strings.TrimSpace(f.Role); role == "SITE_MEMBER" || role == "SITE_OPERATOR" {
		q = q.Where("wwa.user_role = ?", role)
	}
	if f.Before != nil {
		q = q.Where("wwa.created_at < ?", f.Before.UTC())
	}
	if rawQ := strings.TrimSpace(f.Query); rawQ != "" {
		pat := "%" + escapeILIKE(rawQ) + "%"
		hexPrefix := internalclient.ExtractUserIDSearchPrefix(rawQ)
		q = q.WhereGroup(" AND ", func(sq *bun.SelectQuery) *bun.SelectQuery {
			sq = sq.
				Where("wwa.register_name ILIKE ? ESCAPE '\\'", pat).
				WhereOr("wwa.device_name ILIKE ? ESCAPE '\\'", pat).
				WhereOr("wwa.error_message ILIKE ? ESCAPE '\\'", pat)
			if hexPrefix != "" {
				sq = sq.WhereOr("REPLACE(CAST(wwa.user_id AS TEXT), '-', '') ILIKE ? ESCAPE '\\'", hexPrefix+"%")
			}
			if len(f.MatchingUserIDs) > 0 {
				sq = sq.WhereOr("wwa.user_id IN (?)", bun.List(f.MatchingUserIDs))
			}
			return sq
		})
	}
	err := q.Order("wwa.created_at DESC", "wwa.id DESC").Limit(int64(limit + 1)).Scan(ctx)
	if err != nil {
		return nil, false, err
	}
	hasMore := len(list) > limit
	if hasMore {
		list = list[:limit]
	}
	return list, hasMore, nil
}

// PurgeOldWriteAudits deletes register write audit rows older than writeAuditRetention.
func (s *Service) PurgeOldWriteAudits(ctx context.Context) {
	if s.db == nil {
		return
	}
	res, err := s.db.NewDelete().Model((*models.WebviewWriteAudit)(nil)).
		Where("created_at < ?", time.Now().UTC().Add(-writeAuditRetention)).
		Exec(ctx)
	if err != nil {
		slog.Warn("webview_write_audit_retention_purge_failed", "error", err)
		return
	}
	if n, _ := res.RowsAffected(); n > 0 {
		slog.Info("webview_write_audit_retention_purged", "deleted", n)
	}
}

// LookupUserEmails resolves active user emails from core-iam without caching so deleted accounts
// immediately appear anonymized. Returns (emails, true) on success, or (empty, false) if core-iam
// lookup failed so callers can distinguish an outage from a deleted user.
func (s *Service) LookupUserEmails(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]string, bool) {
	if len(userIDs) == 0 {
		return map[uuid.UUID]string{}, true
	}
	if s.cache == nil {
		return map[uuid.UUID]string{}, false
	}
	emails, err := s.cache.LookupUserEmails(ctx, userIDs)
	if err != nil {
		slog.Warn("webview_user_email_lookup_failed", "error", err)
		return map[uuid.UUID]string{}, false
	}
	return emails, true
}

// ScrubNotificationEmail removes a deleted user's email address (case-insensitively) from all
// alarm rule notification recipient lists and from any in-flight/deferred alarm emails.
func (s *Service) ScrubNotificationEmail(ctx context.Context, email string) (int64, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return 0, nil
	}
	if s.alarmEng != nil {
		s.alarmEng.ScrubRecipientEmail(email)
	}
	if s.db == nil {
		return 0, nil
	}
	res, err := s.db.NewUpdate().
		Model((*models.AlarmRule)(nil)).
		Set("notify_emails = ARRAY(SELECT e FROM unnest(notify_emails) AS e WHERE LOWER(BTRIM(e)) <> ?)", email).
		Set("updated_at = NOW()").
		Where("EXISTS (SELECT 1 FROM unnest(notify_emails) AS e WHERE LOWER(BTRIM(e)) = ?)", email).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		slog.Info("scrubbed_deleted_user_from_alarm_rules", "rules_updated", n)
		s.reloadAsync()
	}
	return n, nil
}
