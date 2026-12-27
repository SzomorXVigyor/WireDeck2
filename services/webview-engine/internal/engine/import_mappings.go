package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"

	"wiredeck/pkg/api"
	wdb "wiredeck/pkg/db"
	"wiredeck/services/webview-engine/internal/importer"
	"wiredeck/services/webview-engine/internal/models"
)

const maxImportFileBytes = 2 * 1024 * 1024 // 2 MiB

type ImportedRegisterPreview struct {
	Line               int            `json:"line"`
	Name               string         `json:"name"`
	OriginalName       string         `json:"originalName"`
	Renamed            bool           `json:"renamed"`
	ProtocolAttributes map[string]any `json:"protocolAttributes"`
	Description        string         `json:"description,omitempty"`
}

type ImportMappingsFileResult struct {
	DryRun         bool                      `json:"dryRun"`
	Format         string                    `json:"format"`
	DeviceID       uuid.UUID                 `json:"deviceId"`
	TotalParsed    int                       `json:"totalParsed"`
	ImportedCount  int                       `json:"importedCount"`
	RenamedCount   int                       `json:"renamedCount"`
	SkippedCount   int                       `json:"skippedCount"`
	RemainingQuota int                       `json:"remainingQuota"`
	ExceedsQuota   bool                      `json:"exceedsQuota"`
	Warnings       []string                  `json:"warnings,omitempty"`
	Items          []ImportedRegisterPreview `json:"items"`
}

func (s *Service) ListRegisterImportFormats() []importer.FormatMetadata {
	if s.importers == nil {
		return importer.NewDefaultRegistry().List()
	}
	return s.importers.List()
}

// ImportMappingsFromFile parses a register export file using a registered FormatProcessor and either
// previews the resolved mappings (dryRun=true) or atomically inserts them into the target device.
// When portalID != nil, inserted mappings are also linked to the sub-site inside the same transaction.
func (s *Service) ImportMappingsFromFile(
	ctx context.Context,
	siteID uuid.UUID,
	portalID *uuid.UUID,
	deviceID uuid.UUID,
	formatID string,
	content []byte,
	dryRun bool,
) (*ImportMappingsFileResult, error) {
	if len(content) == 0 {
		return nil, api.NewValidationError("import file content is empty")
	}
	if len(content) > maxImportFileBytes {
		return nil, api.NewValidationError("import file exceeds the 2 MiB size limit")
	}

	reg := s.importers
	if reg == nil {
		reg = importer.NewDefaultRegistry()
	}
	proc, ok := reg.Get(strings.TrimSpace(formatID))
	if !ok {
		return nil, api.ValidationErrorf("unsupported import format %q", formatID)
	}
	meta := proc.Metadata()

	dev := new(models.Device)
	if err := s.db.NewSelect().Model(dev).Where("id = ? AND site_id = ?", deviceID, siteID).Scan(ctx); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if meta.Protocol != "" && meta.Protocol != dev.Protocol {
		return nil, api.ValidationErrorf("format %q requires protocol %s, but device uses %s", meta.Name, meta.Protocol, dev.Protocol)
	}

	prov, err := s.providers.Get(dev.Protocol)
	if err != nil {
		return nil, api.WrapValidationError(err)
	}

	parsed, err := proc.Parse(content)
	if err != nil {
		return nil, err
	}

	normalizedAttrs := make([]map[string]any, len(parsed.Registers))
	for i, r := range parsed.Registers {
		norm, err := prov.ValidateAttributes(r.ProtocolAttributes)
		if err != nil {
			return nil, api.ValidationErrorf("line %d (%s): %v", r.Line, r.Name, err)
		}
		normalizedAttrs[i] = norm
	}

	lim, err := s.requireSiteLimits(siteID)
	if err != nil {
		return nil, err
	}
	maxRegs := maxMappingsPerSite
	if lim.MaxRegisters != nil {
		maxRegs = *lim.MaxRegisters
	}

	result := &ImportMappingsFileResult{
		DryRun:       dryRun,
		Format:       meta.ID,
		DeviceID:     deviceID,
		TotalParsed:  len(parsed.Registers),
		SkippedCount: parsed.Skipped,
		Warnings:     parsed.Warnings,
		Items:        make([]ImportedRegisterPreview, 0, len(parsed.Registers)),
	}

	now := time.Now().UTC()
	if err := s.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		if !dryRun {
			if err := wdb.LockSiteQuota(ctx, tx, siteID, "mappings"); err != nil {
				return err
			}
		}

		var existingNames []string
		if err := tx.NewSelect().
			Model((*models.RegisterMapping)(nil)).
			Column("name").
			Where("site_id = ?", siteID).
			Scan(ctx, &existingNames); err != nil {
			return err
		}

		existingCount := len(existingNames)
		remaining := maxRegs - existingCount
		if remaining < 0 {
			remaining = 0
		}
		result.RemainingQuota = remaining
		result.ExceedsQuota = existingCount+len(parsed.Registers) > maxRegs

		if result.ExceedsQuota {
			if dryRun {
				return nil // counts only; the dialog already blocks the import
			}
			return fmt.Errorf("%w: importing %d registers would exceed site register limit (%d/%d used)", ErrQuotaExceeded, len(parsed.Registers), existingCount, maxRegs)
		}

		taken := make(map[string]struct{}, existingCount+len(parsed.Registers))
		next := make(map[string]int)
		for _, n := range existingNames {
			taken[n] = struct{}{}
		}

		toInsert := make([]models.RegisterMapping, 0, len(parsed.Registers))
		renamedCount := 0
		for i, r := range parsed.Registers {
			resolvedName, renamed := importer.ResolveUniqueName(r.Name, r.SlaveHint, taken, next, 100)
			if renamed {
				renamedCount++
			}
			result.Items = append(result.Items, ImportedRegisterPreview{
				Line:               r.Line,
				Name:               resolvedName,
				OriginalName:       r.Name,
				Renamed:            renamed,
				ProtocolAttributes: normalizedAttrs[i],
				Description:        r.Description,
			})
			if !dryRun {
				toInsert = append(toInsert, models.RegisterMapping{
					ID:                 uuid.New(),
					DeviceID:           deviceID,
					SiteID:             siteID,
					Name:               resolvedName,
					ProtocolAttributes: normalizedAttrs[i],
					IsActive:           true,
					CreatedAt:          now,
					UpdatedAt:          now,
				})
			}
		}
		result.RenamedCount = renamedCount

		if dryRun {
			return nil
		}

		if len(toInsert) > 0 {
			if _, err := tx.NewInsert().Model(&toInsert).Exec(ctx); err != nil {
				if strings.Contains(err.Error(), "duplicate key") {
					return ErrConflict
				}
				return err
			}
			if portalID != nil {
				links := make([]models.PortalMappingLink, 0, len(toInsert))
				for _, m := range toInsert {
					links = append(links, models.PortalMappingLink{
						PortalID:          *portalID,
						SiteID:            siteID,
						RegisterMappingID: m.ID,
						CreatedAt:         now,
					})
				}
				if _, err := tx.NewInsert().Model(&links).On("CONFLICT DO NOTHING").Exec(ctx); err != nil {
					return err
				}
			}
		}
		result.ImportedCount = len(toInsert)
		result.RemainingQuota = max(0, maxRegs-(existingCount+len(toInsert)))
		return nil
	}); err != nil {
		return nil, err
	}

	if !dryRun && result.ImportedCount > 0 {
		s.reloadAsync()
	}
	return result, nil
}
