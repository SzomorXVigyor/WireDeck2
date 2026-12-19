import type { AlarmCondition, AlarmSeverity } from '../../../types/webview'

export const ALLOWED_TEMPLATE_VARS = new Set([
  'value',
  'value_number',
  'unit',
  'delta',
  'triggered_at',
  'occurred_at',
  'triggered_at_utc',
  'occurred_at_utc',
  'cleared_at',
  'cleared_at_utc',
  'duration',
  'hold_seconds',
  'timezone',
  'site_name',
  'device_name',
  'register_name',
  'rule_name',
  'severity',
  'state',
  'condition',
  'threshold',
  'threshold_number',
])

export const EUROPE_TIMEZONES = [
  'Europe/Amsterdam',
  'Europe/Athens',
  'Europe/Belgrade',
  'Europe/Berlin',
  'Europe/Bratislava',
  'Europe/Brussels',
  'Europe/Bucharest',
  'Europe/Budapest',
  'Europe/Copenhagen',
  'Europe/Dublin',
  'Europe/Helsinki',
  'Europe/Lisbon',
  'Europe/Ljubljana',
  'Europe/London',
  'Europe/Luxembourg',
  'Europe/Madrid',
  'Europe/Oslo',
  'Europe/Paris',
  'Europe/Prague',
  'Europe/Riga',
  'Europe/Rome',
  'Europe/Sofia',
  'Europe/Stockholm',
  'Europe/Tallinn',
  'Europe/Vienna',
  'Europe/Vilnius',
  'Europe/Warsaw',
  'Europe/Zagreb',
  'Europe/Zurich',
]

export function defaultEuropeTimezone(): string {
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (tz && EUROPE_TIMEZONES.includes(tz)) return tz
  } catch {
    // Fallback below
  }
  return 'Europe/Budapest'
}

export function conditionSymbol(c: AlarmCondition): string {
  switch (c) {
    case 'GT':
      return '>'
    case 'GTE':
      return '>='
    case 'LT':
      return '<'
    case 'LTE':
      return '<='
    case 'EQ':
      return '=='
    case 'NEQ':
      return '!='
    default:
      return c
  }
}

export function severityAccent(sev: AlarmSeverity, isClear: boolean): string {
  if (isClear) return '#059669'
  if (sev === 'CRITICAL') return '#e11d48'
  if (sev === 'WARNING') return '#d97706'
  return '#0284c7'
}

export function formatInTimezone(date: Date, tz: string): string {
  try {
    const fmt = new Intl.DateTimeFormat('sv-SE', {
      timeZone: tz || 'Europe/Budapest',
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      timeZoneName: 'short',
      hour12: false,
    })
    return fmt.format(date)
  } catch {
    return date.toISOString().replace('T', ' ').slice(0, 19) + ' UTC'
  }
}

export function formatDuration(sec: number): string {
  const s = Math.max(0, Math.round(sec))
  if (s < 60) return `${s}s`
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const rem = s % 60
  if (h > 0) return `${h}h ${String(m).padStart(2, '0')}m ${String(rem).padStart(2, '0')}s`
  return `${m}m ${String(rem).padStart(2, '0')}s`
}

export type TemplateValidationIssue =
  | { kind: 'maxLength'; max: number }
  | { kind: 'unmatchedClose' }
  | { kind: 'unclosedOpen' }
  | { kind: 'malformed'; token: string }
  | { kind: 'empty' }
  | { kind: 'unknownVar'; token: string }

export function validateTemplateSyntax(tmpl: string, maxLen: number): TemplateValidationIssue | null {
  if (!tmpl) return null
  if (tmpl.length > maxLen) {
    return { kind: 'maxLength', max: maxLen }
  }
  for (let i = 0; i < tmpl.length; ) {
    const openIdx = tmpl.indexOf('{{', i)
    const closeIdx = tmpl.indexOf('}}', i)
    if (closeIdx >= 0 && (openIdx < 0 || closeIdx < openIdx)) {
      return { kind: 'unmatchedClose' }
    }
    if (openIdx < 0) break
    const start = openIdx + 2
    const end = tmpl.indexOf('}}', start)
    if (end < 0) {
      return { kind: 'unclosedOpen' }
    }
    const raw = tmpl.slice(start, end)
    if (raw.includes('{{') || raw.includes('\n') || raw.includes('\r')) {
      return { kind: 'malformed', token: raw.trim() }
    }
    const token = raw.trim()
    if (!token) {
      return { kind: 'empty' }
    }
    if (!ALLOWED_TEMPLATE_VARS.has(token)) {
      return { kind: 'unknownVar', token }
    }
    i = end + 2
  }
  return null
}

export function formatTemplateIssue(
  issue: TemplateValidationIssue | null,
  t: (key: string, named?: Record<string, unknown>) => string,
): string | null {
  if (!issue) return null
  switch (issue.kind) {
    case 'maxLength':
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.maxLength', { max: issue.max })
    case 'unmatchedClose':
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.unmatchedClose')
    case 'unclosedOpen':
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.unclosedOpen')
    case 'malformed':
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.malformed', { token: issue.token })
    case 'empty':
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.empty')
    case 'unknownVar':
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.unknownVar', { token: issue.token })
  }
}

export function renderLocalTemplate(tmpl: string, vars: Record<string, string>, singleLine: boolean): string {
  let out = ''
  for (let i = 0; i < tmpl.length; ) {
    const openIdx = tmpl.indexOf('{{', i)
    if (openIdx < 0) {
      out += tmpl.slice(i)
      break
    }
    out += tmpl.slice(i, openIdx)
    const start = openIdx + 2
    const end = tmpl.indexOf('}}', start)
    if (end < 0) {
      out += tmpl.slice(openIdx)
      break
    }
    const token = tmpl.slice(start, end).trim()
    out += Object.prototype.hasOwnProperty.call(vars, token) ? vars[token] : tmpl.slice(openIdx, end + 2)
    i = end + 2
  }
  if (singleLine) {
    out = out.replace(/[\r\n]+/g, ' ').trim()
  }
  return out
}

const SIMPLE_EMAIL_RE = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

export function parseRecipientEmails(raw: string, existing: string[]): { next: string[]; invalid: string[] } {
  const parts = raw.trim().split(/[\s,;]+/).filter(Boolean)
  const invalid: string[] = []
  const next = [...existing]
  for (const part of parts) {
    const norm = part.toLowerCase()
    if (!SIMPLE_EMAIL_RE.test(norm)) {
      invalid.push(part)
      continue
    }
    if (!next.includes(norm) && next.length < 50) {
      next.push(norm)
    }
  }
  return { next, invalid }
}

export interface AlarmEmailPreviewInput {
  isClear: boolean
  condition: AlarmCondition
  severity: AlarmSeverity
  threshold: string
  holdSeconds: string
  unit: string
  timezone: string
  siteName: string
  deviceName: string
  registerName: string
  ruleName: string
  subjectTemplate: string
  bodyTemplate: string
  includeDetails: boolean
}

export interface AlarmEmailPreview {
  title: string
  color: string
  subject: string
  body: string
  fields: Array<[string, string]>
}

export function buildAlarmEmailPreview(input: AlarmEmailPreviewInput): AlarmEmailPreview {
  const { isClear, condition, severity, unit } = input
  const parsedThresh = Number(input.threshold)
  const thresh = Number.isFinite(parsedThresh) ? parsedThresh : 0
  const parsedHold = Number(input.holdSeconds || '0')
  const hold = Number.isFinite(parsedHold) && parsedHold > 0 ? Math.round(parsedHold) : 0

  const deltaStep = thresh === 0 ? 1 : 5
  let sampleVal = thresh + deltaStep
  if (condition === 'GT' || condition === 'GTE') {
    sampleVal = isClear ? thresh - deltaStep : thresh + deltaStep
  } else if (condition === 'LT' || condition === 'LTE') {
    sampleVal = isClear ? thresh + deltaStep : thresh - deltaStep
  } else if (condition === 'EQ') {
    sampleVal = isClear ? thresh + 1 : thresh
  } else if (condition === 'NEQ') {
    sampleVal = isClear ? thresh : thresh + 1
  }

  const fmtVal = (n: number) => (unit ? `${n} ${unit}` : String(n))
  const diff = Number((sampleVal - thresh).toFixed(4))
  const deltaStr = `${diff > 0 ? '+' : ''}${fmtVal(diff)}`

  const now = new Date()
  const triggeredDate = isClear ? new Date(now.getTime() - 5 * 60 * 1000) : now
  const occurredDate = new Date(triggeredDate.getTime() - hold * 1000)
  const tz = input.timezone || defaultEuropeTimezone()

  const vars: Record<string, string> = {
    value: fmtVal(sampleVal),
    value_number: String(sampleVal),
    unit,
    delta: deltaStr,
    triggered_at: formatInTimezone(triggeredDate, tz),
    occurred_at: formatInTimezone(occurredDate, tz),
    triggered_at_utc: triggeredDate.toISOString().replace(/\.\d{3}Z$/, 'Z'),
    occurred_at_utc: occurredDate.toISOString().replace(/\.\d{3}Z$/, 'Z'),
    cleared_at: isClear ? formatInTimezone(now, tz) : '',
    cleared_at_utc: isClear ? now.toISOString().replace(/\.\d{3}Z$/, 'Z') : '',
    duration: formatDuration(isClear ? (now.getTime() - occurredDate.getTime()) / 1000 : hold),
    hold_seconds: String(hold),
    timezone: tz,
    site_name: input.siteName || 'Site',
    device_name: input.deviceName || '',
    register_name: input.registerName || 'Register',
    rule_name: input.ruleName.trim() || 'Alarm Rule',
    severity,
    state: isClear ? 'CLEARED' : 'ACTIVE',
    condition: conditionSymbol(condition),
    threshold: fmtVal(thresh),
    threshold_number: String(thresh),
  }

  const tag = isClear ? 'CLEARED' : severity
  const defaultSubject = `[WireDeck][${tag}] ${vars.site_name} - ${vars.rule_name}`
  const renderedSubj = input.subjectTemplate.trim()
    ? renderLocalTemplate(input.subjectTemplate.trim(), vars, true) || defaultSubject
    : defaultSubject
  const renderedBody = input.bodyTemplate.trim()
    ? renderLocalTemplate(input.bodyTemplate.trim(), vars, false)
    : ''

  const fields: Array<[string, string]> = []
  if (input.includeDetails || !renderedBody) {
    fields.push(['Site', vars.site_name])
    if (vars.device_name) fields.push(['Device', vars.device_name])
    fields.push(
      ['Rule', vars.rule_name],
      ['Register', vars.register_name],
      ['Severity', vars.severity],
      ['Condition', `${vars.condition} ${vars.threshold}`],
      [isClear ? 'Recovered Value' : 'Triggered Value', vars.value],
    )
    if (vars.occurred_at !== vars.triggered_at) {
      fields.push([`Occurred At (${vars.timezone})`, vars.occurred_at])
    }
    fields.push([
      isClear ? `Cleared At (${vars.timezone})` : `Triggered At (${vars.timezone})`,
      isClear ? vars.cleared_at : vars.triggered_at,
    ])
    if (isClear && vars.duration) {
      fields.push(['Duration', vars.duration])
    }
  }

  return {
    title: isClear ? 'Alarm Cleared' : 'Alarm Triggered',
    color: severityAccent(severity, isClear),
    subject: renderedSubj,
    body: renderedBody,
    fields,
  }
}
