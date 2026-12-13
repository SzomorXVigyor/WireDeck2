<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { ArrowLeft, Bell, Mail, Save, Send, X } from 'lucide-vue-next'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import NumericTextInput from '../../components/NumericTextInput.vue'
import RegisterPicker from '../../components/RegisterPicker.vue'
import { apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { SiteMember } from '../../types/iam'
import type {
  AlarmCondition,
  AlarmRule,
  AlarmSeverity,
  RegisterMapping,
  WebviewDevice,
} from '../../types/webview'
import {
  firstError,
  validateIntegerRange,
  validateNumberRange,
  validateRequiredText,
} from '../../utils/validation'

const ALLOWED_VARS = new Set([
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

const EUROPE_TIMEZONES = [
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

function defaultEuropeTimezone(): string {
  try {
    const tz = Intl.DateTimeFormat().resolvedOptions().timeZone
    if (tz && EUROPE_TIMEZONES.includes(tz)) return tz
  } catch {
    // Fallback below
  }
  return 'Europe/Budapest'
}

const route = useRoute()
const router = useRouter()
const { t } = useI18n()
const auth = useAuthStore()
const siteStore = useSiteStore()
const toast = useToastStore()

const siteId = computed(() => String(route.params.siteId || ''))
const ruleId = computed(() => (typeof route.params.ruleId === 'string' ? route.params.ruleId : ''))
const isCreateMode = computed(() => !ruleId.value)
const site = computed(() => siteStore.byId(siteId.value))
const siteName = computed(() => (site.value ? siteStore.displayName(site.value) : siteId.value))
const backRoute = computed(() => `/sites/${siteId.value}/manage/webview?tab=alarms`)

type MainTab = 'trigger' | 'email'
function resolveInitialTab(): MainTab {
  return route.query.tab === 'email' ? 'email' : 'trigger'
}
const mainTab = ref<MainTab>(resolveInitialTab())

const loading = ref(true)
const saving = ref(false)
const notFound = ref(false)
const loadedRule = ref<AlarmRule | null>(null)

const devices = ref<WebviewDevice[]>([])
const mappings = ref<RegisterMapping[]>([])
const members = ref<SiteMember[]>([])

const deviceMap = computed<Record<string, WebviewDevice>>(() => {
  const map: Record<string, WebviewDevice> = {}
  for (const d of devices.value) map[d.id] = d
  return map
})

const mappingMap = computed<Record<string, RegisterMapping>>(() => {
  const map: Record<string, RegisterMapping> = {}
  for (const m of mappings.value) map[m.id] = m
  return map
})

// Trigger / rule form state
const alarmName = ref('')
const alarmMappingId = ref('')
const alarmCondition = ref<AlarmCondition>('GT')
const alarmThreshold = ref('0')
const alarmDeadband = ref('0')
const alarmHoldSec = ref('0')
const alarmPollSec = ref('10')
const alarmSeverity = ref<AlarmSeverity>('WARNING')
const alarmEmails = ref<string[]>([])
const alarmEmailDraft = ref('')
const alarmEmailErr = ref<string | null>(null)
const alarmNotifyOnClear = ref(false)
const alarmActive = ref(true)
const submitted = ref(false)
const touched = ref<Record<string, boolean>>({})

// Email template state
const emailTab = ref<'TRIGGER' | 'CLEAR'>('TRIGGER')
const subjectTemplate = ref('')
const bodyTemplate = ref('')
const clearSubjectTemplate = ref('')
const clearBodyTemplate = ref('')
const timezone = ref(defaultEuropeTimezone())
const includeDetails = ref(true)

const subjectInputRef = ref<HTMLInputElement | null>(null)
const bodyInputRef = ref<HTMLTextAreaElement | null>(null)
const activeField = ref<'subject' | 'body'>('body')

// Test email state
const testRecipient = ref('')
const sendingTest = ref(false)
const cooldownSec = ref(0)
let cooldownTimer: ReturnType<typeof setInterval> | null = null

const ALARM_SEVERITY_OPTIONS = computed<SelectOption<AlarmSeverity>[]>(() => [
  { value: 'CRITICAL', label: t('operator.alarms.filters.critical') },
  { value: 'WARNING', label: t('operator.alarms.filters.warning') },
  { value: 'INFO', label: t('operator.alarms.filters.info') },
])

const ALARM_CONDITION_OPTIONS = computed<SelectOption<AlarmCondition>[]>(() => [
  { value: 'GT', label: t('siteAdmin.webviewManage.options.condGT') },
  { value: 'GTE', label: t('siteAdmin.webviewManage.options.condGTE') },
  { value: 'LT', label: t('siteAdmin.webviewManage.options.condLT') },
  { value: 'LTE', label: t('siteAdmin.webviewManage.options.condLTE') },
  { value: 'EQ', label: t('siteAdmin.webviewManage.options.condEQ') },
  { value: 'NEQ', label: t('siteAdmin.webviewManage.options.condNEQ') },
])

const timezoneOptions = computed<SelectOption<string>[]>(() =>
  EUROPE_TIMEZONES.map((tz) => ({ value: tz, label: tz })),
)

const boundMapping = computed(() => (alarmMappingId.value ? mappingMap.value[alarmMappingId.value] ?? null : null))
const boundDeviceName = computed(() => {
  const m = boundMapping.value
  if (m?.deviceId && deviceMap.value[m.deviceId]) return deviceMap.value[m.deviceId].name
  return loadedRule.value?.deviceName || ''
})
const boundRegisterName = computed(() => boundMapping.value?.name || loadedRule.value?.registerName || '')
const boundUnit = computed(() => boundMapping.value?.protocolAttributes?.unit || loadedRule.value?.unit || '')
const needsDeadband = computed(() => alarmCondition.value !== 'EQ' && alarmCondition.value !== 'NEQ')

// Trigger validation
const triggerErrors = computed(() => ({
  name: validateRequiredText(alarmName.value, t('siteAdmin.webviewManage.alarms.modal.ruleNameField'), { min: 1, max: 120 }),
  mappingId: alarmMappingId.value ? null : t('siteAdmin.webviewManage.alarms.modal.selectRegisterError'),
  threshold: validateNumberRange(alarmThreshold.value, t('siteAdmin.webviewManage.alarms.modal.thresholdField'), undefined, undefined, { required: true }),
  deadband: needsDeadband.value
    ? validateNumberRange(alarmDeadband.value || '0', t('siteAdmin.webviewManage.alarms.modal.deadbandField'), 0, undefined, { required: false })
    : null,
  holdSec: validateIntegerRange(alarmHoldSec.value || '0', t('siteAdmin.webviewManage.alarms.modal.holdTimeField'), 0, 86400, { required: false }),
  pollSec: validateIntegerRange(alarmPollSec.value || '10', t('siteAdmin.webviewManage.alarms.modal.pollIntervalField'), 1, 3600, { required: true }),
}))

function showTriggerErr(field: 'name' | 'mappingId' | 'threshold' | 'deadband' | 'holdSec' | 'pollSec'): string | null {
  return submitted.value || touched.value[field] ? triggerErrors.value[field] : null
}

const hasTriggerErrors = computed(() => Boolean(firstError(triggerErrors.value) || alarmEmailErr.value))

// Email recipients helpers
const simpleEmailRe = /^[^\s@]+@[^\s@]+\.[^\s@]+$/

function addAlarmEmailsFromDraft() {
  alarmEmailErr.value = null
  const raw = alarmEmailDraft.value.trim()
  if (!raw) return
  const parts = raw.split(/[\s,;]+/).filter(Boolean)
  const invalid: string[] = []
  const next = [...alarmEmails.value]
  for (const part of parts) {
    const norm = part.toLowerCase()
    if (!simpleEmailRe.test(norm)) {
      invalid.push(part)
      continue
    }
    if (!next.includes(norm) && next.length < 50) {
      next.push(norm)
    }
  }
  alarmEmails.value = next
  if (invalid.length > 0) {
    alarmEmailErr.value = t('siteAdmin.webviewManage.alarms.modal.invalidEmailList', { list: invalid.join(', ') })
    alarmEmailDraft.value = invalid.join(', ')
  } else {
    alarmEmailDraft.value = ''
  }
}

const availableMembers = computed(() =>
  members.value.filter((m) => !alarmEmails.value.includes(m.email.toLowerCase())),
)

function addMemberEmailQuick(email: string) {
  const norm = email.trim().toLowerCase()
  if (!norm || alarmEmails.value.includes(norm) || alarmEmails.value.length >= 50) return
  alarmEmails.value = [...alarmEmails.value, norm]
}

function removeAlarmEmail(email: string) {
  alarmEmails.value = alarmEmails.value.filter((e) => e !== email)
}

// Email template computed bindings & validation
const currentSubject = computed({
  get: () => (emailTab.value === 'CLEAR' ? clearSubjectTemplate.value : subjectTemplate.value),
  set: (v: string) => {
    if (emailTab.value === 'CLEAR') clearSubjectTemplate.value = v
    else subjectTemplate.value = v
  },
})

const currentBody = computed({
  get: () => (emailTab.value === 'CLEAR' ? clearBodyTemplate.value : bodyTemplate.value),
  set: (v: string) => {
    if (emailTab.value === 'CLEAR') clearBodyTemplate.value = v
    else bodyTemplate.value = v
  },
})

function validateTemplateLocal(tmpl: string, maxLen: number): string | null {
  if (!tmpl) return null
  if (tmpl.length > maxLen) {
    return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.maxLength', { max: maxLen })
  }
  for (let i = 0; i < tmpl.length; ) {
    const openIdx = tmpl.indexOf('{{', i)
    const closeIdx = tmpl.indexOf('}}', i)
    if (closeIdx >= 0 && (openIdx < 0 || closeIdx < openIdx)) {
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.unmatchedClose')
    }
    if (openIdx < 0) break
    const start = openIdx + 2
    const end = tmpl.indexOf('}}', start)
    if (end < 0) {
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.unclosedOpen')
    }
    const raw = tmpl.slice(start, end)
    if (raw.includes('{{') || raw.includes('\n') || raw.includes('\r')) {
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.malformed', { token: raw.trim() })
    }
    const token = raw.trim()
    if (!token) {
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.empty')
    }
    if (!ALLOWED_VARS.has(token)) {
      return t('siteAdmin.webviewManage.alarms.emailTemplate.errors.unknownVar', { token })
    }
    i = end + 2
  }
  return null
}

const triggerSubjectErr = computed(() => validateTemplateLocal(subjectTemplate.value, 200))
const triggerBodyErr = computed(() => validateTemplateLocal(bodyTemplate.value, 4000))
const clearSubjectErr = computed(() => validateTemplateLocal(clearSubjectTemplate.value, 200))
const clearBodyErr = computed(() => validateTemplateLocal(clearBodyTemplate.value, 4000))

const subjectError = computed(() =>
  alarmNotifyOnClear.value && emailTab.value === 'CLEAR' ? clearSubjectErr.value : triggerSubjectErr.value,
)
const bodyError = computed(() =>
  alarmNotifyOnClear.value && emailTab.value === 'CLEAR' ? clearBodyErr.value : triggerBodyErr.value,
)
const firstEmailError = computed(() => {
  const trig = triggerSubjectErr.value || triggerBodyErr.value
  if (trig) return trig
  if (!alarmNotifyOnClear.value) return null
  return clearSubjectErr.value || clearBodyErr.value
})

interface VarGroup {
  id: 'value' | 'time' | 'context'
  vars: string[]
}

const variableGroups = computed<VarGroup[]>(() => [
  {
    id: 'value',
    vars: ['value', 'value_number', 'unit', 'delta'],
  },
  {
    id: 'time',
    vars:
      emailTab.value === 'CLEAR'
        ? ['occurred_at', 'triggered_at', 'cleared_at', 'duration', 'hold_seconds', 'occurred_at_utc', 'triggered_at_utc']
        : ['occurred_at', 'triggered_at', 'duration', 'hold_seconds', 'occurred_at_utc', 'triggered_at_utc'],
  },
  {
    id: 'context',
    vars: ['site_name', 'device_name', 'register_name', 'rule_name', 'severity', 'condition', 'threshold', 'state', 'timezone'],
  },
])

function insertVariable(varName: string) {
  const token = `{{${varName}}}`
  const isSubj = activeField.value === 'subject'
  const el = isSubj ? subjectInputRef.value : bodyInputRef.value
  const current = isSubj ? currentSubject.value : currentBody.value

  if (el && typeof el.selectionStart === 'number' && typeof el.selectionEnd === 'number') {
    const start = el.selectionStart
    const end = el.selectionEnd
    const next = current.slice(0, start) + token + current.slice(end)
    if (isSubj) currentSubject.value = next
    else currentBody.value = next
    void nextTick(() => {
      el.focus()
      const pos = start + token.length
      el.setSelectionRange(pos, pos)
    })
    return
  }

  const next = current ? `${current}${current.endsWith(' ') || current.endsWith('\n') ? '' : ' '}${token}` : token
  if (isSubj) currentSubject.value = next
  else currentBody.value = next
}

function conditionSymbol(c: AlarmCondition): string {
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

function severityAccent(sev: AlarmSeverity, isClear: boolean): string {
  if (isClear) return '#059669'
  if (sev === 'CRITICAL') return '#e11d48'
  if (sev === 'WARNING') return '#d97706'
  return '#0284c7'
}

function formatInTimezone(date: Date, tz: string): string {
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

function formatDuration(sec: number): string {
  const s = Math.max(0, Math.round(sec))
  if (s < 60) return `${s}s`
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const rem = s % 60
  if (h > 0) return `${h}h ${String(m).padStart(2, '0')}m ${String(rem).padStart(2, '0')}s`
  return `${m}m ${String(rem).padStart(2, '0')}s`
}

function renderLocalTemplate(tmpl: string, vars: Record<string, string>, singleLine: boolean): string {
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

const preview = computed(() => {
  const isClear = emailTab.value === 'CLEAR'
  const cond = alarmCondition.value
  const sev = alarmSeverity.value
  const parsedThresh = Number(alarmThreshold.value)
  const thresh = Number.isFinite(parsedThresh) ? parsedThresh : 0
  const parsedHold = Number(alarmHoldSec.value || '0')
  const hold = Number.isFinite(parsedHold) && parsedHold > 0 ? Math.round(parsedHold) : 0
  const unit = boundUnit.value

  const deltaStep = thresh === 0 ? 1 : 5
  let sampleVal = thresh + deltaStep
  if (cond === 'GT' || cond === 'GTE') {
    sampleVal = isClear ? thresh - deltaStep : thresh + deltaStep
  } else if (cond === 'LT' || cond === 'LTE') {
    sampleVal = isClear ? thresh + deltaStep : thresh - deltaStep
  } else if (cond === 'EQ') {
    sampleVal = isClear ? thresh + 1 : thresh
  } else if (cond === 'NEQ') {
    sampleVal = isClear ? thresh : thresh + 1
  }

  const fmtVal = (n: number) => (unit ? `${n} ${unit}` : String(n))
  const diff = Number((sampleVal - thresh).toFixed(4))
  const deltaStr = `${diff > 0 ? '+' : ''}${fmtVal(diff)}`

  const now = new Date()
  const triggeredDate = isClear ? new Date(now.getTime() - 5 * 60 * 1000) : now
  const occurredDate = new Date(triggeredDate.getTime() - hold * 1000)
  const tz = timezone.value || defaultEuropeTimezone()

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
    site_name: siteName.value || 'Site',
    device_name: boundDeviceName.value || '',
    register_name: boundRegisterName.value || 'Register',
    rule_name: alarmName.value.trim() || 'Alarm Rule',
    severity: sev,
    state: isClear ? 'CLEARED' : 'ACTIVE',
    condition: conditionSymbol(cond),
    threshold: fmtVal(thresh),
    threshold_number: String(thresh),
  }

  const tag = isClear ? 'CLEARED' : sev
  const defaultSubject = `[WireDeck][${tag}] ${vars.site_name} - ${vars.rule_name}`
  const renderedSubj = currentSubject.value.trim()
    ? renderLocalTemplate(currentSubject.value.trim(), vars, true) || defaultSubject
    : defaultSubject
  const renderedBody = currentBody.value.trim()
    ? renderLocalTemplate(currentBody.value.trim(), vars, false)
    : ''

  const fields: Array<[string, string]> = []
  if (includeDetails.value || !renderedBody) {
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
    color: severityAccent(sev, isClear),
    subject: renderedSubj,
    body: renderedBody,
    fields,
  }
})

function hydrateCreateDefaults() {
  loadedRule.value = null
  notFound.value = false
  alarmName.value = ''
  alarmMappingId.value = mappings.value[0]?.id || ''
  alarmCondition.value = 'GT'
  alarmThreshold.value = '0'
  alarmDeadband.value = '0'
  alarmHoldSec.value = '0'
  alarmPollSec.value = '10'
  alarmSeverity.value = 'WARNING'
  alarmEmails.value = []
  alarmEmailDraft.value = ''
  alarmEmailErr.value = null
  alarmNotifyOnClear.value = false
  emailTab.value = 'TRIGGER'
  alarmActive.value = true
  subjectTemplate.value = ''
  bodyTemplate.value = ''
  clearSubjectTemplate.value = ''
  clearBodyTemplate.value = ''
  timezone.value = defaultEuropeTimezone()
  includeDetails.value = true
  submitted.value = false
  touched.value = {}
}

function hydrateFromRule(r: AlarmRule) {
  loadedRule.value = r
  notFound.value = false
  alarmName.value = r.name
  alarmMappingId.value = r.registerMappingId
  alarmCondition.value = r.condition
  alarmThreshold.value = String(r.threshold)
  alarmDeadband.value = String(r.clearDeadband)
  alarmHoldSec.value = String(r.holdSeconds)
  alarmPollSec.value = String(r.pollIntervalSeconds)
  alarmSeverity.value = r.severity
  alarmEmails.value = [...(r.notifyEmails || [])]
  alarmEmailDraft.value = ''
  alarmEmailErr.value = null
  alarmNotifyOnClear.value = r.notifyOnClear
  if (!r.notifyOnClear) emailTab.value = 'TRIGGER'
  alarmActive.value = r.isActive
  subjectTemplate.value = r.emailSubjectTemplate || ''
  bodyTemplate.value = r.emailBodyTemplate || ''
  clearSubjectTemplate.value = r.clearEmailSubjectTemplate || ''
  clearBodyTemplate.value = r.clearEmailBodyTemplate || ''
  timezone.value = EUROPE_TIMEZONES.includes(r.emailTimezone) ? r.emailTimezone : defaultEuropeTimezone()
  includeDetails.value = r.emailIncludeDetails ?? true
  submitted.value = false
  touched.value = {}
}

async function loadData() {
  loading.value = true
  notFound.value = false
  try {
    if (siteStore.sites.length === 0) {
      await siteStore.fetchSites()
    }
    const [dRes, mRes, memRes, rulesRes] = await Promise.all([
      apiRequest<{ devices: WebviewDevice[] }>(`/api/v1/webview/sites/${siteId.value}/operator/devices`),
      apiRequest<{ mappings: RegisterMapping[] }>(`/api/v1/webview/sites/${siteId.value}/operator/mappings`),
      apiRequest<{ members: SiteMember[] }>(`/api/v1/iam/sites/${siteId.value}/operator/members`).catch(() => ({ members: [] })),
      isCreateMode.value
        ? Promise.resolve({ rules: [] as AlarmRule[] })
        : apiRequest<{ rules: AlarmRule[] }>(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`),
    ])
    devices.value = dRes.devices || []
    mappings.value = mRes.mappings || []
    members.value = memRes.members || []

    if (isCreateMode.value) {
      hydrateCreateDefaults()
    } else {
      const found = (rulesRes.rules || []).find((item) => item.id === ruleId.value) ?? null
      if (found) {
        hydrateFromRule(found)
      } else {
        loadedRule.value = null
        notFound.value = true
      }
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.toasts.loadFailed'))
    if (!isCreateMode.value) {
      loadedRule.value = null
      notFound.value = true
    }
  } finally {
    loading.value = false
  }
}

function switchMainTab(tab: MainTab) {
  mainTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
}

async function saveRule() {
  if (saving.value) return
  submitted.value = true

  if (alarmEmailDraft.value.trim()) {
    addAlarmEmailsFromDraft()
    if (alarmEmailErr.value) {
      mainTab.value = 'trigger'
      toast.error(alarmEmailErr.value, t('siteAdmin.members.validationErrorTitle'))
      return
    }
  }

  const trigErr = firstError(triggerErrors.value)
  if (trigErr) {
    mainTab.value = 'trigger'
    toast.error(trigErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }

  if (firstEmailError.value) {
    mainTab.value = 'email'
    if (alarmNotifyOnClear.value && (clearSubjectErr.value || clearBodyErr.value)) {
      emailTab.value = 'CLEAR'
    } else {
      emailTab.value = 'TRIGGER'
    }
    toast.error(firstEmailError.value, t('siteAdmin.members.validationErrorTitle'))
    return
  }

  const deadband = needsDeadband.value ? Number(alarmDeadband.value || '0') : 0
  const safeClearSubject =
    !clearSubjectErr.value ? clearSubjectTemplate.value.trim() : loadedRule.value?.clearEmailSubjectTemplate || ''
  const safeClearBody =
    !clearBodyErr.value ? clearBodyTemplate.value.trim() : loadedRule.value?.clearEmailBodyTemplate || ''
  const payload = {
    registerMappingId: alarmMappingId.value,
    name: alarmName.value.trim(),
    condition: alarmCondition.value,
    threshold: Number(alarmThreshold.value),
    clearDeadband: deadband,
    holdSeconds: Math.round(Number(alarmHoldSec.value || '0')),
    pollIntervalSeconds: Math.round(Number(alarmPollSec.value || '10')),
    severity: alarmSeverity.value,
    notifyEmails: alarmEmails.value,
    notifyOnClear: alarmNotifyOnClear.value,
    emailSubjectTemplate: subjectTemplate.value.trim(),
    emailBodyTemplate: bodyTemplate.value.trim(),
    clearEmailSubjectTemplate: safeClearSubject,
    clearEmailBodyTemplate: safeClearBody,
    emailTimezone: timezone.value,
    emailIncludeDetails: includeDetails.value,
    isActive: alarmActive.value,
  }

  saving.value = true
  try {
    if (isCreateMode.value) {
      const created = await apiRequest<AlarmRule>(
        `/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`,
        {
          method: 'POST',
          body: JSON.stringify(payload),
        },
      )
      toast.success(t('siteAdmin.webviewManage.alarms.toasts.created', { name: created.name }))
      await router.replace({
        path: `/sites/${siteId.value}/manage/webview/alarms/${created.id}`,
        query: mainTab.value === 'email' ? { tab: 'email' } : undefined,
      })
    } else if (loadedRule.value) {
      const updated = await apiRequest<AlarmRule>(
        `/api/v1/webview/sites/${siteId.value}/operator/alarm-rules/${loadedRule.value.id}`,
        {
          method: 'PATCH',
          body: JSON.stringify(payload),
        },
      )
      hydrateFromRule(updated)
      toast.success(t('siteAdmin.webviewManage.alarms.toasts.updated', { name: updated.name }))
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.alarms.toasts.saveFailed'))
  } finally {
    saving.value = false
  }
}

function startCooldown(seconds = 30) {
  cooldownSec.value = seconds
  if (cooldownTimer) clearInterval(cooldownTimer)
  cooldownTimer = setInterval(() => {
    if (cooldownSec.value <= 1) {
      cooldownSec.value = 0
      if (cooldownTimer) {
        clearInterval(cooldownTimer)
        cooldownTimer = null
      }
    } else {
      cooldownSec.value -= 1
    }
  }, 1000)
}

const canSendTest = computed(() =>
  Boolean(alarmMappingId.value && !sendingTest.value && cooldownSec.value === 0 && !firstEmailError.value),
)

async function sendTestEmail() {
  if (!canSendTest.value) return
  sendingTest.value = true
  try {
    const parsedThresh = Number(alarmThreshold.value)
    const parsedHold = Number(alarmHoldSec.value || '0')
    const res = await apiRequest<{ sentTo: string }>(
      `/api/v1/webview/sites/${siteId.value}/operator/alarm-rules/test-email`,
      {
        method: 'POST',
        body: JSON.stringify({
          registerMappingId: alarmMappingId.value,
          ruleName: alarmName.value.trim(),
          condition: alarmCondition.value,
          threshold: Number.isFinite(parsedThresh) ? parsedThresh : 0,
          holdSeconds: Number.isFinite(parsedHold) ? Math.max(0, Math.round(parsedHold)) : 0,
          severity: alarmSeverity.value,
          mode: alarmNotifyOnClear.value ? emailTab.value : 'TRIGGER',
          recipientEmail: testRecipient.value.trim() || undefined,
          emailSubjectTemplate: subjectTemplate.value,
          emailBodyTemplate: bodyTemplate.value,
          clearEmailSubjectTemplate: clearSubjectTemplate.value,
          clearEmailBodyTemplate: clearBodyTemplate.value,
          emailTimezone: timezone.value,
          emailIncludeDetails: includeDetails.value,
        }),
      },
    )
    startCooldown(30)
    toast.success(t('siteAdmin.webviewManage.alarms.emailTemplate.testSentToast', { email: res.sentTo }))
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err)
    const waitMatch = msg.match(/wait (\d+) seconds/i)
    if (waitMatch) {
      startCooldown(Number(waitMatch[1]))
    }
    toast.error(err, t('siteAdmin.webviewManage.alarms.emailTemplate.testFailedToast'))
  } finally {
    sendingTest.value = false
  }
}

watch(alarmNotifyOnClear, (enabled) => {
  if (!enabled && emailTab.value === 'CLEAR') {
    emailTab.value = 'TRIGGER'
  }
})

watch(
  () => [siteId.value, ruleId.value],
  () => {
    void loadData()
  },
)

watch(
  () => route.query.tab,
  (q) => {
    if (q === 'email' || q === 'trigger') {
      mainTab.value = q
    }
  },
)

onMounted(() => {
  void loadData()
})

onUnmounted(() => {
  if (cooldownTimer) clearInterval(cooldownTimer)
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Top Header + Unified Tab Switcher -->
    <div class="space-y-3 border-b border-slate-800 pb-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0 space-y-1">
          <RouterLink
            :to="backRoute"
            class="inline-flex min-h-[36px] items-center gap-1.5 py-1 text-xs font-medium text-amber-300 transition hover:text-amber-200 sm:min-h-0 sm:py-0"
          >
            <ArrowLeft class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.backToAlarms') }}
          </RouterLink>
          <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
            {{
              isCreateMode
                ? alarmName.trim() || t('siteAdmin.webviewManage.alarms.modal.addTitle')
                : alarmName.trim() || loadedRule?.name || t('siteAdmin.webviewManage.alarms.modal.editTitle')
            }}
          </h1>
        </div>

        <div v-if="!loading && !notFound" class="flex shrink-0 flex-wrap items-center gap-2">
          <button
            :type="mainTab === 'trigger' ? 'submit' : 'button'"
            :form="mainTab === 'trigger' ? 'alarm-rule-form' : undefined"
            :disabled="saving"
            class="inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9"
            @click="mainTab !== 'trigger' && saveRule()"
          >
            <Save class="h-3.5 w-3.5" aria-hidden="true" />
            {{
              saving
                ? t('siteAdmin.webviewManage.alarms.emailTemplate.saving')
                : isCreateMode
                  ? t('siteAdmin.webviewManage.alarms.addButton')
                  : t('siteAdmin.webviewManage.saveChanges')
            }}
          </button>
        </div>
      </div>

      <!-- Top Tab Switch: Trigger & Rule | Email Content -->
      <div
        v-if="!loading && !notFound"
        class="flex flex-wrap gap-1.5 pt-1"
        role="tablist"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="mainTab === 'trigger'"
          class="inline-flex min-h-[40px] items-center gap-2 rounded-lg px-3.5 py-2 text-xs font-medium transition sm:min-h-0 sm:py-1.5"
          :class="
            mainTab === 'trigger'
              ? 'border border-amber-500/35 bg-amber-500/20 text-amber-200'
              : 'border border-transparent text-slate-400 hover:bg-slate-800 hover:text-white'
          "
          @click="switchMainTab('trigger')"
        >
          <Bell class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          {{ t('siteAdmin.webviewManage.alarms.emailTemplate.tabTrigger') }}
          <span
            v-if="submitted && hasTriggerErrors"
            class="h-1.5 w-1.5 rounded-full bg-rose-400"
            aria-hidden="true"
          />
        </button>

        <button
          type="button"
          role="tab"
          :aria-selected="mainTab === 'email'"
          class="inline-flex min-h-[40px] items-center gap-2 rounded-lg px-3.5 py-2 text-xs font-medium transition sm:min-h-0 sm:py-1.5"
          :class="
            mainTab === 'email'
              ? 'border border-sky-500/35 bg-sky-500/20 text-sky-200'
              : 'border border-transparent text-slate-400 hover:bg-slate-800 hover:text-white'
          "
          @click="switchMainTab('email')"
        >
          <Mail class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
          {{ t('siteAdmin.webviewManage.alarms.emailTemplate.tabEmail') }}
          <span
            v-if="firstEmailError"
            class="h-1.5 w-1.5 rounded-full bg-rose-400"
            aria-hidden="true"
          />
        </button>
      </div>
    </div>

    <!-- Loading Skeleton -->
    <div
      v-if="loading"
      aria-busy="true"
      :aria-label="t('siteAdmin.webviewManage.alarms.emailTemplate.loading')"
      class="grid gap-5 xl:grid-cols-12"
    >
      <div class="h-80 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 xl:col-span-7" />
      <div class="h-72 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 xl:col-span-5" />
    </div>

    <!-- Not Found -->
    <div
      v-else-if="notFound"
      role="status"
      class="rounded-xl border border-slate-800 bg-slate-900/60 p-8 text-center space-y-3"
    >
      <p class="text-sm font-medium text-slate-200">
        {{ t('siteAdmin.webviewManage.alarms.emailTemplate.notFound') }}
      </p>
      <button
        type="button"
        class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3.5 text-xs text-slate-200 hover:bg-slate-700 sm:h-9"
        @click="router.push(backRoute)"
      >
        <ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
        {{ t('siteAdmin.webviewManage.alarms.emailTemplate.backToAlarms') }}
      </button>
    </div>

    <!-- TAB 1: Alarm Trigger & Rule Configuration -->
    <form
      v-else-if="mainTab === 'trigger'"
      id="alarm-rule-form"
      novalidate
      class="grid gap-5 xl:grid-cols-12"
      @submit.prevent="saveRule"
    >
      <!-- Left: Condition & Threshold -->
      <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-7">
        <div class="grid items-end gap-3 sm:grid-cols-2">
          <div>
            <label for="alarm-rule-name" class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.modal.ruleNameLabel') }}
            </label>
            <input
              id="alarm-rule-name"
              v-model="alarmName"
              maxlength="120"
              :placeholder="t('siteAdmin.webviewManage.alarms.modal.ruleNamePlaceholder')"
              class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white sm:h-9"
              :class="showTriggerErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
              @blur="touched.name = true"
            />
            <p v-if="showTriggerErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showTriggerErr('name') }}</p>
          </div>
          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.modal.severityLabel') }}
            </label>
            <CustomSelect
              v-model="alarmSeverity"
              :options="ALARM_SEVERITY_OPTIONS"
              :aria-label="t('siteAdmin.webviewManage.alarms.modal.severityAria')"
              trigger-class="min-h-[40px] sm:min-h-[36px]"
            />
          </div>
        </div>

        <div>
          <RegisterPicker
            v-model="alarmMappingId"
            :devices="devices"
            :mappings="mappings"
            :register-label="t('siteAdmin.webviewManage.alarms.modal.monitoredRegisterLabel')"
            :placeholder="t('siteAdmin.webviewManage.alarms.modal.monitoredRegisterPlaceholder')"
          />
          <p v-if="showTriggerErr('mappingId')" role="alert" class="mt-1 text-[11px] text-rose-400">
            {{ showTriggerErr('mappingId') }}
          </p>
          <i18n-t
            v-if="boundMapping"
            keypath="siteAdmin.webviewManage.alarms.modal.evaluatedInUnits"
            tag="p"
            class="mt-1.5 text-[11px] text-slate-400"
          >
            <template #unit>
              <span class="font-mono text-slate-200">{{ boundMapping.protocolAttributes?.unit || t('siteAdmin.widgetEditor.none') }}</span>
            </template>
            <template #precision>
              <span class="font-mono text-slate-200">{{ boundMapping.protocolAttributes?.precision ?? 0 }}</span>
            </template>
          </i18n-t>
        </div>

        <div class="grid items-end gap-3 md:grid-cols-3">
          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.modal.conditionLabel') }}
            </label>
            <CustomSelect
              v-model="alarmCondition"
              :options="ALARM_CONDITION_OPTIONS"
              :aria-label="t('siteAdmin.webviewManage.alarms.modal.conditionAria')"
              trigger-class="min-h-[40px] sm:min-h-[36px]"
            />
          </div>
          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.modal.thresholdLabel') }}{{ boundUnit ? ` (${boundUnit})` : '' }}
            </label>
            <NumericTextInput
              v-model="alarmThreshold"
              allow-decimal
              allow-negative
              required
              placeholder="80.0"
              input-class="h-10 bg-slate-950 sm:h-9"
              :external-error="showTriggerErr('threshold')"
              @blur="touched.threshold = true"
            />
          </div>
          <div v-if="needsDeadband">
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.modal.deadbandLabel') }}{{ boundUnit ? ` (${boundUnit})` : '' }}
            </label>
            <NumericTextInput
              v-model="alarmDeadband"
              allow-decimal
              :min="0"
              placeholder="0"
              input-class="h-10 bg-slate-950 sm:h-9"
              :external-error="showTriggerErr('deadband')"
              @blur="touched.deadband = true"
            />
          </div>
        </div>

        <div class="grid items-end gap-3 sm:grid-cols-2">
          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.modal.holdTimeLabel') }}
            </label>
            <NumericTextInput
              v-model="alarmHoldSec"
              :min="0"
              :max="86400"
              placeholder="0"
              input-class="h-10 bg-slate-950 sm:h-9"
              :external-error="showTriggerErr('holdSec')"
              @blur="touched.holdSec = true"
            />
          </div>
          <div>
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.modal.pollIntervalLabel') }}
            </label>
            <NumericTextInput
              v-model="alarmPollSec"
              :min="1"
              :max="3600"
              required
              placeholder="10"
              input-class="h-10 bg-slate-950 sm:h-9"
              :external-error="showTriggerErr('pollSec')"
              @blur="touched.pollSec = true"
            />
          </div>
        </div>

        <label v-if="!isCreateMode" class="inline-flex min-h-[36px] items-center gap-2 pt-1 text-xs text-slate-300 sm:min-h-0">
          <input v-model="alarmActive" type="checkbox" />
          {{ t('siteAdmin.webviewManage.alarms.modal.ruleActive') }}
        </label>
      </section>

      <!-- Right: Notification Recipients -->
      <section class="space-y-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-5 xl:self-start">
        <div class="flex items-center justify-between gap-2">
          <label for="alarm-email-draft" class="text-xs font-medium text-slate-200">
            {{ t('siteAdmin.webviewManage.alarms.modal.emailRecipientsLabel') }}
          </label>
          <span class="shrink-0 font-mono text-[11px] tabular-nums text-slate-500">{{ alarmEmails.length }} / 50</span>
        </div>

        <div class="flex items-center gap-2">
          <input
            id="alarm-email-draft"
            v-model="alarmEmailDraft"
            type="text"
            :placeholder="t('siteAdmin.webviewManage.alarms.modal.emailInputPlaceholder')"
            class="h-10 min-w-0 flex-1 rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-9"
            @keydown.enter.prevent="addAlarmEmailsFromDraft"
          />
          <button
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-9"
            @click="addAlarmEmailsFromDraft"
          >
            {{ t('siteAdmin.webviewManage.alarms.modal.addEmailButton') }}
          </button>
        </div>

        <p v-if="alarmEmailErr" role="alert" class="text-[11px] text-rose-300">{{ alarmEmailErr }}</p>

        <ul
          v-if="alarmEmails.length > 0"
          class="max-h-60 divide-y divide-slate-800/80 overflow-y-auto rounded-lg border border-slate-800 bg-slate-950/60"
        >
          <li
            v-for="email in alarmEmails"
            :key="email"
            class="flex items-center justify-between gap-2 px-3 py-2 text-xs"
          >
            <span class="flex min-w-0 items-center gap-2 text-slate-200">
              <Mail class="h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
              <span class="truncate font-mono" :title="email">{{ email }}</span>
            </span>
            <button
              type="button"
              class="-mr-1 inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-slate-400 transition hover:bg-rose-500/15 hover:text-rose-300 sm:mr-0 sm:h-7 sm:w-7"
              :title="t('siteAdmin.webviewManage.alarms.modal.removeEmailTitle', { email })"
              :aria-label="t('siteAdmin.webviewManage.alarms.modal.removeEmailTitle', { email })"
              @click="removeAlarmEmail(email)"
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </li>
        </ul>
        <p v-else class="rounded-lg border border-dashed border-slate-800 px-3 py-3 text-center text-[11px] text-slate-500">
          {{ t('siteAdmin.webviewManage.alarms.modal.noEmailRecipients') }}
        </p>

        <div v-if="availableMembers.length > 0" class="border-t border-slate-800 pt-2.5">
          <p class="mb-1.5 text-[10px] uppercase tracking-wider text-slate-500">
            {{ t('siteAdmin.webviewManage.alarms.modal.quickAddMember') }}
          </p>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="m in availableMembers"
              :key="m.userId"
              type="button"
              :title="m.email"
              class="inline-flex min-h-[34px] max-w-full items-center truncate rounded-md border border-slate-700 bg-slate-950 px-2.5 py-1 text-[11px] text-slate-300 transition hover:border-sky-500/40 hover:bg-slate-800 hover:text-white sm:min-h-0 sm:px-2 sm:py-0.5"
              @click="addMemberEmailQuick(m.email)"
            >
              <span class="truncate">+ {{ m.email }}</span>
            </button>
          </div>
        </div>

        <div class="border-t border-slate-800 pt-3">
          <label class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
            <input v-model="alarmNotifyOnClear" type="checkbox" />
            {{ t('siteAdmin.webviewManage.alarms.modal.notifyOnClear') }}
          </label>
        </div>
      </section>

      <!-- Mobile / Stacked Save Bar -->
      <div class="flex justify-end xl:hidden">
        <button
          type="submit"
          :disabled="saving"
          class="inline-flex h-11 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9 sm:w-auto"
        >
          <Save class="h-3.5 w-3.5" aria-hidden="true" />
          {{
            saving
              ? t('siteAdmin.webviewManage.alarms.emailTemplate.saving')
              : isCreateMode
                ? t('siteAdmin.webviewManage.alarms.addButton')
                : t('siteAdmin.webviewManage.saveChanges')
          }}
        </button>
      </div>
    </form>

    <!-- TAB 2: Email Content, Variables, Live Preview & Test Send -->
    <div v-else class="grid gap-5 xl:grid-cols-12">
      <!-- Left: Template Editor -->
      <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 xl:col-span-7">
        <p class="text-xs text-slate-400">
          {{ t('siteAdmin.webviewManage.alarms.emailTemplate.sectionHint') }}
        </p>

        <!-- Trigger / Clear Sub-Tabs (only when Notify on Clear is enabled) + Europe Timezone Selector -->
        <div class="flex flex-col gap-3 sm:flex-row sm:flex-wrap sm:items-end sm:justify-between">
          <div
            v-if="alarmNotifyOnClear"
            role="tablist"
            class="inline-flex self-start rounded-lg border border-slate-800 bg-slate-950 p-0.5"
          >
            <button
              type="button"
              role="tab"
              :aria-selected="emailTab === 'TRIGGER'"
              class="inline-flex h-9 items-center rounded-md px-3 text-xs font-medium transition sm:h-8"
              :class="
                emailTab === 'TRIGGER'
                  ? 'bg-amber-500/20 text-amber-200'
                  : 'text-slate-400 hover:text-slate-200'
              "
              @click="emailTab = 'TRIGGER'"
            >
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.triggerTab') }}
            </button>
            <button
              type="button"
              role="tab"
              :aria-selected="emailTab === 'CLEAR'"
              class="inline-flex h-9 items-center rounded-md px-3 text-xs font-medium transition sm:h-8"
              :class="
                emailTab === 'CLEAR'
                  ? 'bg-emerald-500/20 text-emerald-200'
                  : 'text-slate-400 hover:text-slate-200'
              "
              @click="emailTab = 'CLEAR'"
            >
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.clearTab') }}
            </button>
          </div>

          <div class="w-full sm:w-56">
            <label class="mb-1 block text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.timezoneLabel') }}
            </label>
            <CustomSelect
              v-model="timezone"
              :options="timezoneOptions"
              :aria-label="t('siteAdmin.webviewManage.alarms.emailTemplate.timezoneAria')"
              trigger-class="min-h-[40px] sm:min-h-[36px]"
            />
          </div>
        </div>

        <!-- Subject -->
        <div>
          <div class="mb-1 flex items-center justify-between gap-2">
            <label for="alarm-email-subject" class="min-w-0 text-xs font-medium text-slate-300">
              {{
                emailTab === 'CLEAR'
                  ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearSubjectLabel')
                  : t('siteAdmin.webviewManage.alarms.emailTemplate.subjectLabel')
              }}
            </label>
            <span class="shrink-0 font-mono text-[10px] tabular-nums text-slate-500">{{ currentSubject.length }} / 200</span>
          </div>
          <input
            id="alarm-email-subject"
            ref="subjectInputRef"
            v-model="currentSubject"
            maxlength="200"
            :placeholder="
              emailTab === 'CLEAR'
                ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearSubjectPlaceholder')
                : t('siteAdmin.webviewManage.alarms.emailTemplate.subjectPlaceholder')
            "
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white placeholder-slate-500 sm:h-9"
            :class="subjectError ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
            @focus="activeField = 'subject'"
          />
          <p v-if="subjectError" role="alert" class="mt-1 text-[11px] text-rose-400">{{ subjectError }}</p>
        </div>

        <!-- Body -->
        <div>
          <div class="mb-1 flex items-center justify-between gap-2">
            <label for="alarm-email-body" class="min-w-0 text-xs font-medium text-slate-300">
              {{
                emailTab === 'CLEAR'
                  ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearBodyLabel')
                  : t('siteAdmin.webviewManage.alarms.emailTemplate.bodyLabel')
              }}
            </label>
            <span class="shrink-0 font-mono text-[10px] tabular-nums text-slate-500">{{ currentBody.length }} / 4000</span>
          </div>
          <textarea
            id="alarm-email-body"
            ref="bodyInputRef"
            v-model="currentBody"
            rows="8"
            maxlength="4000"
            :placeholder="
              emailTab === 'CLEAR'
                ? t('siteAdmin.webviewManage.alarms.emailTemplate.clearBodyPlaceholder')
                : t('siteAdmin.webviewManage.alarms.emailTemplate.bodyPlaceholder')
            "
            class="w-full rounded-lg border bg-slate-950 px-3 py-2.5 font-mono text-xs leading-relaxed text-white placeholder-slate-500"
            :class="bodyError ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
            @focus="activeField = 'body'"
          />
          <p v-if="bodyError" role="alert" class="mt-1 text-[11px] text-rose-400">{{ bodyError }}</p>
        </div>

        <!-- Grouped Variable Chips -->
        <div class="space-y-2.5 rounded-lg border border-slate-800 bg-slate-950/60 p-3.5">
          <p class="text-[11px] font-medium text-slate-300">
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.variablesHint') }}
          </p>
          <div v-for="grp in variableGroups" :key="grp.id" class="space-y-1.5">
            <p class="text-[10px] uppercase tracking-wider text-slate-500">
              {{ t(`siteAdmin.webviewManage.alarms.emailTemplate.varGroups.${grp.id}`) }}
            </p>
            <div class="flex flex-wrap gap-1.5">
              <button
                v-for="v in grp.vars"
                :key="v"
                type="button"
                :title="t(`siteAdmin.webviewManage.alarms.emailTemplate.vars.${v}`)"
                class="inline-flex min-h-[32px] items-center rounded-md border border-slate-700 bg-slate-900 px-2.5 py-1 font-mono text-[11px] text-sky-300 transition hover:border-sky-500/50 hover:bg-sky-500/10 hover:text-sky-200 sm:min-h-0 sm:px-2 sm:py-0.5"
                @mousedown.prevent
                @click="insertVariable(v)"
              >
                {{ `\{\{${v}\}\}` }}
              </button>
            </div>
          </div>
        </div>

        <!-- Options -->
        <div class="pt-1">
          <label class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
            <input v-model="includeDetails" type="checkbox" />
            {{ t('siteAdmin.webviewManage.alarms.emailTemplate.includeDetailsLabel') }}
          </label>
        </div>
      </section>

      <!-- Right: Live Email Preview & Send Test -->
      <aside class="space-y-4 xl:sticky xl:top-0 xl:col-span-5 xl:self-start">
        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 space-y-3">
          <div class="flex items-center justify-between gap-2">
            <h2 class="min-w-0 truncate text-sm font-semibold text-white">
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.previewTitle') }}
            </h2>
            <span class="shrink-0 font-mono text-[11px] text-slate-400">{{ timezone }}</span>
          </div>

          <div class="rounded-lg border border-slate-800 bg-slate-950 px-3 py-2 text-xs">
            <span class="text-[10px] uppercase tracking-wider text-slate-500">
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.previewSubject') }}
            </span>
            <p class="mt-0.5 break-words font-medium text-white">{{ preview.subject }}</p>
          </div>

          <!-- Email client preview isolated from html.light slate inversion via explicit hex tokens -->
          <div class="overflow-hidden rounded-xl border border-[#cbd5e1] bg-[#ffffff] text-[#0f172a] shadow-lg">
            <div class="h-1.5 w-full" :style="{ backgroundColor: preview.color }" />
            <div class="space-y-3 p-4 sm:p-5">
              <p class="text-[11px] font-bold uppercase tracking-wider text-[#64748b]">WireDeck</p>
              <p class="break-words text-base font-bold text-[#0f172a]">{{ preview.title }}</p>

              <p
                v-if="preview.body"
                class="whitespace-pre-line break-words text-xs leading-relaxed text-[#334155]"
              >
                {{ preview.body }}
              </p>

              <div v-if="preview.fields.length > 0" class="rounded-lg border border-[#e2e8f0] bg-[#f8fafc] px-3 py-2">
                <div
                  v-for="([k, v], idx) in preview.fields"
                  :key="idx"
                  class="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 py-1 text-xs"
                >
                  <span class="min-w-0 text-[#64748b]">{{ k }}</span>
                  <span class="ml-auto min-w-0 break-words text-right font-semibold text-[#0f172a]">{{ v }}</span>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 space-y-3">
          <div>
            <h2 class="text-sm font-semibold text-white">
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.testSectionTitle') }}
            </h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('siteAdmin.webviewManage.alarms.emailTemplate.testSectionHint') }}
            </p>
          </div>

          <div class="space-y-2.5">
            <input
              v-model="testRecipient"
              type="email"
              maxlength="254"
              :aria-label="t('siteAdmin.webviewManage.alarms.emailTemplate.testSectionTitle')"
              :placeholder="
                t('siteAdmin.webviewManage.alarms.emailTemplate.testRecipientPlaceholder', {
                  email: auth.user?.email || '',
                })
              "
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-9"
            />
            <button
              type="button"
              :disabled="!canSendTest"
              class="inline-flex h-10 w-full items-center justify-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9"
              @click="sendTestEmail"
            >
              <Send class="h-3.5 w-3.5" aria-hidden="true" />
              <template v-if="sendingTest">
                {{ t('siteAdmin.webviewManage.alarms.emailTemplate.sendingTest') }}
              </template>
              <template v-else-if="cooldownSec > 0">
                {{ t('siteAdmin.webviewManage.alarms.emailTemplate.testCooldown', { sec: cooldownSec }) }}
              </template>
              <template v-else>
                {{ t('siteAdmin.webviewManage.alarms.emailTemplate.sendTestButton') }}
              </template>
            </button>
          </div>
        </section>
      </aside>

      <!-- Mobile / Stacked Save Bar -->
      <div class="flex justify-end xl:hidden">
        <button
          type="button"
          :disabled="saving"
          class="inline-flex h-11 w-full items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:cursor-not-allowed disabled:opacity-45 sm:h-9 sm:w-auto"
          @click="saveRule"
        >
          <Save class="h-3.5 w-3.5" aria-hidden="true" />
          {{
            saving
              ? t('siteAdmin.webviewManage.alarms.emailTemplate.saving')
              : isCreateMode
                ? t('siteAdmin.webviewManage.alarms.addButton')
                : t('siteAdmin.webviewManage.saveChanges')
          }}
        </button>
      </div>
    </div>
  </div>
</template>
