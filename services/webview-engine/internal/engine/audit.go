package engine

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/services/webview-engine/internal/models"
)

const writeAuditRetention = 365 * 24 * time.Hour

// ResolveWriteAuditRole normalizes the caller's effective site role for audit records
// without exposing internal platform-admin status to site operators.
func ResolveWriteAuditRole(az *internalclient.SiteAuthzResponse) string {
	if az == nil {
		return ""
	}
	if az.IsPlatformAdmin || az.Role == "SITE_OPERATOR" {
		return "SITE_OPERATOR"
	}
	if az.Role == "SITE_MEMBER" {
		return "SITE_MEMBER"
	}
	return strings.TrimSpace(az.Role)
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
	case errors.Is(err, ErrSiteInactive):
		return "site is inactive"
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

// ListWriteAudits returns recent operational register write audit entries for a site or sub-site portal.
// Physical site scope (portalID == nil) includes writes from both the site and its sub-sites;
// sub-site scope (portalID != nil) returns strictly entries originated from that sub-site.
func (s *Service) ListWriteAudits(ctx context.Context, siteID uuid.UUID, portalID *uuid.UUID, limit int) ([]models.WebviewWriteAudit, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	var list []models.WebviewWriteAudit
	q := s.db.NewSelect().Model(&list).Where("wwa.site_id = ?", siteID)
	if portalID != nil {
		q = q.Where("wwa.portal_id = ?", *portalID)
	}
	err := q.Order("wwa.created_at DESC").Limit(int64(limit)).Scan(ctx)
	return list, err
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

// lookupUserEmails resolves active user emails from core-iam without caching so deleted accounts
// immediately appear anonymized. Lookup errors are logged and degraded gracefully so views never fail.
func (s *Service) lookupUserEmails(ctx context.Context, userIDs []uuid.UUID) map[uuid.UUID]string {
	if s.cache == nil || len(userIDs) == 0 {
		return map[uuid.UUID]string{}
	}
	emails, err := s.cache.LookupUserEmails(ctx, userIDs)
	if err != nil {
		slog.Warn("webview_user_email_lookup_failed", "error", err)
		return map[uuid.UUID]string{}
	}
	return emails
}

// ScrubNotificationEmail removes a deleted user's email address (case-insensitively) from all
// alarm rule notification recipient lists so the platform stops emailing them after account deletion.
func (s *Service) ScrubNotificationEmail(ctx context.Context, email string) (int64, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || s.db == nil {
		return 0, nil
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE alarm_rules
		SET notify_emails = ARRAY(
				SELECT e FROM unnest(notify_emails) AS e
				WHERE LOWER(BTRIM(e)) <> ?
			),
			updated_at = NOW()
		WHERE EXISTS (
			SELECT 1 FROM unnest(notify_emails) AS e
			WHERE LOWER(BTRIM(e)) = ?
		)
	`, email, email)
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
