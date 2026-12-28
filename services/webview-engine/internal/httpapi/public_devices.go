package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/importer"
	"wiredeck/services/webview-engine/internal/models"
)

// registerDeviceRoutes adds Modbus devices and their register mappings (Site Operator).
func registerDeviceRoutes(opGroup huma.API, svc *engine.Service) {
	// Devices (name, host, port, protocol)
	type ListDevicesOutput struct {
		Body struct {
			Devices []DeviceDTO `json:"devices"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListDevices",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/devices",
		Summary:     "List devices for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListDevicesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.Device
		var err error
		if portalID != nil {
			res, rErr := svc.ListPortalLinkedResources(ctx, physSiteID, *portalID, subnets)
			if rErr != nil {
				return nil, mapError(rErr)
			}
			list = res.Devices
		} else {
			list, err = svc.ListDevices(ctx, physSiteID)
			if err != nil {
				return nil, mapError(err)
			}
		}
		out := &ListDevicesOutput{}
		out.Body.Devices = make([]DeviceDTO, len(list))
		for i, d := range list {
			out.Body.Devices[i] = toDeviceDTO(d)
		}
		return out, nil
	})

	type CreateDeviceInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name     string `json:"name" minLength:"1" maxLength:"100"`
			Host     string `json:"host" minLength:"3" maxLength:"64"`
			Port     int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			Protocol string `json:"protocol,omitempty" enum:"MODBUS_TCP"`
		}
	}
	type DeviceOutput struct {
		Body DeviceDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateDevice",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/devices",
		Summary:       "Create a device (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateDeviceInput) (*DeviceOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("devices must be created on the parent site and imported into this sub-site")
		}
		d, err := svc.CreateDevice(ctx, engine.CreateDeviceInput{
			SiteID:     physSiteID,
			Name:       in.Body.Name,
			Host:       in.Body.Host,
			Port:       in.Body.Port,
			Protocol:   in.Body.Protocol,
			LanSubnets: subnets,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &DeviceOutput{Body: toDeviceDTO(*d)}, nil
	})

	type UpdateDeviceInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		DeviceID uuid.UUID `path:"deviceId" format:"uuid"`
		Body     struct {
			Name     *string `json:"name,omitempty" minLength:"1" maxLength:"100"`
			Host     *string `json:"host,omitempty" minLength:"3" maxLength:"64"`
			Port     *int    `json:"port,omitempty" minimum:"1" maximum:"65535"`
			Protocol *string `json:"protocol,omitempty" enum:"MODBUS_TCP"`
			IsActive *bool   `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateDevice",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/devices/{deviceId}",
		Summary:     "Update a device (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateDeviceInput) (*DeviceOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, errSubSiteReadOnly()
		}
		d, err := svc.UpdateDevice(ctx, physSiteID, in.DeviceID, engine.UpdateDeviceInput{
			Name:       in.Body.Name,
			Host:       in.Body.Host,
			Port:       in.Body.Port,
			Protocol:   in.Body.Protocol,
			IsActive:   in.Body.IsActive,
			LanSubnets: subnets,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &DeviceOutput{Body: toDeviceDTO(*d)}, nil
	})

	type DeviceIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		DeviceID uuid.UUID `path:"deviceId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteDevice",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/devices/{deviceId}",
		Summary:       "Delete a device on a site or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *DeviceIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalDevice(ctx, physSiteID, *portalID, in.DeviceID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteDevice(ctx, physSiteID, in.DeviceID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	// Register mappings (protocolAttributes validated by provider)
	type ListMappingsOutput struct {
		Body struct {
			Mappings []MappingDTO `json:"mappings"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListMappings",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings",
		Summary:     "List register mappings for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListMappingsOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.RegisterMapping
		var err error
		if portalID != nil {
			res, rErr := svc.ListPortalLinkedResources(ctx, physSiteID, *portalID, subnets)
			if rErr != nil {
				return nil, mapError(rErr)
			}
			list = res.Mappings
		} else {
			list, err = svc.ListMappings(ctx, physSiteID)
			if err != nil {
				return nil, mapError(err)
			}
		}
		out := &ListMappingsOutput{}
		out.Body.Mappings = make([]MappingDTO, len(list))
		for i, m := range list {
			out.Body.Mappings[i] = toMappingDTO(m)
		}
		return out, nil
	})

	type CreateMappingInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceID           uuid.UUID      `json:"deviceId" format:"uuid"`
			Name               string         `json:"name" minLength:"1" maxLength:"100"`
			ProtocolAttributes map[string]any `json:"protocolAttributes"`
		}
	}
	type MappingOutput struct {
		Body MappingDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateMapping",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/mappings",
		Summary:       "Create a register mapping with protocol-specific attributes (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateMappingInput) (*MappingOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("registers must be created on the parent site and imported into this sub-site")
		}
		m, err := svc.CreateMapping(ctx, physSiteID, in.Body.DeviceID, in.Body.Name, in.Body.ProtocolAttributes)
		if err != nil {
			return nil, mapError(err)
		}
		return &MappingOutput{Body: toMappingDTO(*m)}, nil
	})

	type ListRegisterImportFormatsOutput struct {
		Body struct {
			Formats []importer.FormatMetadata `json:"formats"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListMappingImportFormats",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings/import-formats",
		Summary:     "List supported register table import file formats (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListRegisterImportFormatsOutput, error) {
		out := &ListRegisterImportFormatsOutput{}
		out.Body.Formats = svc.ListRegisterImportFormats()
		return out, nil
	})

	type ImportMappingsFileInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DeviceID uuid.UUID `json:"deviceId" format:"uuid"`
			Format   string    `json:"format" minLength:"1" maxLength:"64"`
			Content  string    `json:"content" minLength:"1" maxLength:"2097152"`
			DryRun   bool      `json:"dryRun,omitempty"`
		}
	}
	type ImportMappingsFileOutput struct {
		Body engine.ImportMappingsFileResult
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:     "webviewOperatorImportMappingsFile",
		MaxBodyBytes:    maxUploadBodyBytes,
		BodyReadTimeout: uploadReadTimeout,
		Method:          http.MethodPost,
		Path:            "/api/v1/webview/sites/{siteId}/operator/mappings/import",
		Summary:         "Preview (dryRun=true) or bulk-import register mappings from a supported register table file for an existing device (Site Operator)",
		Tags:            []string{"Site Operator - WebView"},
		Security:        []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ImportMappingsFileInput) (*ImportMappingsFileOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("register files must be imported on the parent site and then imported into this sub-site")
		}
		res, err := svc.ImportMappingsFromFile(ctx, physSiteID, in.Body.DeviceID, in.Body.Format, []byte(in.Body.Content), in.Body.DryRun)
		if err != nil {
			return nil, mapError(err)
		}
		return &ImportMappingsFileOutput{Body: *res}, nil
	})

	type UpdateMappingInput struct {
		SiteID    uuid.UUID `path:"siteId" format:"uuid"`
		MappingID uuid.UUID `path:"mappingId" format:"uuid"`
		Body      struct {
			DeviceID           *uuid.UUID     `json:"deviceId,omitempty" format:"uuid"`
			Name               *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			ProtocolAttributes map[string]any `json:"protocolAttributes,omitempty"`
			IsActive           *bool          `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateMapping",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings/{mappingId}",
		Summary:     "Update a register mapping (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateMappingInput) (*MappingOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, errSubSiteReadOnly()
		}
		m, err := svc.UpdateMapping(ctx, physSiteID, in.MappingID, engine.UpdateMappingInput{
			DeviceID:           in.Body.DeviceID,
			Name:               in.Body.Name,
			ProtocolAttributes: in.Body.ProtocolAttributes,
			IsActive:           in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &MappingOutput{Body: toMappingDTO(*m)}, nil
	})

	type MappingIDInput struct {
		SiteID    uuid.UUID `path:"siteId" format:"uuid"`
		MappingID uuid.UUID `path:"mappingId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteMapping",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/mappings/{mappingId}",
		Summary:       "Delete a register mapping on a site or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *MappingIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalMapping(ctx, physSiteID, *portalID, in.MappingID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteMapping(ctx, physSiteID, in.MappingID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type TestReadOutput struct {
		Body engine.ValueSample
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorTestReadMapping",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/mappings/{mappingId}/test-read",
		Summary:     "Perform a live test read of a register mapping via its provider (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *MappingIDInput) (*TestReadOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalMappingLinked(ctx, physSiteID, *portalID, subnets, in.MappingID); err != nil {
				return nil, mapError(err)
			}
		}
		sample, err := svc.TestRead(ctx, physSiteID, in.MappingID)
		if err != nil {
			return nil, mapError(err)
		}
		return &TestReadOutput{Body: *sample}, nil
	})
}
