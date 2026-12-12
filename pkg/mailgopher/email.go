package mailgopher

import (
	"bytes"
	"html/template"
	"strings"
)

// Email is one transactional message. The plain-text and HTML bodies are both
// rendered from these fields, so the two parts cannot drift apart. Only
// Subject and Title are required; every other section is omitted when empty.
type Email struct {
	Subject string
	Title   string      // heading
	Body    string      // lead paragraph
	Fields  [][2]string // label/value rows
	Action  string      // button label ...
	URL     string      // ... and its target
	Note    string      // small print
	Color   string      // accent as a hex colour; defaults to the brand blue
}

// Text renders the plain-text part.
func (e Email) Text() string {
	var b strings.Builder
	b.WriteString(e.Title + "\n")
	if e.Body != "" {
		b.WriteString("\n" + e.Body + "\n")
	}
	if len(e.Fields) > 0 {
		b.WriteString("\n")
		for _, f := range e.Fields {
			b.WriteString(f[0] + ": " + f[1] + "\n")
		}
	}
	if e.URL != "" {
		b.WriteString("\n" + e.Action + ":\n" + e.URL + "\n")
	}
	if e.Note != "" {
		b.WriteString("\n" + e.Note + "\n")
	}
	return b.String()
}

// HTML renders the HTML part. Every field is escaped by html/template, so
// user-supplied values (site, rule and register names) cannot inject markup.
// It returns "" if rendering fails, in which case the mail goes out as text.
func (e Email) HTML() string {
	if e.Color == "" {
		e.Color = "#0284c7"
	}
	var b bytes.Buffer
	if err := emailTmpl.Execute(&b, e); err != nil {
		return ""
	}
	return b.String()
}

// Table layout and inline styles throughout: mail clients ignore most of
// modern CSS, and the width attribute is what Outlook reads instead of
// max-width.
var emailTmpl = template.Must(template.New("email").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<title>{{.Subject}}</title>
<style>body,table,td,a{font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif}</style>
</head>
<body style="margin:0;padding:0;background:#f1f5f9">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f1f5f9">
<tr><td align="center" style="padding:32px 16px">
<table role="presentation" width="560" cellpadding="0" cellspacing="0" style="width:100%;max-width:560px;background:#ffffff;border:1px solid #e2e8f0;border-radius:12px;overflow:hidden">
<tr><td style="height:4px;background:{{.Color}};font-size:0;line-height:0">&nbsp;</td></tr>
<tr><td style="padding:28px 32px 0;font-size:13px;font-weight:700;letter-spacing:.08em;text-transform:uppercase;color:#64748b">WireDeck</td></tr>
<tr><td style="padding:10px 32px 0;font-size:22px;line-height:1.3;font-weight:700;color:#0f172a">{{.Title}}</td></tr>
{{- if .Body}}
<tr><td style="padding:12px 32px 0;font-size:15px;line-height:1.6;color:#475569;white-space:pre-line">{{.Body}}</td></tr>
{{- end}}
{{- if .Fields}}
<tr><td style="padding:20px 32px 0">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:#f8fafc;border-radius:8px">
<tr><td colspan="2" style="height:6px;font-size:0;line-height:0">&nbsp;</td></tr>
{{- range .Fields}}
<tr>
<td style="padding:7px 16px;font-size:13px;color:#64748b;white-space:nowrap;vertical-align:top">{{index . 0}}</td>
<td align="right" style="padding:7px 16px;font-size:14px;font-weight:600;color:#0f172a">{{index . 1}}</td>
</tr>
{{- end}}
<tr><td colspan="2" style="height:6px;font-size:0;line-height:0">&nbsp;</td></tr>
</table>
</td></tr>
{{- end}}
{{- if .URL}}
<tr><td style="padding:24px 32px 0"><a href="{{.URL}}" style="display:inline-block;background:{{.Color}};color:#ffffff;font-size:15px;font-weight:600;text-decoration:none;padding:12px 24px;border-radius:8px">{{.Action}}</a></td></tr>
<tr><td style="padding:16px 32px 0;font-size:13px;line-height:1.5;color:#64748b">If the button does not work, copy this link into your browser:<br><a href="{{.URL}}" style="color:{{.Color}};word-break:break-all">{{.URL}}</a></td></tr>
{{- end}}
{{- if .Note}}
<tr><td style="padding:20px 32px 0;font-size:13px;line-height:1.5;color:#64748b">{{.Note}}</td></tr>
{{- end}}
<tr><td style="height:28px;font-size:0;line-height:0">&nbsp;</td></tr>
</table>
<table role="presentation" width="560" cellpadding="0" cellspacing="0" style="width:100%;max-width:560px">
<tr><td style="padding:16px 8px 0;font-size:12px;line-height:1.5;color:#94a3b8">This is an automated message from WireDeck.</td></tr>
</table>
</td></tr>
</table>
</body>
</html>
`))
