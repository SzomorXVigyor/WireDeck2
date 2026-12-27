package vconf

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"wiredeck/pkg/api"
)

const (
	FormatIdentifier = "wiredeck.webview.vconf"
	CurrentVersion   = 1
	MaxFileBytes     = 5 * 1024 * 1024 // 5 MiB
)

type Document struct {
	Format         string         `json:"format"`
	Version        int            `json:"version"`
	ExportedAt     time.Time      `json:"exportedAt"`
	SourceSiteName string         `json:"sourceSiteName,omitempty"`
	Devices        []Device       `json:"devices"`
	Mappings       []Mapping      `json:"mappings"`
	Dashboards     []Dashboard    `json:"dashboards"`
	HistoryEntries []HistoryEntry `json:"historyEntries"`
	AlarmRules     []AlarmRule    `json:"alarmRules"`
}

type Device struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	IsActive bool   `json:"isActive"`
}

type Mapping struct {
	DeviceName         string         `json:"deviceName"`
	Name               string         `json:"name"`
	ProtocolAttributes map[string]any `json:"protocolAttributes"`
	IsActive           bool           `json:"isActive"`
}

type Widget struct {
	Name         string         `json:"name"`
	WidgetType   string         `json:"widgetType"`
	RegisterName string         `json:"registerName,omitempty"`
	SortOrder    int            `json:"sortOrder"`
	Style        map[string]any `json:"style,omitempty"`
	Extra        map[string]any `json:"extra,omitempty"`
}

type Dashboard struct {
	Name           string         `json:"name"`
	IsDefault      bool           `json:"isDefault"`
	SortOrder      int            `json:"sortOrder"`
	PollIntervalMs int            `json:"pollIntervalMs"`
	Layout         map[string]any `json:"layout,omitempty"`
	Widgets        []Widget       `json:"widgets"`
}

type HistoryEntry struct {
	RegisterName        string `json:"registerName"`
	PollIntervalSeconds int    `json:"pollIntervalSeconds"`
	RetentionDays       int    `json:"retentionDays"`
	IsActive            bool   `json:"isActive"`
}

type AlarmRule struct {
	RegisterName              string   `json:"registerName"`
	Name                      string   `json:"name"`
	Condition                 string   `json:"condition"`
	Threshold                 float64  `json:"threshold"`
	ClearDeadband             float64  `json:"clearDeadband"`
	HoldSeconds               int      `json:"holdSeconds"`
	PollIntervalSeconds       int      `json:"pollIntervalSeconds"`
	Severity                  string   `json:"severity"`
	NotifyEmails              []string `json:"notifyEmails"`
	NotifyOnClear             bool     `json:"notifyOnClear"`
	EmailSubjectTemplate      string   `json:"emailSubjectTemplate,omitempty"`
	EmailBodyTemplate         string   `json:"emailBodyTemplate,omitempty"`
	ClearEmailSubjectTemplate string   `json:"clearEmailSubjectTemplate,omitempty"`
	ClearEmailBodyTemplate    string   `json:"clearEmailBodyTemplate,omitempty"`
	EmailTimezone             string   `json:"emailTimezone,omitempty"`
	EmailIncludeDetails       bool     `json:"emailIncludeDetails"`
	IsActive                  bool     `json:"isActive"`
}

// OverlapKey returns the canonical overlap resolution key for a given resource category and natural key.
func OverlapKey(category, naturalKey string) string {
	return category + ":" + naturalKey
}

// WidgetReferencedRegisterNames returns all unique portable register names referenced by w
// (both single-register RegisterName and multi-series graph Extra.series[*].registerName).
func WidgetReferencedRegisterNames(w Widget) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(raw string) {
		n := strings.TrimSpace(raw)
		if n == "" {
			return
		}
		if _, dup := seen[n]; dup {
			return
		}
		seen[n] = struct{}{}
		out = append(out, n)
	}
	add(w.RegisterName)
	if w.Extra != nil {
		if series, ok := w.Extra["series"].([]any); ok {
			for _, item := range series {
				if m, ok := item.(map[string]any); ok {
					if rn, ok := m["registerName"].(string); ok {
						add(rn)
					}
				}
			}
		}
	}
	return out
}

// DashboardReferencedRegisterNames returns all unique portable register names referenced by d's widgets.
func DashboardReferencedRegisterNames(d Dashboard) []string {
	seen := make(map[string]struct{})
	var out []string
	for _, w := range d.Widgets {
		for _, rn := range WidgetReferencedRegisterNames(w) {
			if _, dup := seen[rn]; dup {
				continue
			}
			seen[rn] = struct{}{}
			out = append(out, rn)
		}
	}
	if out == nil {
		return []string{}
	}
	return out
}

// Parse decodes and validates the structural integrity of a .vconf JSON document.
func Parse(raw []byte) (*Document, error) {
	cleaned := bytes.TrimSpace(bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF}))
	if len(cleaned) == 0 {
		return nil, api.NewValidationError("vconf file is empty")
	}
	if len(cleaned) > MaxFileBytes {
		return nil, api.NewValidationError("vconf file exceeds the 5 MiB limit")
	}

	var doc Document
	if err := json.Unmarshal(cleaned, &doc); err != nil {
		return nil, api.ValidationErrorf("invalid .vconf JSON: %v", err)
	}
	if doc.Format != FormatIdentifier {
		return nil, api.ValidationErrorf("unsupported .vconf format %q (expected %q)", doc.Format, FormatIdentifier)
	}
	if doc.Version != CurrentVersion {
		return nil, api.ValidationErrorf("unsupported .vconf version %d (supported: %d)", doc.Version, CurrentVersion)
	}

	if doc.Devices == nil {
		doc.Devices = []Device{}
	}
	if doc.Mappings == nil {
		doc.Mappings = []Mapping{}
	}
	if doc.Dashboards == nil {
		doc.Dashboards = []Dashboard{}
	}
	if doc.HistoryEntries == nil {
		doc.HistoryEntries = []HistoryEntry{}
	}
	if doc.AlarmRules == nil {
		doc.AlarmRules = []AlarmRule{}
	}

	seenDev := make(map[string]struct{}, len(doc.Devices))
	for i := range doc.Devices {
		doc.Devices[i].Name = strings.TrimSpace(doc.Devices[i].Name)
		doc.Devices[i].Host = strings.TrimSpace(doc.Devices[i].Host)
		if doc.Devices[i].Name == "" || len(doc.Devices[i].Name) > 100 {
			return nil, api.ValidationErrorf("device #%d has an invalid name", i+1)
		}
		if _, dup := seenDev[doc.Devices[i].Name]; dup {
			return nil, api.ValidationErrorf("duplicate device name %q in .vconf", doc.Devices[i].Name)
		}
		seenDev[doc.Devices[i].Name] = struct{}{}
	}

	seenMap := make(map[string]struct{}, len(doc.Mappings))
	for i := range doc.Mappings {
		doc.Mappings[i].Name = strings.TrimSpace(doc.Mappings[i].Name)
		doc.Mappings[i].DeviceName = strings.TrimSpace(doc.Mappings[i].DeviceName)
		if doc.Mappings[i].Name == "" || len(doc.Mappings[i].Name) > 100 {
			return nil, api.ValidationErrorf("register #%d has an invalid name", i+1)
		}
		if doc.Mappings[i].DeviceName == "" {
			return nil, api.ValidationErrorf("register %q is missing deviceName", doc.Mappings[i].Name)
		}
		if _, dup := seenMap[doc.Mappings[i].Name]; dup {
			return nil, api.ValidationErrorf("duplicate register name %q in .vconf", doc.Mappings[i].Name)
		}
		seenMap[doc.Mappings[i].Name] = struct{}{}
	}

	seenDash := make(map[string]struct{}, len(doc.Dashboards))
	for i := range doc.Dashboards {
		doc.Dashboards[i].Name = strings.TrimSpace(doc.Dashboards[i].Name)
		if doc.Dashboards[i].Name == "" || len(doc.Dashboards[i].Name) > 100 {
			return nil, api.ValidationErrorf("dashboard #%d has an invalid name", i+1)
		}
		if _, dup := seenDash[doc.Dashboards[i].Name]; dup {
			return nil, api.ValidationErrorf("duplicate dashboard name %q in .vconf", doc.Dashboards[i].Name)
		}
		seenDash[doc.Dashboards[i].Name] = struct{}{}
		if doc.Dashboards[i].Widgets == nil {
			doc.Dashboards[i].Widgets = []Widget{}
		}
		for j := range doc.Dashboards[i].Widgets {
			doc.Dashboards[i].Widgets[j].Name = strings.TrimSpace(doc.Dashboards[i].Widgets[j].Name)
			doc.Dashboards[i].Widgets[j].RegisterName = strings.TrimSpace(doc.Dashboards[i].Widgets[j].RegisterName)
		}
	}

	seenHist := make(map[string]struct{}, len(doc.HistoryEntries))
	for i := range doc.HistoryEntries {
		doc.HistoryEntries[i].RegisterName = strings.TrimSpace(doc.HistoryEntries[i].RegisterName)
		if doc.HistoryEntries[i].RegisterName == "" {
			return nil, api.ValidationErrorf("history entry #%d is missing registerName", i+1)
		}
		if _, dup := seenHist[doc.HistoryEntries[i].RegisterName]; dup {
			return nil, api.ValidationErrorf("duplicate history entry for register %q in .vconf", doc.HistoryEntries[i].RegisterName)
		}
		seenHist[doc.HistoryEntries[i].RegisterName] = struct{}{}
	}

	seenAlarm := make(map[string]struct{}, len(doc.AlarmRules))
	for i := range doc.AlarmRules {
		doc.AlarmRules[i].Name = strings.TrimSpace(doc.AlarmRules[i].Name)
		doc.AlarmRules[i].RegisterName = strings.TrimSpace(doc.AlarmRules[i].RegisterName)
		if !ValidName("alarm", doc.AlarmRules[i].Name) {
			return nil, api.ValidationErrorf("alarm rule #%d has an invalid name", i+1)
		}
		if doc.AlarmRules[i].RegisterName == "" {
			return nil, api.ValidationErrorf("alarm rule %q is missing registerName", doc.AlarmRules[i].Name)
		}
		if _, dup := seenAlarm[doc.AlarmRules[i].Name]; dup {
			return nil, api.ValidationErrorf("duplicate alarm rule name %q in .vconf", doc.AlarmRules[i].Name)
		}
		seenAlarm[doc.AlarmRules[i].Name] = struct{}{}
		if doc.AlarmRules[i].NotifyEmails == nil {
			doc.AlarmRules[i].NotifyEmails = []string{}
		}
	}

	if len(doc.Devices) == 0 && len(doc.Mappings) == 0 && len(doc.Dashboards) == 0 && len(doc.HistoryEntries) == 0 && len(doc.AlarmRules) == 0 {
		return nil, api.NewValidationError(".vconf file contains no resources")
	}
	return &doc, nil
}

var reNonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// SlugFilename generates a safe "<site-slug>-webview-<YYYYMMDD-HHMM>.vconf" filename.
func SlugFilename(siteName string, now time.Time) string {
	slug := strings.ToLower(strings.TrimSpace(siteName))
	slug = reNonSlug.ReplaceAllString(slug, "-")
	slug = strings.Trim(slug, "-")
	if slug == "" {
		slug = "site"
	}
	if len(slug) > 48 {
		slug = strings.TrimRight(slug[:48], "-")
	}
	return fmt.Sprintf("%s-webview-%s.vconf", slug, now.UTC().Format("20060102-1504"))
}

// ValidName applies the limit each resource has when created by hand: alarm rules 120 characters, the rest 100 bytes.
func ValidName(category, name string) bool {
	if category == "alarm" {
		return name != "" && utf8.RuneCountInString(name) <= 120
	}
	return name != "" && len(name) <= 100
}
