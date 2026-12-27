package models

import (
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
)

type Device struct {
	bun.BaseModel `bun:"table:devices,alias:d"`

	ID        uuid.UUID `bun:",pk,type:uuid,default:gen_random_uuid()"`
	SiteID    uuid.UUID `bun:",notnull,type:uuid"`
	Name      string    `bun:",notnull"`
	Host      string    `bun:",notnull,type:inet"`
	Port      int       `bun:",notnull,default:502"`
	Protocol  string    `bun:",notnull,default:'MODBUS_TCP'"`
	IsActive  bool      `bun:",notnull,default:true"`
	CreatedAt time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt time.Time `bun:",notnull,default:current_timestamp"`
}

// ModbusTCPAttributes are the protocol-defined attributes for MODBUS_TCP registers.
type ModbusTCPAttributes struct {
	SlaveAddress    int      `json:"slaveAddress"`
	FunctionCode    string   `json:"functionCode"`        // READ_COIL | READ_DISCRETE | READ_HOLDING | READ_INPUT
	RegisterAddress int      `json:"registerAddress"`     // 0..65535
	DataType        string   `json:"dataType"`            // BOOL | UINT16 | INT16 | UINT32 | INT32 | FLOAT32
	WordOrder       string   `json:"wordOrder"`           // BIG | LITTLE
	AccessMode      string   `json:"accessMode"`          // READ | READ_WRITE
	Unit            string   `json:"unit,omitempty"`      // Optional display/history unit (e.g. "C", "bar", "%")
	Precision       *int     `json:"precision,omitempty"` // Optional decimal shift 10^-x (-5..5)
	WriteMin        *float64 `json:"writeMin,omitempty"`  // Optional minimum allowed raw write value
	WriteMax        *float64 `json:"writeMax,omitempty"`  // Optional maximum allowed raw write value
}

// RegisterMapping binds a named signal to a Device; ProtocolAttributes is validated and normalized by the device's Provider.
type RegisterMapping struct {
	bun.BaseModel `bun:"table:register_mappings,alias:rm"`

	ID                 uuid.UUID      `bun:",pk,type:uuid,default:gen_random_uuid()"`
	DeviceID           uuid.UUID      `bun:",notnull,type:uuid"`
	SiteID             uuid.UUID      `bun:",notnull,type:uuid"`
	Name               string         `bun:",notnull"`
	ProtocolAttributes map[string]any `bun:",notnull,type:jsonb"`
	IsActive           bool           `bun:",notnull,default:true"`
	CreatedAt          time.Time      `bun:",notnull,default:current_timestamp"`
	UpdatedAt          time.Time      `bun:",notnull,default:current_timestamp"`
}

// HistoryEntry opts a RegisterMapping into background TimescaleDB archiving at PollIntervalSeconds for RetentionDays.
type HistoryEntry struct {
	bun.BaseModel `bun:"table:history_entries,alias:he"`

	ID                  uuid.UUID `bun:",pk,type:uuid,default:gen_random_uuid()"`
	SiteID              uuid.UUID `bun:",notnull,type:uuid"`
	RegisterMappingID   uuid.UUID `bun:",notnull,type:uuid"`
	PollIntervalSeconds int       `bun:",notnull,default:60"`
	RetentionDays       int       `bun:",notnull,default:30"`
	IsActive            bool      `bun:",notnull,default:true"`
	CreatedAt           time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt           time.Time `bun:",notnull,default:current_timestamp"`
}

type Dashboard struct {
	bun.BaseModel `bun:"table:dashboards,alias:db"`

	ID             uuid.UUID      `bun:",pk,type:uuid,default:gen_random_uuid()"`
	SiteID         uuid.UUID      `bun:",notnull,type:uuid"`
	PortalID       *uuid.UUID     `bun:",type:uuid"`
	Name           string         `bun:",notnull"`
	Layout         map[string]any `bun:",notnull,type:jsonb"`
	IsDefault      bool           `bun:",notnull,default:false"`
	SortOrder      int            `bun:",notnull,default:0"`
	PollIntervalMs int            `bun:",notnull,default:1000"`
	CreatedAt      time.Time      `bun:",notnull,default:current_timestamp"`
	UpdatedAt      time.Time      `bun:",notnull,default:current_timestamp"`

	Widgets []Widget `bun:"rel:has-many,join:id=dashboard_id"`
}

// PortalDeviceLink opts one parent physical site device into a sub-site portal.
type PortalDeviceLink struct {
	bun.BaseModel `bun:"table:portal_devices,alias:pd"`

	PortalID  uuid.UUID `bun:"portal_id,pk,type:uuid"`
	SiteID    uuid.UUID `bun:"site_id,notnull,type:uuid"`
	DeviceID  uuid.UUID `bun:"device_id,pk,type:uuid"`
	CreatedAt time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// PortalMappingLink opts one parent physical site register mapping into a sub-site portal.
type PortalMappingLink struct {
	bun.BaseModel `bun:"table:portal_register_mappings,alias:prm"`

	PortalID          uuid.UUID `bun:"portal_id,pk,type:uuid"`
	SiteID            uuid.UUID `bun:"site_id,notnull,type:uuid"`
	RegisterMappingID uuid.UUID `bun:"register_mapping_id,pk,type:uuid"`
	CreatedAt         time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// PortalHistoryLink opts one parent physical site history entry into a sub-site portal.
type PortalHistoryLink struct {
	bun.BaseModel `bun:"table:portal_history_entries,alias:phe"`

	PortalID       uuid.UUID `bun:"portal_id,pk,type:uuid"`
	SiteID         uuid.UUID `bun:"site_id,notnull,type:uuid"`
	HistoryEntryID uuid.UUID `bun:"history_entry_id,pk,type:uuid"`
	CreatedAt      time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// PortalAlarmLink opts one parent physical site alarm rule into a sub-site portal.
type PortalAlarmLink struct {
	bun.BaseModel `bun:"table:portal_alarm_rules,alias:par"`

	PortalID    uuid.UUID `bun:"portal_id,pk,type:uuid"`
	SiteID      uuid.UUID `bun:"site_id,notnull,type:uuid"`
	AlarmRuleID uuid.UUID `bun:"alarm_rule_id,pk,type:uuid"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// PortalDashboardLink opts one parent physical site dashboard into a sub-site portal as a reference.
type PortalDashboardLink struct {
	bun.BaseModel `bun:"table:portal_dashboards,alias:pdb"`

	PortalID    uuid.UUID `bun:"portal_id,pk,type:uuid"`
	SiteID      uuid.UUID `bun:"site_id,notnull,type:uuid"`
	DashboardID uuid.UUID `bun:"dashboard_id,pk,type:uuid"`
	SortOrder   int       `bun:"sort_order,notnull,default:0"`
	IsDefault   bool      `bun:"is_default,notnull,default:false"`
	CreatedAt   time.Time `bun:"created_at,notnull,default:current_timestamp"`
}

// Widget is a dashboard tile; RegisterMappingID is nil for multi-series graph widgets whose bindings live in Extra.series.
type Widget struct {
	bun.BaseModel `bun:"table:widgets,alias:w"`

	ID                uuid.UUID      `bun:",pk,type:uuid,default:gen_random_uuid()"`
	DashboardID       uuid.UUID      `bun:",notnull,type:uuid"`
	RegisterMappingID *uuid.UUID     `bun:",type:uuid"`
	Name              string         `bun:",notnull"`
	WidgetType        string         `bun:",notnull"`
	SortOrder         int            `bun:",notnull,default:0"`
	Style             map[string]any `bun:",notnull,type:jsonb"`
	Extra             map[string]any `bun:",notnull,type:jsonb"`
	CreatedAt         time.Time      `bun:",notnull,default:current_timestamp"`
	UpdatedAt         time.Time      `bun:",notnull,default:current_timestamp"`
}

const (
	AlarmCondGT  = "GT"
	AlarmCondGTE = "GTE"
	AlarmCondLT  = "LT"
	AlarmCondLTE = "LTE"
	AlarmCondEQ  = "EQ"
	AlarmCondNEQ = "NEQ"

	AlarmSeverityInfo     = "INFO"
	AlarmSeverityWarning  = "WARNING"
	AlarmSeverityCritical = "CRITICAL"

	AlarmStateActive  = "ACTIVE"
	AlarmStateCleared = "CLEARED"
)

// AlarmRule defines a threshold condition with optional hysteresis (ClearDeadband) and sustained violation delay (HoldSeconds).
type AlarmRule struct {
	bun.BaseModel `bun:"table:alarm_rules,alias:ar"`

	ID                  uuid.UUID `bun:",pk,type:uuid,default:gen_random_uuid()"`
	SiteID              uuid.UUID `bun:",notnull,type:uuid"`
	RegisterMappingID   uuid.UUID `bun:",notnull,type:uuid"`
	Name                string    `bun:",notnull"`
	Condition           string    `bun:",notnull"`
	Threshold           float64   `bun:",notnull"`
	ClearDeadband       float64   `bun:",notnull,default:0"`
	HoldSeconds         int       `bun:",notnull,default:0"`
	PollIntervalSeconds int       `bun:",notnull,default:10"`
	Severity            string    `bun:",notnull,default:'WARNING'"`
	NotifyEmails              []string  `bun:",notnull,array"`
	NotifyOnClear             bool      `bun:",notnull,default:false"`
	EmailSubjectTemplate      string    `bun:",notnull,default:''"`
	EmailBodyTemplate         string    `bun:",notnull,default:''"`
	ClearEmailSubjectTemplate string    `bun:",notnull,default:''"`
	ClearEmailBodyTemplate    string    `bun:",notnull,default:''"`
	EmailTimezone             string    `bun:",notnull,default:'UTC'"`
	EmailIncludeDetails       bool      `bun:",notnull,default:true"`
	IsActive                  bool      `bun:",notnull,default:true"`
	CreatedAt           time.Time `bun:",notnull,default:current_timestamp"`
	UpdatedAt           time.Time `bun:",notnull,default:current_timestamp"`
}

// AlarmEvent records an alarm incident; rule metadata (name, threshold, unit) is snapshotted at trigger time so history survives rule edits or deletion.
type AlarmEvent struct {
	bun.BaseModel `bun:"table:alarm_events,alias:ae"`

	ID                   uuid.UUID  `bun:",pk,type:uuid,default:gen_random_uuid()"`
	SiteID               uuid.UUID  `bun:",notnull,type:uuid"`
	RuleID               *uuid.UUID `bun:",type:uuid"`
	RegisterMappingID    *uuid.UUID `bun:",type:uuid"`
	RuleName             string     `bun:",notnull"`
	RegisterName         string     `bun:",notnull"`
	Condition            string     `bun:",notnull"`
	Threshold            float64    `bun:",notnull"`
	Unit                 string     `bun:",notnull,default:''"`
	Severity             string     `bun:",notnull"`
	State                string     `bun:",notnull"`
	IsStale              bool       `bun:",notnull,default:false"`
	OccurredAt           time.Time  `bun:",notnull,default:current_timestamp"`
	TriggeredAt          time.Time  `bun:",notnull,default:current_timestamp"`
	TriggeredValue       float64    `bun:",notnull"`
	LastValue            *float64
	PeakDelta            *float64
	ClearedAt            *time.Time
	ClearedValue         *float64
	AcknowledgedAt       *time.Time
	AcknowledgedByUserID *uuid.UUID `bun:",type:uuid"`
	AckNote              string     `bun:",notnull,default:''"`
	NotifiedAt           *time.Time
	NotifyFailed         bool   `bun:",notnull,default:false"`
	NotifyError          string `bun:",notnull,default:''"`
}

// AlarmPendingState is a hold timer for a rule that is currently violating its threshold.
// It is persisted in Valkey (not Postgres) so holds survive a webview-engine restart.
type AlarmPendingState struct {
	RuleID    uuid.UUID
	SiteID    uuid.UUID
	SinceAt   time.Time
	LastValue float64
}

const (
	WriteAuditStatusOK     = "OK"
	WriteAuditStatusFailed = "FAILED"
)

// WebviewWriteAudit records an operational WebView register write by a Site Member or Site Operator.
type WebviewWriteAudit struct {
	bun.BaseModel `bun:"table:webview_write_audits,alias:wwa"`

	ID                uuid.UUID  `bun:"id,pk,type:uuid,default:gen_random_uuid()"`
	SiteID            uuid.UUID  `bun:"site_id,notnull,type:uuid"`
	PortalID          *uuid.UUID `bun:"portal_id,type:uuid"`
	DeviceID          *uuid.UUID `bun:"device_id,type:uuid"`
	DeviceName        string     `bun:"device_name,notnull,default:''"`
	RegisterMappingID *uuid.UUID `bun:"register_mapping_id,type:uuid"`
	RegisterName      string     `bun:"register_name,notnull,default:''"`
	Unit              string     `bun:"unit,notnull,default:''"`
	Precision         int        `bun:"precision,notnull,default:0"`
	DataType          string     `bun:"data_type,notnull,default:''"`
	Value             float64    `bun:"value,notnull"`
	PulseMs           int        `bun:"pulse_ms,notnull,default:0"`
	Status            string     `bun:"status,notnull"`
	ErrorMessage      string     `bun:"error_message,notnull,default:''"`
	UserID            uuid.UUID  `bun:"user_id,notnull,type:uuid"`
	UserRole          string     `bun:"user_role,notnull,default:''"`
	CreatedAt         time.Time  `bun:"created_at,notnull,default:current_timestamp"`
}
