package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wdb "wiredeck/pkg/db"
	"wiredeck/pkg/wireguard"
	"wiredeck/services/webview-engine/internal/models"
	"wiredeck/services/webview-engine/internal/provider"
)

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
