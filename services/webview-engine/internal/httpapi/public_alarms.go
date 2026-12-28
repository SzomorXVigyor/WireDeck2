package httpapi

import (
	"context"
	"net/http"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"wiredeck/pkg/auth"
	"wiredeck/pkg/internalclient"
	"wiredeck/services/webview-engine/internal/engine"
)

// registerAlarmFeedRoutes adds the cross-site alarm feed and the alarms of one site with acknowledgement.
func registerAlarmFeedRoutes(userGroup, memberGroup huma.API, svc *engine.Service) {
	type GlobalAlarmsInput struct {
		SiteID       string `query:"siteId" doc:"Optional site UUID filter"`
		State        string `query:"state" doc:"ACTIVE | CLEARED | ALL"`
		Severity     string `query:"severity" doc:"INFO | WARNING | CRITICAL"`
		Acknowledged string `query:"acknowledged" doc:"true | false"`
		Limit        int    `query:"limit" minimum:"0" maximum:"1000"`
		Offset       int    `query:"offset" minimum:"0"`
	}
	type AlarmEventsOutput struct {
		Body struct {
			Events        []engine.AlarmEventView `json:"events"`
			Summary       engine.AlarmSummary     `json:"summary"`
			UsersResolved bool                    `json:"usersResolved"`
		}
	}
	huma.Register(userGroup, huma.Operation{
		OperationID: "webviewListGlobalAlarms",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/alarms",
		Summary:     "List alarm events across all sites accessible to the current user",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *GlobalAlarmsInput) (*AlarmEventsOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		var siteFilter *uuid.UUID
		if s := strings.TrimSpace(in.SiteID); s != "" {
			parsed, err := uuid.Parse(s)
			if err != nil {
				return nil, huma.Error400BadRequest("invalid siteId")
			}
			siteFilter = &parsed
		}
		events, summary, usersResolved, err := svc.ListGlobalAlarmEvents(ctx, userID, engine.AlarmEventFilter{
			SiteID:       siteFilter,
			State:        in.State,
			Severity:     in.Severity,
			Acknowledged: in.Acknowledged,
			Limit:        in.Limit,
			Offset:       in.Offset,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &AlarmEventsOutput{}
		out.Body.Events = events
		out.Body.Summary = summary
		out.Body.UsersResolved = usersResolved
		return out, nil
	})

	type GlobalAlarmSummaryOutput struct {
		Body struct {
			Summary       engine.AlarmSummary            `json:"summary"`
			BySite        map[string]int                 `json:"bySite"`
			BySiteSummary map[string]engine.AlarmSummary `json:"bySiteSummary"`
		}
	}
	huma.Register(userGroup, huma.Operation{
		OperationID: "webviewGlobalAlarmSummary",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/alarms/summary",
		Summary:     "Lightweight active and unacknowledged alarm counts globally and per site for navigation badges and site cards",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, _ *struct{}) (*GlobalAlarmSummaryOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		sum, bySite, bySiteSummary, err := svc.GetGlobalAlarmSummary(ctx, userID)
		if err != nil {
			return nil, mapError(err)
		}
		out := &GlobalAlarmSummaryOutput{}
		out.Body.Summary = sum
		out.Body.BySite = bySite
		out.Body.BySiteSummary = bySiteSummary
		return out, nil
	})

	// Site alarms feed and acknowledgement (Site Member+)
	type SiteAlarmsInput struct {
		SiteID       uuid.UUID `path:"siteId" format:"uuid"`
		State        string    `query:"state" doc:"ACTIVE | CLEARED | ALL"`
		Severity     string    `query:"severity" doc:"INFO | WARNING | CRITICAL"`
		Acknowledged string    `query:"acknowledged" doc:"true | false"`
		Limit        int       `query:"limit" minimum:"0" maximum:"1000"`
		Offset       int       `query:"offset" minimum:"0"`
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewListSiteAlarms",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/alarms",
		Summary:     "List alarm events and summary for a specific site or sub-site portal (Site Member)",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteAlarmsInput) (*AlarmEventsOutput, error) {
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		filter := engine.AlarmEventFilter{
			State:        in.State,
			Severity:     in.Severity,
			Acknowledged: in.Acknowledged,
			Limit:        in.Limit,
			Offset:       in.Offset,
		}
		var events []engine.AlarmEventView
		var summary engine.AlarmSummary
		var usersResolved bool
		var err error
		if authz != nil && authz.ScopeType == "PORTAL" {
			events, summary, usersResolved, err = svc.ListPortalAlarmEvents(ctx, authz, filter)
		} else {
			events, summary, usersResolved, err = svc.ListSiteAlarmEvents(ctx, in.SiteID, filter)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &AlarmEventsOutput{}
		out.Body.Events = events
		out.Body.Summary = summary
		out.Body.UsersResolved = usersResolved
		return out, nil
	})

	type AckAlarmInput struct {
		SiteID  uuid.UUID `path:"siteId" format:"uuid"`
		EventID uuid.UUID `path:"eventId" format:"uuid"`
		Body    struct {
			Note string `json:"note,omitempty" maxLength:"500"`
		}
	}
	type AlarmEventOutput struct {
		Body engine.AlarmEventView
	}
	huma.Register(memberGroup, huma.Operation{
		OperationID: "webviewAckAlarm",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/alarms/{eventId}/ack",
		Summary:     "Acknowledge an alarm event (subject to sub-site alarm policy)",
		Tags:        []string{"WebView Alarms"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *AckAlarmInput) (*AlarmEventOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		authz, _ := ctx.Value(authzCtxKey{}).(*internalclient.SiteAuthzResponse)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		var ev *engine.AlarmEventView
		if authz != nil && authz.ScopeType == "PORTAL" {
			ev, err = svc.AcknowledgePortalAlarmEvent(ctx, authz, in.EventID, userID, claims.Email, in.Body.Note)
		} else {
			ev, err = svc.AcknowledgeAlarmEvent(ctx, in.SiteID, in.EventID, userID, claims.Email, in.Body.Note)
		}
		if err != nil {
			return nil, mapError(err)
		}
		return &AlarmEventOutput{Body: *ev}, nil
	})
}

// registerAlarmRuleRoutes adds alarm rule management (Site Operator).
func registerAlarmRuleRoutes(opGroup huma.API, svc *engine.Service) {
	type ListAlarmRulesOutput struct {
		Body struct {
			Rules []engine.AlarmRuleView `json:"rules"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorListAlarmRules",
		Method:      http.MethodGet,
		Path:        "/api/v1/webview/sites/{siteId}/operator/alarm-rules",
		Summary:     "List alarm rules and live latch state for a site or sub-site (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *SiteIDInput) (*ListAlarmRulesOutput, error) {
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		var rules []engine.AlarmRuleView
		var err error
		if portalID != nil {
			rules, err = svc.ListPortalAlarmRuleViews(ctx, physSiteID, *portalID, subnets)
		} else {
			rules, err = svc.ListAlarmRules(ctx, physSiteID)
		}
		if err != nil {
			return nil, mapError(err)
		}
		out := &ListAlarmRulesOutput{}
		out.Body.Rules = rules
		return out, nil
	})

	type CreateAlarmRuleReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			RegisterMappingID         uuid.UUID `json:"registerMappingId" format:"uuid"`
			Name                      string    `json:"name" minLength:"1" maxLength:"120"`
			Condition                 string    `json:"condition" enum:"GT,GTE,LT,LTE,EQ,NEQ"`
			Threshold                 float64   `json:"threshold"`
			ClearDeadband             float64   `json:"clearDeadband,omitempty" minimum:"0"`
			HoldSeconds               int       `json:"holdSeconds,omitempty" minimum:"0" maximum:"86400"`
			PollIntervalSeconds       int       `json:"pollIntervalSeconds,omitempty" minimum:"1" maximum:"3600"`
			Severity                  string    `json:"severity,omitempty" enum:"INFO,WARNING,CRITICAL"`
			NotifyEmails              []string  `json:"notifyEmails,omitempty" maxItems:"50"`
			NotifyOnClear             bool      `json:"notifyOnClear,omitempty"`
			EmailSubjectTemplate      string    `json:"emailSubjectTemplate,omitempty" maxLength:"200"`
			EmailBodyTemplate         string    `json:"emailBodyTemplate,omitempty" maxLength:"4000"`
			ClearEmailSubjectTemplate string    `json:"clearEmailSubjectTemplate,omitempty" maxLength:"200"`
			ClearEmailBodyTemplate    string    `json:"clearEmailBodyTemplate,omitempty" maxLength:"4000"`
			EmailTimezone             string    `json:"emailTimezone,omitempty" maxLength:"64"`
			EmailIncludeDetails       *bool     `json:"emailIncludeDetails,omitempty"`
			IsActive                  *bool     `json:"isActive,omitempty"`
		}
	}
	type AlarmRuleOutput struct {
		Body engine.AlarmRuleView
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorCreateAlarmRule",
		Method:        http.MethodPost,
		Path:          "/api/v1/webview/sites/{siteId}/operator/alarm-rules",
		Summary:       "Create a latch/re-arm alarm rule evaluated in scaled units (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusCreated,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *CreateAlarmRuleReq) (*AlarmRuleOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, huma.Error400BadRequest("alarm rules must be created on the parent site and imported into this sub-site")
		}
		view, err := svc.CreateAlarmRule(ctx, physSiteID, engine.CreateAlarmRuleInput{
			RegisterMappingID:         in.Body.RegisterMappingID,
			Name:                      in.Body.Name,
			Condition:                 in.Body.Condition,
			Threshold:                 in.Body.Threshold,
			ClearDeadband:             in.Body.ClearDeadband,
			HoldSeconds:               in.Body.HoldSeconds,
			PollIntervalSeconds:       in.Body.PollIntervalSeconds,
			Severity:                  in.Body.Severity,
			NotifyEmails:              in.Body.NotifyEmails,
			NotifyOnClear:             in.Body.NotifyOnClear,
			EmailSubjectTemplate:      in.Body.EmailSubjectTemplate,
			EmailBodyTemplate:         in.Body.EmailBodyTemplate,
			ClearEmailSubjectTemplate: in.Body.ClearEmailSubjectTemplate,
			ClearEmailBodyTemplate:    in.Body.ClearEmailBodyTemplate,
			EmailTimezone:             in.Body.EmailTimezone,
			EmailIncludeDetails:       in.Body.EmailIncludeDetails,
			IsActive:                  in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &AlarmRuleOutput{Body: *view}, nil
	})

	type TestAlarmEmailReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		Body   struct {
			RegisterMappingID         uuid.UUID `json:"registerMappingId" format:"uuid"`
			RuleName                  string    `json:"ruleName,omitempty" maxLength:"120"`
			Condition                 string    `json:"condition" enum:"GT,GTE,LT,LTE,EQ,NEQ"`
			Threshold                 float64   `json:"threshold"`
			HoldSeconds               int       `json:"holdSeconds,omitempty" minimum:"0" maximum:"86400"`
			Severity                  string    `json:"severity,omitempty" enum:"INFO,WARNING,CRITICAL"`
			Mode                      string    `json:"mode,omitempty" enum:"TRIGGER,CLEAR"`
			EmailSubjectTemplate      string    `json:"emailSubjectTemplate,omitempty" maxLength:"200"`
			EmailBodyTemplate         string    `json:"emailBodyTemplate,omitempty" maxLength:"4000"`
			ClearEmailSubjectTemplate string    `json:"clearEmailSubjectTemplate,omitempty" maxLength:"200"`
			ClearEmailBodyTemplate    string    `json:"clearEmailBodyTemplate,omitempty" maxLength:"4000"`
			EmailTimezone             string    `json:"emailTimezone,omitempty" maxLength:"64"`
			EmailIncludeDetails       *bool     `json:"emailIncludeDetails,omitempty"`
		}
	}
	type TestAlarmEmailOutput struct {
		Body struct {
			SentTo string `json:"sentTo"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorTestAlarmEmail",
		Method:      http.MethodPost,
		Path:        "/api/v1/webview/sites/{siteId}/operator/alarm-rules/test-email",
		Summary:     "Render and send a rate-limited (1 per 30s) test alarm email (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *TestAlarmEmailReq) (*TestAlarmEmailOutput, error) {
		claims, _ := auth.ClaimsFromContext(ctx)
		userID, err := uuid.Parse(claims.Subject)
		if err != nil {
			return nil, huma.Error401Unauthorized("invalid token subject")
		}
		physSiteID, portalID, subnets := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.VerifyPortalMappingLinked(ctx, physSiteID, *portalID, subnets, in.Body.RegisterMappingID); err != nil {
				return nil, mapError(err)
			}
		}
		sentTo, err := svc.SendTestAlarmEmail(ctx, physSiteID, userID, claims.Email, engine.SendTestAlarmEmailInput{
			RegisterMappingID:         in.Body.RegisterMappingID,
			RuleName:                  in.Body.RuleName,
			Condition:                 in.Body.Condition,
			Threshold:                 in.Body.Threshold,
			HoldSeconds:               in.Body.HoldSeconds,
			Severity:                  in.Body.Severity,
			Mode:                      in.Body.Mode,
			EmailSubjectTemplate:      in.Body.EmailSubjectTemplate,
			EmailBodyTemplate:         in.Body.EmailBodyTemplate,
			ClearEmailSubjectTemplate: in.Body.ClearEmailSubjectTemplate,
			ClearEmailBodyTemplate:    in.Body.ClearEmailBodyTemplate,
			EmailTimezone:             in.Body.EmailTimezone,
			EmailIncludeDetails:       in.Body.EmailIncludeDetails,
		})
		if err != nil {
			return nil, mapError(err)
		}
		out := &TestAlarmEmailOutput{}
		out.Body.SentTo = sentTo
		return out, nil
	})

	type UpdateAlarmRuleReq struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		RuleID uuid.UUID `path:"ruleId" format:"uuid"`
		Body   struct {
			RegisterMappingID         *uuid.UUID `json:"registerMappingId,omitempty" format:"uuid"`
			Name                      *string    `json:"name,omitempty" minLength:"1" maxLength:"120"`
			Condition                 *string    `json:"condition,omitempty" enum:"GT,GTE,LT,LTE,EQ,NEQ"`
			Threshold                 *float64   `json:"threshold,omitempty"`
			ClearDeadband             *float64   `json:"clearDeadband,omitempty" minimum:"0"`
			HoldSeconds               *int       `json:"holdSeconds,omitempty" minimum:"0" maximum:"86400"`
			PollIntervalSeconds       *int       `json:"pollIntervalSeconds,omitempty" minimum:"1" maximum:"3600"`
			Severity                  *string    `json:"severity,omitempty" enum:"INFO,WARNING,CRITICAL"`
			NotifyEmails              *[]string  `json:"notifyEmails,omitempty" maxItems:"50"`
			NotifyOnClear             *bool      `json:"notifyOnClear,omitempty"`
			EmailSubjectTemplate      *string    `json:"emailSubjectTemplate,omitempty" maxLength:"200"`
			EmailBodyTemplate         *string    `json:"emailBodyTemplate,omitempty" maxLength:"4000"`
			ClearEmailSubjectTemplate *string    `json:"clearEmailSubjectTemplate,omitempty" maxLength:"200"`
			ClearEmailBodyTemplate    *string    `json:"clearEmailBodyTemplate,omitempty" maxLength:"4000"`
			EmailTimezone             *string    `json:"emailTimezone,omitempty" maxLength:"64"`
			EmailIncludeDetails       *bool      `json:"emailIncludeDetails,omitempty"`
			IsActive                  *bool      `json:"isActive,omitempty"`
		}
	}
	huma.Register(opGroup, huma.Operation{
		OperationID: "webviewOperatorUpdateAlarmRule",
		Method:      http.MethodPatch,
		Path:        "/api/v1/webview/sites/{siteId}/operator/alarm-rules/{ruleId}",
		Summary:     "Update an alarm rule (Site Operator)",
		Tags:        []string{"Site Operator - WebView"},
		Security:    []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *UpdateAlarmRuleReq) (*AlarmRuleOutput, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			return nil, errSubSiteReadOnly()
		}
		view, err := svc.UpdateAlarmRule(ctx, physSiteID, in.RuleID, engine.UpdateAlarmRuleInput{
			RegisterMappingID:         in.Body.RegisterMappingID,
			Name:                      in.Body.Name,
			Condition:                 in.Body.Condition,
			Threshold:                 in.Body.Threshold,
			ClearDeadband:             in.Body.ClearDeadband,
			HoldSeconds:               in.Body.HoldSeconds,
			PollIntervalSeconds:       in.Body.PollIntervalSeconds,
			Severity:                  in.Body.Severity,
			NotifyEmails:              in.Body.NotifyEmails,
			NotifyOnClear:             in.Body.NotifyOnClear,
			EmailSubjectTemplate:      in.Body.EmailSubjectTemplate,
			EmailBodyTemplate:         in.Body.EmailBodyTemplate,
			ClearEmailSubjectTemplate: in.Body.ClearEmailSubjectTemplate,
			ClearEmailBodyTemplate:    in.Body.ClearEmailBodyTemplate,
			EmailTimezone:             in.Body.EmailTimezone,
			EmailIncludeDetails:       in.Body.EmailIncludeDetails,
			IsActive:                  in.Body.IsActive,
		})
		if err != nil {
			return nil, mapError(err)
		}
		return &AlarmRuleOutput{Body: *view}, nil
	})

	type AlarmRuleIDInput struct {
		SiteID uuid.UUID `path:"siteId" format:"uuid"`
		RuleID uuid.UUID `path:"ruleId" format:"uuid"`
	}
	huma.Register(opGroup, huma.Operation{
		OperationID:   "webviewOperatorDeleteAlarmRule",
		Method:        http.MethodDelete,
		Path:          "/api/v1/webview/sites/{siteId}/operator/alarm-rules/{ruleId}",
		Summary:       "Delete an alarm rule on a site or detach it from a sub-site (Site Operator)",
		Tags:          []string{"Site Operator - WebView"},
		DefaultStatus: http.StatusNoContent,
		Security:      []map[string][]string{{"BearerAuth": {}}},
	}, func(ctx context.Context, in *AlarmRuleIDInput) (*struct{}, error) {
		physSiteID, portalID, _ := resolveOpScope(ctx, in.SiteID)
		if portalID != nil {
			if err := svc.UnlinkPortalAlarmRule(ctx, physSiteID, *portalID, in.RuleID); err != nil {
				return nil, mapError(err)
			}
			return nil, nil
		}
		if err := svc.DeleteAlarmRule(ctx, physSiteID, in.RuleID); err != nil {
			return nil, mapError(err)
		}
		return nil, nil
	})
}
