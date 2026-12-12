package alarm

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Embed IANA tzdata so time.LoadLocation works inside FROM scratch containers.
	"unicode/utf8"

	"wiredeck/pkg/mailgopher"
	"wiredeck/services/webview-engine/internal/models"
)

const (
	MaxEmailSubjectTemplateLen = 200
	MaxEmailBodyTemplateLen    = 4000
	MaxEmailTimezoneLen        = 64
	DefaultEmailTimezone       = "UTC"

	localTimeLayout = "2006-01-02 15:04:05 MST"
)

// AllowedTemplateVars defines the strict allowlist of {{variable}} tokens permitted in alarm email templates.
var AllowedTemplateVars = map[string]struct{}{
	"value":            {},
	"value_number":     {},
	"unit":             {},
	"delta":            {},
	"triggered_at":     {},
	"occurred_at":      {},
	"triggered_at_utc": {},
	"occurred_at_utc":  {},
	"cleared_at":       {},
	"cleared_at_utc":   {},
	"duration":         {},
	"hold_seconds":     {},
	"timezone":         {},
	"site_name":        {},
	"device_name":      {},
	"register_name":    {},
	"rule_name":        {},
	"severity":         {},
	"state":            {},
	"condition":        {},
	"threshold":        {},
	"threshold_number": {},
}

// ValidateTemplate verifies length bounds, balanced {{...}} delimiters, and strict variable allowlist compliance.
func ValidateTemplate(tmpl string, maxLen int) error {
	if tmpl == "" {
		return nil
	}
	if maxLen > 0 && utf8.RuneCountInString(tmpl) > maxLen {
		return fmt.Errorf("template exceeds maximum length of %d characters", maxLen)
	}
	for i := 0; i < len(tmpl); {
		openIdx := strings.Index(tmpl[i:], "{{")
		closeIdx := strings.Index(tmpl[i:], "}}")
		if closeIdx >= 0 && (openIdx < 0 || closeIdx < openIdx) {
			return fmt.Errorf("unmatched closing '}}' in template")
		}
		if openIdx < 0 {
			break
		}
		start := i + openIdx + 2
		endRel := strings.Index(tmpl[start:], "}}")
		if endRel < 0 {
			return fmt.Errorf("unclosed '{{' in template")
		}
		rawToken := tmpl[start : start+endRel]
		if strings.Contains(rawToken, "{{") || strings.ContainsAny(rawToken, "\r\n") {
			return fmt.Errorf("malformed placeholder '{{%s}}' in template", strings.TrimSpace(rawToken))
		}
		token := strings.TrimSpace(rawToken)
		if token == "" {
			return fmt.Errorf("empty '{{}}' placeholder in template")
		}
		if _, ok := AllowedTemplateVars[token]; !ok {
			return fmt.Errorf("unknown template variable \"{{%s}}\"", token)
		}
		i = start + endRel + 2
	}
	return nil
}

// ValidateTimezone normalizes an empty string to UTC and validates non-empty values against the embedded IANA tzdata.
func ValidateTimezone(raw string) (string, error) {
	tz := strings.TrimSpace(raw)
	if tz == "" {
		return DefaultEmailTimezone, nil
	}
	if len(tz) > MaxEmailTimezoneLen {
		return "", fmt.Errorf("timezone exceeds maximum length of %d characters", MaxEmailTimezoneLen)
	}
	if strings.EqualFold(tz, "local") {
		return "", fmt.Errorf("timezone %q is not allowed; specify an explicit IANA timezone such as UTC or Europe/Budapest", tz)
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return "", fmt.Errorf("invalid IANA timezone %q", tz)
	}
	return tz, nil
}

// RenderTemplate performs a single-pass non-recursive substitution of {{var}} tokens.
// When singleLine is true (email Subject), CR/LF characters are stripped to prevent header injection.
func RenderTemplate(tmpl string, vars map[string]string, singleLine bool) string {
	if tmpl == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(tmpl) + 64)
	for i := 0; i < len(tmpl); {
		openIdx := strings.Index(tmpl[i:], "{{")
		if openIdx < 0 {
			b.WriteString(tmpl[i:])
			break
		}
		b.WriteString(tmpl[i : i+openIdx])
		start := i + openIdx + 2
		endRel := strings.Index(tmpl[start:], "}}")
		if endRel < 0 {
			b.WriteString(tmpl[i+openIdx:])
			break
		}
		token := strings.TrimSpace(tmpl[start : start+endRel])
		if val, ok := vars[token]; ok {
			b.WriteString(val)
		} else {
			b.WriteString(tmpl[i+openIdx : start+endRel+2])
		}
		i = start + endRel + 2
	}
	out := b.String()
	if singleLine {
		out = strings.ReplaceAll(out, "\r", " ")
		out = strings.ReplaceAll(out, "\n", " ")
		out = strings.TrimSpace(out)
	}
	return out
}

// EmailTemplateConfig holds per-rule custom email template configuration.
type EmailTemplateConfig struct {
	SubjectTemplate      string
	BodyTemplate         string
	ClearSubjectTemplate string
	ClearBodyTemplate    string
	Timezone             string
	IncludeDetails       bool
}

// EmailRenderInput carries all event and template inputs needed to render an alarm trigger or clear email.
type EmailRenderInput struct {
	SiteName     string
	DeviceName   string
	RuleName     string
	RegisterName string
	Severity     string
	Condition    string
	Threshold    float64
	Value        float64
	Unit         string
	HoldSeconds  int
	IsClear      bool
	OccurredAt   time.Time
	TriggeredAt  time.Time
	ClearedAt    *time.Time
	Template     EmailTemplateConfig
}

func resolveLocation(tz string) (string, *time.Location) {
	tz = strings.TrimSpace(tz)
	if tz == "" || strings.EqualFold(tz, "local") {
		return DefaultEmailTimezone, time.UTC
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return DefaultEmailTimezone, time.UTC
	}
	return tz, loc
}

func formatSignedDelta(delta float64, unit string) string {
	if math.Abs(delta) <= floatEps {
		delta = 0
	}
	prefix := ""
	if delta > 0 {
		prefix = "+"
	}
	return prefix + formatVal(delta, unit)
}

func formatDurationHuman(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSec := int64(d.Round(time.Second) / time.Second)
	if totalSec < 60 {
		return fmt.Sprintf("%ds", totalSec)
	}
	h := totalSec / 3600
	m := (totalSec % 3600) / 60
	s := totalSec % 60
	if h > 0 {
		return fmt.Sprintf("%dh %02dm %02ds", h, m, s)
	}
	return fmt.Sprintf("%dm %02ds", m, s)
}

// BuildTemplateVars constructs the complete variable map for a trigger or clear alarm notification.
func BuildTemplateVars(in EmailRenderInput) map[string]string {
	tzName, loc := resolveLocation(in.Template.Timezone)

	triggered := in.TriggeredAt.UTC()
	occurred := in.OccurredAt.UTC()
	if occurred.IsZero() {
		if in.HoldSeconds > 0 && !triggered.IsZero() {
			occurred = triggered.Add(-time.Duration(in.HoldSeconds) * time.Second)
		} else {
			occurred = triggered
		}
	}

	state := models.AlarmStateActive
	clearedLocal := ""
	clearedUTC := ""
	dur := triggered.Sub(occurred)
	if in.IsClear {
		state = models.AlarmStateCleared
		if in.ClearedAt != nil && !in.ClearedAt.IsZero() {
			c := in.ClearedAt.UTC()
			clearedLocal = c.In(loc).Format(localTimeLayout)
			clearedUTC = c.Format(time.RFC3339)
			dur = c.Sub(occurred)
		}
	}

	return map[string]string{
		"value":            formatVal(in.Value, in.Unit),
		"value_number":     strconv.FormatFloat(in.Value, 'f', -1, 64),
		"unit":             in.Unit,
		"delta":            formatSignedDelta(in.Value-in.Threshold, in.Unit),
		"triggered_at":     triggered.In(loc).Format(localTimeLayout),
		"occurred_at":      occurred.In(loc).Format(localTimeLayout),
		"triggered_at_utc": triggered.Format(time.RFC3339),
		"occurred_at_utc":  occurred.Format(time.RFC3339),
		"cleared_at":       clearedLocal,
		"cleared_at_utc":   clearedUTC,
		"duration":         formatDurationHuman(dur),
		"hold_seconds":     strconv.Itoa(in.HoldSeconds),
		"timezone":         tzName,
		"site_name":        in.SiteName,
		"device_name":      in.DeviceName,
		"register_name":    in.RegisterName,
		"rule_name":        in.RuleName,
		"severity":         in.Severity,
		"state":            state,
		"condition":        ConditionSymbol(in.Condition),
		"threshold":        formatVal(in.Threshold, in.Unit),
		"threshold_number": strconv.FormatFloat(in.Threshold, 'f', -1, 64),
	}
}

// BuildAlarmEmail renders a complete mailgopher.Email for either a trigger or clear event,
// falling back to WireDeck's built-in subject and field table whenever custom templates are empty.
func BuildAlarmEmail(in EmailRenderInput) mailgopher.Email {
	vars := BuildTemplateVars(in)

	tag := in.Severity
	title := "Alarm Triggered"
	valueLabel := "Triggered Value"
	timeLabel := fmt.Sprintf("Triggered At (%s)", vars["timezone"])
	timeVal := vars["triggered_at"]
	color := severityColors[in.Severity]
	subjectTmpl := strings.TrimSpace(in.Template.SubjectTemplate)
	bodyTmpl := strings.TrimSpace(in.Template.BodyTemplate)

	if in.IsClear {
		tag = "CLEARED"
		title = "Alarm Cleared"
		valueLabel = "Recovered Value"
		timeLabel = fmt.Sprintf("Cleared At (%s)", vars["timezone"])
		timeVal = vars["cleared_at"]
		if timeVal == "" {
			timeVal = vars["triggered_at"]
		}
		color = "#059669"
		subjectTmpl = strings.TrimSpace(in.Template.ClearSubjectTemplate)
		bodyTmpl = strings.TrimSpace(in.Template.ClearBodyTemplate)
	}

	subject := fmt.Sprintf("[WireDeck][%s] %s - %s", tag, in.SiteName, in.RuleName)
	if subjectTmpl != "" {
		if rendered := RenderTemplate(subjectTmpl, vars, true); rendered != "" {
			subject = rendered
		}
	}

	body := ""
	if bodyTmpl != "" {
		body = RenderTemplate(bodyTmpl, vars, false)
	}

	var fields [][2]string
	if in.Template.IncludeDetails || body == "" {
		fields = append(fields, [2]string{"Site", in.SiteName})
		if strings.TrimSpace(in.DeviceName) != "" {
			fields = append(fields, [2]string{"Device", in.DeviceName})
		}
		fields = append(fields,
			[2]string{"Rule", in.RuleName},
			[2]string{"Register", in.RegisterName},
			[2]string{"Severity", in.Severity},
			[2]string{"Condition", ConditionSymbol(in.Condition) + " " + formatVal(in.Threshold, in.Unit)},
			[2]string{valueLabel, formatVal(in.Value, in.Unit)},
		)
		if vars["occurred_at"] != "" && vars["occurred_at"] != vars["triggered_at"] {
			fields = append(fields, [2]string{fmt.Sprintf("Occurred At (%s)", vars["timezone"]), vars["occurred_at"]})
		}
		fields = append(fields, [2]string{timeLabel, timeVal})
		if in.IsClear && vars["duration"] != "" {
			fields = append(fields, [2]string{"Duration", vars["duration"]})
		}
	}

	return mailgopher.Email{
		Subject: subject,
		Title:   title,
		Body:    body,
		Fields:  fields,
		Color:   color,
	}
}
