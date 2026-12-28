package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"wiredeck/pkg/api"
	"wiredeck/pkg/internalclient"
	"wiredeck/services/webview-engine/internal/models"
)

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
