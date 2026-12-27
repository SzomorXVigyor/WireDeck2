package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/services/webview-engine/internal/engine"
	"wiredeck/services/webview-engine/internal/models"
)

// registerDashboardRoutes adds dashboards and widgets: create, change, delete and reorder (Site Operator).
func registerDashboardRoutes(opGroup huma.API, svc *engine.Service) {
	type ListDashboardsOutput struct {
		Body struct {
			Dashboards []DashboardDTO `json:"dashboards"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListDashboards",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/dashboards",
		Summary:     "List dashboards and widgets for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListDashboardsOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var list []models.Dashboard
		var err error
		if portalID != nil {
			list, err = svc.ListPortalDashboards(ctx, physSiteID, *portalID, subnets)
		} else {
			list, err = svc.ListDashboards(ctx, physSiteID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListDashboardsOutput{}
		out.Body.Dashboards = make([]DashboardDTO, len(list))
		for i, d := range list {
			out.Body.Dashboards[i] = toDashboardDTO(d)
		}
		return out, nil
	})

	type CreateDashboardInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			Name           string         `json:"name" minLength:"1" maxLength:"100"`
			IsDefault      bool           `json:"isDefault,omitempty"`
			PollIntervalMs int            `json:"pollIntervalMs,omitempty" minimum:"1000" maximum:"60000"`
			Layout         map[string]any `json:"layout,omitempty"`
		}
	}
	type DashboardOutput struct {
		Body DashboardDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateDashboard",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards",
		Summary:       "Create a WebView dashboard page (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateDashboardInput) (*DashboardOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("dashboards must be created on the parent site and imported into this sub-site")
		}
		d, err := svc.CreateDashboard(ctx, physSiteID, in.Body.Name, in.Body.IsDefault, in.Body.PollIntervalMs, in.Body.Layout)
		if err != nil {
			return nil, mapError(err)
		}
		return &DashboardOutput{Body: toDashboardDTO(*d)}, nil
	})

	type UpdateDashboardInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			Name           *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			IsDefault      *bool          `json:"isDefault,omitempty"`
			SortOrder      *int           `json:"sortOrder,omitempty"`
			PollIntervalMs *int           `json:"pollIntervalMs,omitempty" minimum:"1000" maximum:"60000"`
			Layout         map[string]any `json:"layout,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateDashboard",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}",
		Summary:     "Update a WebView dashboard page (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateDashboardInput) (*DashboardOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var d *models.Dashboard
		var err error
		if portalID != nil {
			// Default and order belong to the sub-site; everything else is shared with the parent.
			if in.Body.Name != nil || in.Body.PollIntervalMs != nil || in.Body.Layout != nil {
				return nil, errSubSiteReadOnly()
			}
			d, err = svc.UpdatePortalDashboard(ctx, physSiteID, *portalID, in.DashboardID, subnets, in.Body.IsDefault, in.Body.SortOrder)
		} else {
			d, err = svc.UpdateDashboard(ctx, physSiteID, in.DashboardID, in.Body.Name, in.Body.IsDefault, in.Body.SortOrder, in.Body.PollIntervalMs, in.Body.Layout)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return &DashboardOutput{Body: toDashboardDTO(*d)}, nil
	})

	type ReorderDashboardsInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			DashboardIDs []uuid.UUID `json:"dashboardIds" minItems:"1" maxItems:"500"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorReorderDashboards",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/reorder",
		Summary:       "Persist display order for site dashboards (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ReorderDashboardsInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var err error
		if portalID != nil {
			err = svc.ReorderPortalDashboards(ctx, physSiteID, *portalID, in.Body.DashboardIDs)
		} else {
			err = svc.ReorderDashboards(ctx, physSiteID, in.Body.DashboardIDs)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type DashboardIDInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteDashboard",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}",
		Summary:       "Delete a WebView dashboard page and its widgets (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *DashboardIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		var err error
		if portalID != nil {
			err = svc.UnlinkPortalDashboard(ctx, physSiteID, *portalID, in.DashboardID)
		} else {
			err = svc.DeleteDashboard(ctx, physSiteID, in.DashboardID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type CreateWidgetInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			Name              string         `json:"name" minLength:"1" maxLength:"100"`
			WidgetType        string         `json:"widgetType" enum:"lamp,display,switch,button,number_input,graph,multistate_display,multistate_selector"`
			RegisterMappingID *uuid.UUID     `json:"registerMappingId,omitempty" format:"uuid"`
			SortOrder         int            `json:"sortOrder,omitempty"`
			Style             map[string]any `json:"style,omitempty"`
			Extra             map[string]any `json:"extra,omitempty"`
		}
	}
	type WidgetOutput struct {
		Body WidgetDTO
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateWidget",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}/widgets",
		Summary:       "Add a widget to a dashboard (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateWidgetInput) (*WidgetOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("widgets must be added on the parent site")
		}
		wModel := &models.Widget{
			RegisterMappingID: in.Body.RegisterMappingID,
			Name:              in.Body.Name,
			WidgetType:        in.Body.WidgetType,
			SortOrder:         in.Body.SortOrder,
			Style:             in.Body.Style,
			Extra:             in.Body.Extra,
		}
		w, err := svc.CreateWidget(ctx, physSiteID, in.DashboardID, wModel)
		if err != nil {
			return nil, mapError(err)
		}
		return &WidgetOutput{Body: toWidgetDTO(*w)}, nil
	})

	type ReorderWidgetsInput struct {
		SiteID      uuid.UUID `path:"siteId" format:"uuid"`
		DashboardID uuid.UUID `path:"dashboardId" format:"uuid"`
		Body        struct {
			WidgetIDs []uuid.UUID `json:"widgetIds" minItems:"1" maxItems:"500"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorReorderWidgets",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/dashboards/{dashboardId}/widgets/reorder",
		Summary:       "Persist display order for widgets on a dashboard (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *ReorderWidgetsInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, errSubSiteReadOnly()
		}
		if err := svc.ReorderWidgets(ctx, physSiteID, in.DashboardID, in.Body.WidgetIDs); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})

	type UpdateWidgetInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		WidgetID uuid.UUID `path:"widgetId" format:"uuid"`
		Body     struct {
			Name              *string        `json:"name,omitempty" minLength:"1" maxLength:"100"`
			WidgetType        *string        `json:"widgetType,omitempty" enum:"lamp,display,switch,button,number_input,graph,multistate_display,multistate_selector"`
			RegisterMappingID *uuid.UUID     `json:"registerMappingId,omitempty" format:"uuid"`
			SortOrder         *int           `json:"sortOrder,omitempty"`
			Style             map[string]any `json:"style,omitempty"`
			Extra             map[string]any `json:"extra,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateWidget",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/widgets/{widgetId}",
		Summary:     "Update a widget (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateWidgetInput) (*WidgetOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, errSubSiteReadOnly()
		}
		mutate := func(cur *models.Widget) {
			if in.Body.Name != nil {
				cur.Name = strings.TrimSpace(*in.Body.Name)
			}
			if in.Body.WidgetType != nil {
				cur.WidgetType = *in.Body.WidgetType
			}
			if in.Body.RegisterMappingID != nil {
				cur.RegisterMappingID = in.Body.RegisterMappingID
			}
			if in.Body.SortOrder != nil {
				cur.SortOrder = *in.Body.SortOrder
			}
			if in.Body.Style != nil {
				cur.Style = in.Body.Style
			}
			if in.Body.Extra != nil {
				cur.Extra = in.Body.Extra
			}
		}
		w, err := svc.UpdateWidget(ctx, physSiteID, in.WidgetID, mutate)
		if err != nil {
			return nil, mapError(err)
		}
		return &WidgetOutput{Body: toWidgetDTO(*w)}, nil
	})

	type WidgetIDInput struct {
		SiteID   uuid.UUID `path:"siteId" format:"uuid"`
		WidgetID uuid.UUID `path:"widgetId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteWidget",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/widgets/{widgetId}",
		Summary:       "Delete a widget (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *WidgetIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, errSubSiteReadOnly()
		}
		if err := svc.DeleteWidget(ctx, physSiteID, in.WidgetID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})
}
