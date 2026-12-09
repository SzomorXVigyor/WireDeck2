<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Bell,
  Cpu,
  Database,
  Download,
  Edit3,
  ExternalLink,
  GripVertical,
  LayoutGrid,
  Mail,
  Play,
  Plus,
  ShieldCheck,
  Sliders,
  SlidersHorizontal,
  Star,
  Trash2,
  X,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { SiteMember } from '../../types/iam'
import type {
  AlarmCondition,
  AlarmRule,
  AlarmSeverity,
  DeviceProtocol,
  HistoryEntry,
  MemberWritePolicy,
  ModbusAccessMode,
  ModbusDataType,
  ModbusFunctionCode,
  ModbusWordOrder,
  RegisterMapping,
  TelemetrySample,
  TileDensity,
  TileSize,
  WebviewDashboard,
  WebviewDevice,
  WebviewWidget,
} from '../../types/webview'
import { formatBytes, subnetPlaceholderIp } from '../../utils/format'
import { clampPrecision } from '../../utils/precision'
import { resolveDashboardLayout } from '../../utils/tiles'
import {
  firstError,
  validateIntegerRange,
  validateIpAddress,
  validateNumberRange,
  validateOptionalText,
  validatePort,
  validateRequiredText,
} from '../../utils/validation'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'
import NumericTextInput from '../../components/NumericTextInput.vue'
import HostIpInput from '../../components/HostIpInput.vue'
import RegisterPicker from '../../components/RegisterPicker.vue'
import TablePagination from '../../components/TablePagination.vue'
import DashboardTileGrid from '../../components/webview/DashboardTileGrid.vue'
import DashboardOptionsModal, { type DashboardOptionsPayload } from '../../components/webview/DashboardOptionsModal.vue'
import WidgetEditModal, { type WidgetDraftPayload } from '../../components/webview/WidgetEditModal.vue'
import SubSiteImportModal, { type ImportEntityType } from '../../components/webview/SubSiteImportModal.vue'
import { usePagination } from '../../composables/usePagination'

const route = useRoute()
const siteStore = useSiteStore()
const toast = useToastStore()
const { t } = useI18n()
const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const siteLimits = computed(() => site.value?.limits)
const isSubSite = computed(() => site.value?.scopeType === 'PORTAL')
const deviceHostPlaceholder = computed(() =>
  subnetPlaceholderIp(site.value?.wireguard?.lanSubnets ?? site.value?.lanSubnets),
)

const importModalOpen = ref(false)
const importModalEntity = ref<ImportEntityType>('devices')

function openImportModal(entity: ImportEntityType) {
  importModalEntity.value = entity
  importModalOpen.value = true
}

const PROTOCOL_OPTIONS: SelectOption<DeviceProtocol>[] = [
  { value: 'MODBUS_TCP', label: 'Modbus TCP' },
]

const FC_OPTIONS: SelectOption<ModbusFunctionCode>[] = [
  { value: 'READ_HOLDING', label: 'FC03 Holding' },
  { value: 'READ_INPUT', label: 'FC04 Input' },
  { value: 'READ_COIL', label: 'FC01 Coil' },
  { value: 'READ_DISCRETE', label: 'FC02 Discrete' },
]

const DATA_TYPE_OPTIONS: SelectOption<ModbusDataType>[] = [
  { value: 'BOOL', label: 'BOOL' },
  { value: 'UINT16', label: 'UINT16' },
  { value: 'INT16', label: 'INT16' },
  { value: 'UINT32', label: 'UINT32' },
  { value: 'INT32', label: 'INT32' },
  { value: 'FLOAT32', label: 'FLOAT32' },
]

const WORD_ORDER_OPTIONS: SelectOption<ModbusWordOrder>[] = [
  { value: 'BIG', label: 'BIG' },
  { value: 'LITTLE', label: 'LITTLE' },
]

const ACCESS_OPTIONS = computed<SelectOption<ModbusAccessMode>[]>(() => [
  { value: 'READ', label: t('siteAdmin.webviewManage.options.accessRead') },
  { value: 'READ_WRITE', label: t('siteAdmin.webviewManage.options.accessReadWrite') },
])

const HIST_POLL_OPTIONS = computed<SelectOption<number>[]>(() => {
  const all: SelectOption<number>[] = [
    { value: 5, label: t('siteAdmin.webviewManage.options.poll5s') },
    { value: 10, label: t('siteAdmin.webviewManage.options.poll10s') },
    { value: 15, label: t('siteAdmin.webviewManage.options.poll15s') },
    { value: 30, label: t('siteAdmin.webviewManage.options.poll30s') },
    { value: 60, label: t('siteAdmin.webviewManage.options.poll1m') },
    { value: 300, label: t('siteAdmin.webviewManage.options.poll5m') },
    { value: 900, label: t('siteAdmin.webviewManage.options.poll15m') },
    { value: 3600, label: t('siteAdmin.webviewManage.options.poll1h') },
  ]
  const minPoll = siteLimits.value?.minHistoryPollSeconds
  if (!minPoll) return all
  const filtered = all.filter((opt) => opt.value >= minPoll)
  if (filtered.length === 0) {
    return [{ value: minPoll, label: formatPollInterval(minPoll) }]
  }
  return filtered
})

const HIST_RETENTION_OPTIONS = computed<SelectOption<number>[]>(() => {
  const all: SelectOption<number>[] = [
    { value: 1, label: t('siteAdmin.webviewManage.options.retention1d') },
    { value: 7, label: t('siteAdmin.webviewManage.options.retention7d') },
    { value: 30, label: t('siteAdmin.webviewManage.options.retention30d') },
    { value: 90, label: t('siteAdmin.webviewManage.options.retention90d') },
    { value: 365, label: t('siteAdmin.webviewManage.options.retention365d') },
  ]
  const maxDays = siteLimits.value?.maxHistoryRetentionDays
  if (!maxDays) return all
  const filtered = all.filter((opt) => opt.value <= maxDays)
  if (filtered.length === 0) {
    return [{ value: maxDays, label: formatRetention(maxDays) }]
  }
  return filtered
})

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

const DASH_DENSITY_OPTIONS = computed(
  () =>
    [
      { value: 'compact' as const, label: t('siteAdmin.dashboardOptions.density.compactLabel') },
      { value: 'comfortable' as const, label: t('siteAdmin.dashboardOptions.density.comfortableLabel') },
      { value: 'spacious' as const, label: t('siteAdmin.dashboardOptions.density.spaciousLabel') },
    ] as const,
)

type TabKey = 'devices' | 'mappings' | 'dashboards' | 'history' | 'alarms' | 'policies'
const VALID_TABS: TabKey[] = ['devices', 'mappings', 'dashboards', 'history', 'alarms', 'policies']

function resolveRouteTab(): TabKey {
  const q = typeof route.query.tab === 'string' ? route.query.tab : ''
  return (VALID_TABS as string[]).includes(q) ? (q as TabKey) : 'devices'
}

const activeTab = ref<TabKey>(resolveRouteTab())

const devices = ref<WebviewDevice[]>([])
const mappings = ref<RegisterMapping[]>([])
const dashboards = ref<WebviewDashboard[]>([])
const historyEntries = ref<HistoryEntry[]>([])
const alarmRules = ref<AlarmRule[]>([])
const members = ref<SiteMember[]>([])
const policies = ref<MemberWritePolicy[]>([])
const testResults = ref<Record<string, TelemetrySample>>({})
const testingId = ref<string | null>(null)

const deviceSelectOptions = computed<SelectOption<string>[]>(() =>
  devices.value.map((d) => ({ value: d.id, label: `${d.name} (${d.protocol})` })),
)

// Delete confirm modal state
const deleteModal = ref<{
  open: boolean
  title: string
  itemName: string
  description: string
  onConfirm: (() => Promise<void>) | null
}>({
  open: false,
  title: '',
  itemName: '',
  description: '',
  onConfirm: null,
})

function askDelete(title: string, itemName: string, description: string, action: () => Promise<void>) {
  deleteModal.value = { open: true, title, itemName, description, onConfirm: action }
}

async function runDeleteConfirm() {
  const fn = deleteModal.value.onConfirm
  deleteModal.value.open = false
  if (fn) await fn()
}

// Device modal state
const deviceModalOpen = ref(false)
const editingDeviceId = ref<string | null>(null)
const devName = ref('')
const devHost = ref('')
const devPort = ref('502')
const devProto = ref<DeviceProtocol>('MODBUS_TCP')
const devActive = ref(true)
const devSubmitted = ref(false)
const devTouched = ref<Record<string, boolean>>({})

const devErrors = computed(() => ({
  name: validateRequiredText(devName.value, t('siteAdmin.webviewManage.devices.modal.nameField'), { min: 1, max: 100 }),
  host: validateIpAddress(devHost.value, t('siteAdmin.webviewManage.devices.modal.ipField')),
  port: validatePort(devPort.value, t('siteAdmin.webviewManage.devices.modal.portLabel')),
}))

function showDevErr(field: 'name' | 'host' | 'port'): string | null {
  return devSubmitted.value || devTouched.value[field] ? devErrors.value[field] : null
}

function openCreateDevice() {
  editingDeviceId.value = null
  devName.value = ''
  devHost.value = ''
  devPort.value = '502'
  devProto.value = 'MODBUS_TCP'
  devActive.value = true
  devSubmitted.value = false
  devTouched.value = {}
  deviceModalOpen.value = true
}

function openEditDevice(d: WebviewDevice) {
  editingDeviceId.value = d.id
  devName.value = d.name
  devHost.value = d.host
  devPort.value = String(d.port)
  devProto.value = d.protocol
  devActive.value = d.isActive
  devSubmitted.value = false
  devTouched.value = {}
  deviceModalOpen.value = true
}

// Register modal state (protocol attributes validated by provider)
const regModalOpen = ref(false)
const editingRegId = ref<string | null>(null)
const regDeviceId = ref('')
const regName = ref('')
const regActive = ref(true)
// MODBUS_TCP protocol attributes
const regSlave = ref('1')
const regFC = ref<ModbusFunctionCode>('READ_HOLDING')
const regAddr = ref('0')
const regDataType = ref<ModbusDataType>('UINT16')
const regWordOrder = ref<ModbusWordOrder>('BIG')
const regAccess = ref<ModbusAccessMode>('READ')
const regUnit = ref('')
const regPrecision = ref('')
const regSubmitted = ref(false)
const regTouched = ref<Record<string, boolean>>({})

const selectedRegDevice = computed(() => devices.value.find((d) => d.id === regDeviceId.value) ?? null)

const regErrors = computed(() => ({
  deviceId: regDeviceId.value ? null : t('siteAdmin.webviewManage.registers.modal.deviceRequired'),
  name: validateRequiredText(regName.value, t('siteAdmin.webviewManage.registers.modal.nameField'), { min: 1, max: 100 }),
  slave: validateIntegerRange(regSlave.value, t('siteAdmin.webviewManage.registers.modal.slaveAddressField'), 0, 255, { required: true }),
  addr: validateIntegerRange(regAddr.value, t('siteAdmin.webviewManage.registers.modal.registerAddressField'), 0, 65535, { required: true }),
  unit: validateOptionalText(regUnit.value, t('siteAdmin.webviewManage.registers.modal.unitField'), 32),
  precision: validateIntegerRange(regPrecision.value, t('siteAdmin.webviewManage.registers.modal.precisionField'), -5, 5, { required: false }),
}))

function showRegErr(field: 'deviceId' | 'name' | 'slave' | 'addr' | 'unit' | 'precision'): string | null {
  return regSubmitted.value || regTouched.value[field] ? regErrors.value[field] : null
}

function openCreateRegister() {
  editingRegId.value = null
  regDeviceId.value = devices.value[0]?.id || ''
  regName.value = ''
  regActive.value = true
  regSlave.value = '1'
  regFC.value = 'READ_HOLDING'
  regAddr.value = '0'
  regDataType.value = 'UINT16'
  regWordOrder.value = 'BIG'
  regAccess.value = 'READ'
  regUnit.value = ''
  regPrecision.value = ''
  regSubmitted.value = false
  regTouched.value = {}
  regModalOpen.value = true
}

function openEditRegister(m: RegisterMapping) {
  editingRegId.value = m.id
  regDeviceId.value = m.deviceId || ''
  regName.value = m.name
  regActive.value = m.isActive
  const a = m.protocolAttributes
  regSlave.value = String(a?.slaveAddress ?? 1)
  regFC.value = (a?.functionCode as ModbusFunctionCode) || 'READ_HOLDING'
  regAddr.value = String(a?.registerAddress ?? 0)
  regDataType.value = (a?.dataType as ModbusDataType) || 'UINT16'
  regWordOrder.value = (a?.wordOrder as ModbusWordOrder) || 'BIG'
  regAccess.value = (a?.accessMode as ModbusAccessMode) || 'READ'
  regUnit.value = typeof a?.unit === 'string' ? a.unit : ''
  regPrecision.value = a?.precision !== undefined && a?.precision !== null ? String(clampPrecision(a.precision)) : ''
  regSubmitted.value = false
  regTouched.value = {}
  regModalOpen.value = true
}

// Dashboard modal state
const dashModalOpen = ref(false)
const editingDash = ref<WebviewDashboard | null>(null)
const selectedDashId = ref('')

function openCreateDashboard() {
  editingDash.value = null
  dashModalOpen.value = true
}

function openEditDashboard(d: WebviewDashboard) {
  editingDash.value = d
  dashModalOpen.value = true
}

// Widget modal state
const widgetModalOpen = ref(false)
const editingWidget = ref<WebviewWidget | null>(null)

function openCreateWidget() {
  editingWidget.value = null
  widgetModalOpen.value = true
}

function openEditWidget(w: WebviewWidget) {
  editingWidget.value = w
  widgetModalOpen.value = true
}

// History entry modal state
const histModalOpen = ref(false)
const editingHistId = ref<string | null>(null)
const histMappingId = ref('')
const histPollSec = ref(60)
const histRetentionDays = ref(30)
const histActive = ref(true)

function formatPollInterval(sec: number): string {
  switch (sec) {
    case 5:
      return t('siteAdmin.webviewManage.options.poll5s')
    case 10:
      return t('siteAdmin.webviewManage.options.poll10s')
    case 15:
      return t('siteAdmin.webviewManage.options.poll15s')
    case 30:
      return t('siteAdmin.webviewManage.options.poll30s')
    case 60:
      return t('siteAdmin.webviewManage.options.poll1m')
    case 300:
      return t('siteAdmin.webviewManage.options.poll5m')
    case 900:
      return t('siteAdmin.webviewManage.options.poll15m')
    case 3600:
      return t('siteAdmin.webviewManage.options.poll1h')
    default:
      return t('siteAdmin.webviewManage.options.pollSecFallback', { sec })
  }
}

function formatRetention(days: number): string {
  switch (days) {
    case 1:
      return t('siteAdmin.webviewManage.options.retention1d')
    case 7:
      return t('siteAdmin.webviewManage.options.retention7d')
    case 30:
      return t('siteAdmin.webviewManage.options.retention30d')
    case 90:
      return t('siteAdmin.webviewManage.options.retention90d')
    case 365:
      return t('siteAdmin.webviewManage.options.retention365d')
    default:
      return t('siteAdmin.webviewManage.options.retentionDaysFallback', { days })
  }
}

// Estimates steady-state TimescaleDB storage (raw + 1m/1h continuous aggregates, compressed after 7 days)
// for a single archived register key given its poll interval and retention period.
const histStorageEstimate = computed(() => {
  const pollSec = Math.max(1, Number(histPollSec.value) || 60)
  const retentionDays = Math.max(1, Number(histRetentionDays.value) || 30)
  const compressAfterDays = 7

  const rawDays = Math.min(retentionDays, 30)
  const rawSamplesPerDay = 86400 / pollSec
  const rawUncompDays = Math.min(rawDays, compressAfterDays)
  const rawCompDays = Math.max(0, rawDays - compressAfterDays)
  const rawBytes = Math.round(rawSamplesPerDay * (rawUncompDays * 170 + rawCompDays * 14))

  const agg1mPerDay = 86400 / Math.max(pollSec, 60)
  const agg1hPerDay = 86400 / Math.max(pollSec, 3600)
  const aggUncompDays = Math.min(retentionDays, compressAfterDays)
  const aggCompDays = Math.max(0, retentionDays - compressAfterDays)
  const aggBytes = Math.round(
    (agg1mPerDay + agg1hPerDay) * (aggUncompDays * 240 + aggCompDays * 22),
  )

  return {
    samplesPerDay: Math.round(rawSamplesPerDay),
    rawDays,
    rawBytes,
    aggBytes,
    totalBytes: rawBytes + aggBytes,
  }
})

function openCreateHistoryEntry() {
  editingHistId.value = null
  histMappingId.value = availableHistoryMappings.value[0]?.id || ''
  const minPoll = siteLimits.value?.minHistoryPollSeconds ?? 1
  const maxDays = siteLimits.value?.maxHistoryRetentionDays ?? 365
  const pollOpts = HIST_POLL_OPTIONS.value
  const defaultPoll = pollOpts.find((o) => o.value >= Math.max(60, minPoll))?.value ?? pollOpts[0]?.value ?? Math.max(60, minPoll)
  const retOpts = HIST_RETENTION_OPTIONS.value
  const defaultRet =
    retOpts.find((o) => o.value === Math.min(30, maxDays))?.value ??
    retOpts[retOpts.length - 1]?.value ??
    Math.min(30, maxDays)
  histPollSec.value = defaultPoll
  histRetentionDays.value = defaultRet
  histActive.value = true
  histModalOpen.value = true
}

function openEditHistoryEntry(he: HistoryEntry) {
  editingHistId.value = he.id
  histMappingId.value = he.registerMappingId
  histPollSec.value = he.pollIntervalSeconds
  histRetentionDays.value = he.retentionDays
  histActive.value = he.isActive
  histModalOpen.value = true
}

// Alarm rule modal state
const alarmModalOpen = ref(false)
const editingAlarmId = ref<string | null>(null)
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
const alarmSubmitted = ref(false)
const alarmTouched = ref<Record<string, boolean>>({})

const alarmBoundMapping = computed(() => (alarmMappingId.value ? mappingMap.value[alarmMappingId.value] ?? null : null))
const alarmNeedsDeadband = computed(() => alarmCondition.value !== 'EQ' && alarmCondition.value !== 'NEQ')

const alarmErrors = computed(() => ({
  name: validateRequiredText(alarmName.value, t('siteAdmin.webviewManage.alarms.modal.ruleNameField'), { min: 1, max: 120 }),
  mappingId: alarmMappingId.value ? null : t('siteAdmin.webviewManage.alarms.modal.selectRegisterError'),
  threshold: validateNumberRange(alarmThreshold.value, t('siteAdmin.webviewManage.alarms.modal.thresholdField'), undefined, undefined, { required: true }),
  deadband: alarmNeedsDeadband.value
    ? validateNumberRange(alarmDeadband.value || '0', t('siteAdmin.webviewManage.alarms.modal.deadbandField'), 0, undefined, { required: false })
    : null,
  holdSec: validateIntegerRange(alarmHoldSec.value || '0', t('siteAdmin.webviewManage.alarms.modal.holdTimeField'), 0, 86400, { required: false }),
  pollSec: validateIntegerRange(alarmPollSec.value || '10', t('siteAdmin.webviewManage.alarms.modal.pollIntervalField'), 1, 3600, { required: true }),
}))

function showAlarmErr(field: 'name' | 'mappingId' | 'threshold' | 'deadband' | 'holdSec' | 'pollSec'): string | null {
  return alarmSubmitted.value || alarmTouched.value[field] ? alarmErrors.value[field] : null
}

function openCreateAlarmRule() {
  editingAlarmId.value = null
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
  alarmActive.value = true
  alarmSubmitted.value = false
  alarmTouched.value = {}
  alarmModalOpen.value = true
}

function openEditAlarmRule(r: AlarmRule) {
  editingAlarmId.value = r.id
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
  alarmActive.value = r.isActive
  alarmSubmitted.value = false
  alarmTouched.value = {}
  alarmModalOpen.value = true
}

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

function addMemberEmailQuick(email: string) {
  const norm = email.trim().toLowerCase()
  if (!norm || alarmEmails.value.includes(norm) || alarmEmails.value.length >= 50) return
  alarmEmails.value = [...alarmEmails.value, norm]
}

function removeAlarmEmail(email: string) {
  alarmEmails.value = alarmEmails.value.filter((e) => e !== email)
}

function alarmConditionSymbol(c: AlarmCondition): string {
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

function alarmSeverityBadgeClass(sev: AlarmSeverity): string {
  switch (sev) {
    case 'CRITICAL':
      return 'border-rose-500/40 bg-rose-500/15 text-rose-300'
    case 'WARNING':
      return 'border-amber-500/40 bg-amber-500/15 text-amber-300'
    default:
      return 'border-sky-500/40 bg-sky-500/15 text-sky-300'
  }
}

function alarmRuntimeLabel(r: AlarmRule): string {
  const key = r.isActive ? r.runtimeStatus : 'PAUSED'
  if (key === 'ACTIVE' || key === 'PENDING' || key === 'NORMAL' || key === 'PAUSED') {
    return t(`siteAdmin.webviewManage.alarms.runtime.${key}`)
  }
  return key
}

function alarmSeverityLabel(sev: AlarmSeverity): string {
  return t(`operator.alarms.severity.${sev}`)
}

function alarmRuntimeBadgeClass(r: AlarmRule): string {
  if (!r.isActive) return 'border-slate-700 bg-slate-800/80 text-slate-400'
  switch (r.runtimeStatus) {
    case 'ACTIVE':
      return 'border-rose-500/40 bg-rose-500/20 text-rose-200'
    case 'PENDING':
      return 'border-amber-500/40 bg-amber-500/20 text-amber-200'
    default:
      return 'border-emerald-500/30 bg-emerald-500/15 text-emerald-300'
  }
}

const selectedDash = computed(() => dashboards.value.find((d) => d.id === selectedDashId.value) ?? dashboards.value[0] ?? null)
const deviceMap = computed<Record<string, WebviewDevice>>(() => {
  const m: Record<string, WebviewDevice> = {}
  for (const d of devices.value) m[d.id] = d
  return m
})
const mappingMap = computed<Record<string, RegisterMapping>>(() => {
  const m: Record<string, RegisterMapping> = {}
  for (const r of mappings.value) m[r.id] = r
  return m
})
const policyMap = computed<Record<string, boolean>>(() => {
  const m: Record<string, boolean> = {}
  for (const p of policies.value) m[p.userId] = p.canWrite
  return m
})
const siteMembersOnly = computed(() => members.value.filter((m) => m.role === 'SITE_MEMBER'))
const availableHistoryMappings = computed(() => {
  const used = new Set(historyEntries.value.map((e) => e.registerMappingId))
  return mappings.value.filter((m) => !used.has(m.id))
})

// Pagination for list/table tabs (25, 50, 100)
const devicesPag = usePagination(devices)
const mappingsPag = usePagination(mappings)
const historyPag = usePagination(historyEntries)
const alarmsPag = usePagination(alarmRules)
const policiesPag = usePagination(siteMembersOnly)

const selectedDashLayout = computed(() => resolveDashboardLayout(selectedDash.value?.layout))

// Drag-to-reorder dashboard tabs
const draggedDashId = ref<string | null>(null)
const dragDashList = ref<WebviewDashboard[] | null>(null)
const orderedDashboards = computed(() => dragDashList.value ?? dashboards.value)

function onDashDragStart(e: DragEvent, dashId: string) {
  draggedDashId.value = dashId
  dragDashList.value = [...dashboards.value]
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move'
    e.dataTransfer.setData('text/plain', dashId)
  }
}

function onDashDragOver(targetId: string) {
  if (!draggedDashId.value || draggedDashId.value === targetId || !dragDashList.value) return
  const fromIdx = dragDashList.value.findIndex((d) => d.id === draggedDashId.value)
  const toIdx = dragDashList.value.findIndex((d) => d.id === targetId)
  if (fromIdx === -1 || toIdx === -1) return
  const next = [...dragDashList.value]
  const [moved] = next.splice(fromIdx, 1)
  if (!moved) return
  next.splice(toIdx, 0, moved)
  dragDashList.value = next
}

async function finishDashDrag() {
  const finalOrder = dragDashList.value
  draggedDashId.value = null
  dragDashList.value = null
  if (!finalOrder) return
  const changed =
    finalOrder.length === dashboards.value.length &&
    finalOrder.some((d, i) => d.id !== dashboards.value[i]?.id)
  if (!changed) return
  dashboards.value = finalOrder
  try {
    await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/dashboards/reorder`, {
      method: 'POST',
      body: JSON.stringify({ dashboardIds: finalOrder.map((d) => d.id) }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.reorderFailed'))
    await loadAll()
  }
}

function registerKeyLabel(m: RegisterMapping): string {
  const dev = m.deviceId ? deviceMap.value[m.deviceId] : undefined
  const a = m.protocolAttributes
  const devPart = dev ? `${dev.name} (${dev.protocol})` : t('siteAdmin.webviewManage.devices.fallbackLabel')
  return `${devPart} / ${m.name} [unit=${a?.slaveAddress ?? 1} ${a?.functionCode ?? ''}@${a?.registerAddress ?? 0}]`
}

async function loadAll() {
  try {
    const [dRes, mRes, dbRes, hRes, aRes, pRes, memRes] = await Promise.all([
      apiRequest<{ devices: WebviewDevice[] }>(`/api/v1/webview/sites/${siteId.value}/operator/devices`),
      apiRequest<{ mappings: RegisterMapping[] }>(`/api/v1/webview/sites/${siteId.value}/operator/mappings`),
      apiRequest<{ dashboards: WebviewDashboard[] }>(`/api/v1/webview/sites/${siteId.value}/operator/dashboards`),
      apiRequest<{ entries: HistoryEntry[] }>(`/api/v1/webview/sites/${siteId.value}/operator/history-entries`),
      apiRequest<{ rules: AlarmRule[] }>(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`),
      apiRequest<{ policies: MemberWritePolicy[] }>(`/api/v1/webview/sites/${siteId.value}/operator/member-policies`),
      apiRequest<{ members: SiteMember[] }>(`/api/v1/iam/sites/${siteId.value}/operator/members`).catch(() => ({ members: [] })),
    ])
    devices.value = dRes.devices || []
    mappings.value = mRes.mappings || []
    dashboards.value = dbRes.dashboards || []
    historyEntries.value = hRes.entries || []
    alarmRules.value = aRes.rules || []
    policies.value = pRes.policies || []
    members.value = memRes.members || []

    const queryDashId = typeof route.query.dashboard === 'string' ? route.query.dashboard : ''
    if (!selectedDashId.value && queryDashId && dashboards.value.some((d) => d.id === queryDashId)) {
      selectedDashId.value = queryDashId
    } else if (dashboards.value.length > 0 && !dashboards.value.some((d) => d.id === selectedDashId.value)) {
      selectedDashId.value = dashboards.value[0].id
    }
    if (!histMappingId.value && availableHistoryMappings.value.length > 0) {
      histMappingId.value = availableHistoryMappings.value[0].id
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.toasts.loadFailed'))
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key !== 'Escape') return
  if (alarmModalOpen.value) alarmModalOpen.value = false
  else if (histModalOpen.value) histModalOpen.value = false
  else if (widgetModalOpen.value) widgetModalOpen.value = false
  else if (dashModalOpen.value) dashModalOpen.value = false
  else if (regModalOpen.value) regModalOpen.value = false
  else if (deviceModalOpen.value) deviceModalOpen.value = false
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  void loadAll()
})
onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})
watch(siteId, loadAll)
watch(
  () => [route.query.tab, route.query.dashboard] as const,
  ([tabParam, dashParam]) => {
    if (typeof tabParam === 'string' && (VALID_TABS as string[]).includes(tabParam)) {
      activeTab.value = tabParam as TabKey
    }
    if (typeof dashParam === 'string' && dashParam && dashboards.value.some((d) => d.id === dashParam)) {
      selectedDashId.value = dashParam
    }
  },
)

// Device actions
async function saveDevice() {
  devSubmitted.value = true
  const vErr = firstError(devErrors.value)
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  try {
    if (editingDeviceId.value) {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/devices/${editingDeviceId.value}`, {
        method: 'PATCH',
        body: JSON.stringify({
          name: devName.value.trim(),
          host: devHost.value.trim(),
          port: Number(devPort.value),
          protocol: devProto.value,
          isActive: devActive.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.devices.toasts.updated', { name: devName.value.trim() }))
    } else {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/devices`, {
        method: 'POST',
        body: JSON.stringify({
          name: devName.value.trim(),
          host: devHost.value.trim(),
          port: Number(devPort.value),
          protocol: devProto.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.devices.toasts.added', { name: devName.value.trim() }))
    }
    deviceModalOpen.value = false
    await loadAll()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.devices.toasts.saveFailed'))
  }
}

function confirmDeleteDevice(d: WebviewDevice) {
  const title = isSubSite.value
    ? t('siteAdmin.webviewManage.devices.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.devices.deleteModal.siteTitle')
  const desc = isSubSite.value
    ? t('siteAdmin.webviewManage.devices.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.devices.deleteModal.siteDesc')
  askDelete(title, d.name, desc, async () => {
    try {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/devices/${d.id}`, { method: 'DELETE' })
      toast.success(
        isSubSite.value
          ? t('siteAdmin.webviewManage.devices.toasts.removedSubSite', { name: d.name })
          : t('siteAdmin.webviewManage.devices.toasts.deleted', { name: d.name }),
      )
      await loadAll()
    } catch (err) {
      toast.error(
        err,
        isSubSite.value
          ? t('siteAdmin.webviewManage.devices.toasts.removeFailed')
          : t('siteAdmin.webviewManage.devices.toasts.deleteFailed'),
      )
    }
  })
}

// Register actions
async function saveRegister() {
  regSubmitted.value = true
  const vErr = firstError(regErrors.value)
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const attrs: Record<string, unknown> = {
    slaveAddress: Number(regSlave.value),
    functionCode: regFC.value,
    registerAddress: Number(regAddr.value),
    dataType: regFC.value === 'READ_COIL' || regFC.value === 'READ_DISCRETE' ? 'BOOL' : regDataType.value,
    wordOrder: regWordOrder.value,
    accessMode: regFC.value === 'READ_DISCRETE' || regFC.value === 'READ_INPUT' ? 'READ' : regAccess.value,
  }
  if (regUnit.value.trim() !== '') {
    attrs.unit = regUnit.value.trim()
  }
  if (regPrecision.value.trim() !== '') {
    attrs.precision = clampPrecision(regPrecision.value)
  }
  try {
    if (editingRegId.value) {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/mappings/${editingRegId.value}`, {
        method: 'PATCH',
        body: JSON.stringify({
          deviceId: regDeviceId.value,
          name: regName.value.trim(),
          protocolAttributes: attrs,
          isActive: regActive.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.registers.toasts.updated', { name: regName.value.trim() }))
    } else {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/mappings`, {
        method: 'POST',
        body: JSON.stringify({
          deviceId: regDeviceId.value,
          name: regName.value.trim(),
          protocolAttributes: attrs,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.registers.toasts.added', { name: regName.value.trim() }))
    }
    regModalOpen.value = false
    await loadAll()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.registers.toasts.saveFailed'))
  }
}

function confirmDeleteRegister(m: RegisterMapping) {
  const title = isSubSite.value
    ? t('siteAdmin.webviewManage.registers.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.registers.deleteModal.siteTitle')
  const desc = isSubSite.value
    ? t('siteAdmin.webviewManage.registers.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.registers.deleteModal.siteDesc')
  askDelete(title, m.name, desc, async () => {
    try {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/mappings/${m.id}`, { method: 'DELETE' })
      toast.success(
        isSubSite.value
          ? t('siteAdmin.webviewManage.registers.toasts.removedSubSite', { name: m.name })
          : t('siteAdmin.webviewManage.registers.toasts.deleted', { name: m.name }),
      )
      await loadAll()
    } catch (err) {
      toast.error(
        err,
        isSubSite.value
          ? t('siteAdmin.webviewManage.registers.toasts.removeFailed')
          : t('siteAdmin.webviewManage.registers.toasts.deleteFailed'),
      )
    }
  })
}

async function testRead(m: RegisterMapping) {
  testingId.value = m.id
  try {
    const sample = await apiRequest<TelemetrySample>(
      `/api/v1/webview/sites/${siteId.value}/operator/mappings/${m.id}/test-read`,
      { method: 'POST' },
    )
    testResults.value = { ...testResults.value, [m.id]: sample }
    if (sample.quality !== 'GOOD' && sample.error) {
      toast.warning(`${m.name}: ${sample.error}`, t('siteAdmin.webviewManage.registers.toasts.testReadFailedTitle'))
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.registers.toasts.testReadFailed'))
  } finally {
    testingId.value = null
  }
}

// Dashboard actions, reorder, and layout
async function saveDashboard(payload: DashboardOptionsPayload) {
  try {
    if (editingDash.value) {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/dashboards/${editingDash.value.id}`, {
        method: 'PATCH',
        body: JSON.stringify({
          name: payload.name,
          isDefault: payload.isDefault,
          pollIntervalMs: payload.pollIntervalMs,
          layout: payload.layout,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.dashboards.toasts.updated', { name: payload.name }))
    } else {
      const created = await apiRequest<WebviewDashboard>(`/api/v1/webview/sites/${siteId.value}/operator/dashboards`, {
        method: 'POST',
        body: JSON.stringify({
          name: payload.name,
          isDefault: payload.isDefault,
          pollIntervalMs: payload.pollIntervalMs,
          layout: payload.layout,
        }),
      })
      selectedDashId.value = created.id
      toast.success(t('siteAdmin.webviewManage.dashboards.toasts.created', { name: payload.name }))
    }
    dashModalOpen.value = false
    editingDash.value = null
    await loadAll()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.saveFailed'))
  }
}

async function updateSelectedDashLayout(patch: { density?: TileDensity }) {
  const dash = selectedDash.value
  if (!dash) return
  const nextLayout = { ...resolveDashboardLayout(dash.layout), ...patch }
  dash.layout = nextLayout
  try {
    await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/dashboards/${dash.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ layout: nextLayout }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.layoutFailed'))
    await loadAll()
  }
}

function confirmDeleteDashboard(d: WebviewDashboard) {
  askDelete(
    t('siteAdmin.webviewManage.dashboards.deleteModal.title'),
    d.name,
    t('siteAdmin.webviewManage.dashboards.deleteModal.description'),
    async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/dashboards/${d.id}`, { method: 'DELETE' })
        selectedDashId.value = ''
        toast.success(t('siteAdmin.webviewManage.dashboards.toasts.deleted', { name: d.name }))
        await loadAll()
      } catch (err) {
        toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.deleteFailed'))
      }
    },
  )
}

// Widget actions, canvas resize, and reorder
async function saveWidget(payload: WidgetDraftPayload) {
  if (!selectedDash.value) return
  try {
    if (payload.id) {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/widgets/${payload.id}`, {
        method: 'PATCH',
        body: JSON.stringify({
          name: payload.name,
          widgetType: payload.widgetType,
          registerMappingId: payload.registerMappingId || undefined,
          style: payload.style,
          extra: payload.extra,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.dashboards.toasts.tileUpdated', { name: payload.name }))
    } else {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/dashboards/${selectedDash.value.id}/widgets`, {
        method: 'POST',
        body: JSON.stringify({
          name: payload.name,
          widgetType: payload.widgetType,
          registerMappingId: payload.registerMappingId || undefined,
          sortOrder: selectedDash.value.widgets.length,
          style: payload.style,
          extra: payload.extra,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.dashboards.toasts.tileAdded', { name: payload.name }))
    }
    widgetModalOpen.value = false
    editingWidget.value = null
    await loadAll()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileSaveFailed'))
  }
}

async function resizeWidgetOnCanvas(w: WebviewWidget, nextSize: TileSize) {
  if (!selectedDash.value) return
  const nextStyle = { ...(w.style || {}), tileSize: nextSize }
  w.style = nextStyle
  try {
    await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/widgets/${w.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ style: nextStyle }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileResizeFailed'))
    await loadAll()
  }
}

async function reorderWidgetsOnCanvas(orderedWidgets: WebviewWidget[]) {
  if (!selectedDash.value) return
  selectedDash.value.widgets = orderedWidgets.map((w, idx) => ({ ...w, sortOrder: idx }))
  try {
    await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/dashboards/${selectedDash.value.id}/widgets/reorder`, {
      method: 'POST',
      body: JSON.stringify({ widgetIds: orderedWidgets.map((w) => w.id) }),
    })
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileReorderFailed'))
    await loadAll()
  }
}

function confirmDeleteWidget(w: WebviewWidget) {
  widgetModalOpen.value = false
  askDelete(
    t('siteAdmin.webviewManage.dashboards.deleteTileModal.title'),
    w.name,
    t('siteAdmin.webviewManage.dashboards.deleteTileModal.description'),
    async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/widgets/${w.id}`, { method: 'DELETE' })
        toast.success(t('siteAdmin.webviewManage.dashboards.toasts.tileRemoved', { name: w.name }))
        await loadAll()
      } catch (err) {
        toast.error(err, t('siteAdmin.webviewManage.dashboards.toasts.tileRemoveFailed'))
      }
    },
  )
}

// History entry actions
async function saveHistoryEntry() {
  try {
    if (editingHistId.value) {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/history-entries/${editingHistId.value}`, {
        method: 'PATCH',
        body: JSON.stringify({
          pollIntervalSeconds: Number(histPollSec.value),
          retentionDays: Number(histRetentionDays.value),
          isActive: histActive.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.history.toasts.updated'))
    } else {
      if (!histMappingId.value) {
        toast.error(
          t('siteAdmin.webviewManage.history.modal.selectRegisterError'),
          t('siteAdmin.members.validationErrorTitle'),
        )
        return
      }
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/history-entries`, {
        method: 'POST',
        body: JSON.stringify({
          registerMappingId: histMappingId.value,
          pollIntervalSeconds: Number(histPollSec.value),
          retentionDays: Number(histRetentionDays.value),
        }),
      })
      toast.success(t('siteAdmin.webviewManage.history.toasts.added'))
    }
    histModalOpen.value = false
    await loadAll()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.history.toasts.saveFailed'))
  }
}

function confirmDeleteHistoryEntry(he: HistoryEntry) {
  const m = mappingMap.value[he.registerMappingId]
  const title = isSubSite.value
    ? t('siteAdmin.webviewManage.history.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.history.deleteModal.siteTitle')
  const desc = isSubSite.value
    ? t('siteAdmin.webviewManage.history.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.history.deleteModal.siteDesc')
  askDelete(title, m ? registerKeyLabel(m) : he.registerMappingId, desc, async () => {
    try {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/history-entries/${he.id}`, { method: 'DELETE' })
      toast.success(
        isSubSite.value
          ? t('siteAdmin.webviewManage.history.toasts.removedSubSite')
          : t('siteAdmin.webviewManage.history.toasts.removed'),
      )
      await loadAll()
    } catch (err) {
      toast.error(err, t('siteAdmin.webviewManage.history.toasts.removeFailed'))
    }
  })
}

async function toggleMemberWrite(member: SiteMember, canWrite: boolean) {
  try {
    await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/member-policies`, {
      method: 'PUT',
      body: JSON.stringify({ userId: member.userId, canWrite }),
    })
    toast.success(t('siteAdmin.webviewManage.policies.toasts.updated', { email: member.email }))
    await loadAll()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.policies.toasts.updateFailed'))
  }
}

// Alarm rule actions
async function saveAlarmRule() {
  alarmSubmitted.value = true
  if (alarmEmailDraft.value.trim()) {
    addAlarmEmailsFromDraft()
    if (alarmEmailErr.value) {
      toast.error(alarmEmailErr.value, t('siteAdmin.members.validationErrorTitle'))
      return
    }
  }
  const vErr = firstError(alarmErrors.value)
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const deadband = alarmNeedsDeadband.value ? Number(alarmDeadband.value || '0') : 0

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
    isActive: alarmActive.value,
  }

  try {
    if (editingAlarmId.value) {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules/${editingAlarmId.value}`, {
        method: 'PATCH',
        body: JSON.stringify(payload),
      })
      toast.success(t('siteAdmin.webviewManage.alarms.toasts.updated', { name: payload.name }))
    } else {
      await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`, {
        method: 'POST',
        body: JSON.stringify(payload),
      })
      toast.success(t('siteAdmin.webviewManage.alarms.toasts.created', { name: payload.name }))
    }
    alarmModalOpen.value = false
    await loadAll()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.alarms.toasts.saveFailed'))
  }
}

function confirmDeleteAlarmRule(r: AlarmRule) {
  const title = isSubSite.value
    ? t('siteAdmin.webviewManage.alarms.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.alarms.deleteModal.siteTitle')
  const desc = isSubSite.value
    ? t('siteAdmin.webviewManage.alarms.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.alarms.deleteModal.siteDesc')
  askDelete(
    title,
    r.name,
    desc,
    async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules/${r.id}`, { method: 'DELETE' })
        toast.success(
          isSubSite.value
            ? t('siteAdmin.webviewManage.alarms.toasts.removedSubSite', { name: r.name })
            : t('siteAdmin.webviewManage.alarms.toasts.deleted', { name: r.name }),
        )
        await loadAll()
      } catch (err) {
        toast.error(
          err,
          isSubSite.value
            ? t('siteAdmin.webviewManage.alarms.toasts.removeFailed')
            : t('siteAdmin.webviewManage.alarms.toasts.deleteFailed'),
        )
      }
    },
  )
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div>
      <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.webviewManage.title') }}</h1>
      <p class="mt-0.5 text-xs text-slate-400">
        {{ t('siteAdmin.webviewManage.subtitle') }}
      </p>
    </div>

    <!-- Tabs (horizontally scrollable strip on mobile, wrapped on sm+) -->
    <div class="no-scrollbar -mx-4 flex items-center gap-1.5 overflow-x-auto border-b border-slate-800 px-4 pb-3 sm:mx-0 sm:flex-wrap sm:gap-2 sm:px-0">
      <button
        type="button"
        class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
        :class="activeTab === 'devices' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
        @click="activeTab = 'devices'"
      >
        <Cpu class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.tabs.devices', { count: devices.length }) }}
      </button>
      <button
        type="button"
        class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
        :class="activeTab === 'mappings' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
        @click="activeTab = 'mappings'"
      >
        <Sliders class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.tabs.mappings', { count: mappings.length }) }}
      </button>
      <button
        type="button"
        class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
        :class="activeTab === 'dashboards' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
        @click="activeTab = 'dashboards'"
      >
        <LayoutGrid class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.tabs.dashboards', { count: dashboards.length }) }}
      </button>
      <button
        type="button"
        class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
        :class="activeTab === 'history' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
        @click="activeTab = 'history'"
      >
        <Database class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.tabs.history', { count: historyEntries.length }) }}
      </button>
      <button
        type="button"
        class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
        :class="activeTab === 'alarms' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
        @click="activeTab = 'alarms'"
      >
        <Bell class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.tabs.alarms', { count: alarmRules.length }) }}
      </button>
      <button
        type="button"
        class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
        :class="activeTab === 'policies' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
        @click="activeTab = 'policies'"
      >
        <ShieldCheck class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.tabs.policies', { count: siteMembersOnly.length }) }}
      </button>
    </div>

    <!-- TAB 1: DEVICES -->
    <div v-if="activeTab === 'devices'" class="space-y-4">
      <div class="flex flex-wrap items-center justify-end gap-2">
        <button
          v-if="isSubSite"
          type="button"
          class="inline-flex h-9 items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25"
          @click="openImportModal('devices')"
        >
          <Download class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
        </button>
        <button
          type="button"
          class="inline-flex h-9 items-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400"
          @click="openCreateDevice"
        >
          <Plus class="h-4 w-4" /> {{ t('siteAdmin.webviewManage.devices.addButton') }}
        </button>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div v-for="d in devicesPag.paginatedItems.value" :key="d.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="truncate text-sm font-semibold text-white">{{ d.name }}</p>
                <p class="mt-0.5 font-mono text-slate-300">{{ d.host }}:{{ d.port }}</p>
              </div>
              <StatusBadge :status="d.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
            </div>
            <p class="font-mono text-[11px] text-slate-400">{{ d.protocol }}</p>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 hover:bg-slate-700"
                @click="openEditDevice(d)"
              >
                <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
              </button>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.devices.deleteAria')"
                class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                @click="confirmDeleteDevice(d)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <div v-if="devices.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.devices.empty') }}
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.devices.table.name') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.devices.table.endpoint') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.devices.table.protocol') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.devices.table.status') }}</th>
                <th class="px-4 py-3 text-right">{{ t('siteAdmin.webviewManage.devices.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="d in devicesPag.paginatedItems.value" :key="d.id" class="hover:bg-slate-800/30">
                <td class="px-4 py-3 font-medium text-white">{{ d.name }}</td>
                <td class="px-4 py-3 font-mono text-slate-300">{{ d.host }}:{{ d.port }}</td>
                <td class="px-4 py-3 font-mono text-slate-400">{{ d.protocol }}</td>
                <td class="px-4 py-3"><StatusBadge :status="d.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" /></td>
                <td class="px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] text-slate-200 transition hover:bg-slate-700"
                      @click="openEditDevice(d)"
                    >
                      <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.devices.deleteAria')"
                      class="inline-flex items-center rounded border border-rose-500/30 bg-rose-500/10 p-1 text-rose-300 transition hover:bg-rose-500/20"
                      @click="confirmDeleteDevice(d)"
                    >
                      <Trash2 class="h-3.5 w-3.5" />
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="devices.length === 0">
                <td colspan="5" class="px-4 py-8 text-center text-slate-500">{{ t('siteAdmin.webviewManage.devices.empty') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="devicesPag.page.value"
          v-model:page-size="devicesPag.pageSize.value"
          :total-items="devicesPag.totalItems.value"
        />
      </div>
    </div>

    <!-- TAB 2: REGISTERS -->
    <div v-if="activeTab === 'mappings'" class="space-y-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div>
          <span
            v-if="!isSubSite && siteLimits?.maxRegisters !== undefined"
            class="inline-flex rounded-md border px-2.5 py-1 font-mono text-xs tabular-nums"
            :class="
              mappings.length >= siteLimits.maxRegisters
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                : 'border-slate-700 bg-slate-900/70 text-slate-300'
            "
          >
            {{ t('siteAdmin.webviewManage.registers.limitBadge', { used: mappings.length, max: siteLimits.maxRegisters }) }}
          </span>
        </div>
        <div class="flex flex-wrap items-center gap-2">
          <button
            v-if="isSubSite"
            type="button"
            class="inline-flex h-9 items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25"
            @click="openImportModal('mappings')"
          >
            <Download class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
          </button>
          <button
            type="button"
            :disabled="devices.length === 0 || (!isSubSite && siteLimits?.maxRegisters !== undefined && mappings.length >= siteLimits.maxRegisters)"
            class="inline-flex h-9 items-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40"
            @click="openCreateRegister"
          >
            <Plus class="h-4 w-4" /> {{ t('siteAdmin.webviewManage.registers.addButton') }}
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div v-for="m in mappingsPag.paginatedItems.value" :key="m.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="truncate text-sm font-semibold text-white">{{ m.name }}</p>
                <p class="text-[11px] text-slate-400">{{ (m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-' }}</p>
              </div>
              <span class="shrink-0 rounded bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-300">
                {{ m.protocolAttributes?.accessMode === 'READ_WRITE' ? 'R/W' : 'R' }}
              </span>
            </div>

            <div class="rounded-lg border border-slate-800/80 bg-slate-950/60 p-2.5 font-mono text-[11px] text-slate-300 space-y-1">
              <p class="break-words">
                unit {{ m.protocolAttributes?.slaveAddress ?? 1 }} |
                {{ m.protocolAttributes?.functionCode }} @ {{ m.protocolAttributes?.registerAddress }}
                [{{ m.protocolAttributes?.dataType }}/{{ m.protocolAttributes?.wordOrder || 'BIG' }}]
              </p>
              <p v-if="m.protocolAttributes?.unit || m.protocolAttributes?.precision !== undefined" class="text-sky-300">
                {{ m.protocolAttributes?.unit || '' }}{{ m.protocolAttributes?.unit && m.protocolAttributes?.precision !== undefined ? ' ' : '' }}{{ m.protocolAttributes?.precision !== undefined ? `10^${-m.protocolAttributes.precision}` : '' }}
              </p>
              <p v-if="testResults[m.id]" class="pt-0.5">
                <span v-if="testResults[m.id]?.quality === 'GOOD'" class="text-emerald-300">
                  {{ t('siteAdmin.webviewManage.registers.testPrefix', { value: testResults[m.id].value }) }}
                </span>
                <span v-else class="break-words text-rose-300">
                  {{ t('siteAdmin.webviewManage.registers.badPrefix', { error: testResults[m.id].error || '' }) }}
                </span>
              </p>
            </div>

            <div class="flex items-center gap-2">
              <button
                type="button"
                :disabled="testingId === m.id"
                class="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/15 px-2.5 text-[11px] font-medium text-sky-200 hover:bg-sky-500/25 disabled:opacity-40"
                @click="testRead(m)"
              >
                <Play class="h-3 w-3" />
                {{ testingId === m.id ? t('siteAdmin.webviewManage.registers.reading') : t('siteAdmin.webviewManage.registers.test') }}
              </button>
              <button
                type="button"
                class="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 hover:bg-slate-700"
                @click="openEditRegister(m)"
              >
                <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
              </button>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.registers.deleteAria')"
                class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                @click="confirmDeleteRegister(m)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <div v-if="mappings.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.registers.empty') }}
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.registers.table.name') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.registers.table.device') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.registers.table.protocolAttributes') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.registers.table.access') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.registers.table.liveTest') }}</th>
                <th class="px-4 py-3 text-right">{{ t('siteAdmin.webviewManage.registers.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="m in mappingsPag.paginatedItems.value" :key="m.id" class="hover:bg-slate-800/30">
                <td class="px-4 py-3 font-medium text-white">{{ m.name }}</td>
                <td class="px-4 py-3 text-slate-300">{{ (m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-' }}</td>
                <td class="px-4 py-3 font-mono text-slate-300">
                  unit {{ m.protocolAttributes?.slaveAddress ?? 1 }} |
                  {{ m.protocolAttributes?.functionCode }} @ {{ m.protocolAttributes?.registerAddress }}
                  [{{ m.protocolAttributes?.dataType }}/{{ m.protocolAttributes?.wordOrder || 'BIG' }}]
                  <span
                    v-if="m.protocolAttributes?.unit || m.protocolAttributes?.precision !== undefined"
                    class="ml-1.5 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-sky-300"
                  >
                    {{ m.protocolAttributes?.unit || '' }}{{ m.protocolAttributes?.unit && m.protocolAttributes?.precision !== undefined ? ' ' : '' }}{{ m.protocolAttributes?.precision !== undefined ? `10^${-m.protocolAttributes.precision}` : '' }}
                  </span>
                </td>
                <td class="px-4 py-3 font-mono text-slate-400">
                  {{ m.protocolAttributes?.accessMode === 'READ_WRITE' ? 'R/W' : 'R' }}
                </td>
                <td class="px-4 py-3 font-mono">
                  <span v-if="testResults[m.id]?.quality === 'GOOD'" class="text-emerald-300">
                    {{ testResults[m.id].value }}
                  </span>
                  <span v-else-if="testResults[m.id]" class="text-rose-300" :title="testResults[m.id].error">
                    {{ t('siteAdmin.webviewManage.registers.badPrefix', { error: testResults[m.id].error || '' }) }}
                  </span>
                  <span v-else class="text-slate-600">-</span>
                </td>
                <td class="px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      :disabled="testingId === m.id"
                      class="inline-flex items-center gap-1 rounded border border-sky-500/40 bg-sky-500/15 px-2 py-1 text-[11px] text-sky-200 transition hover:bg-sky-500/25 disabled:opacity-40"
                      @click="testRead(m)"
                    >
                      <Play class="h-3 w-3" />
                      {{ testingId === m.id ? t('siteAdmin.webviewManage.registers.reading') : t('siteAdmin.webviewManage.registers.test') }}
                    </button>
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] text-slate-200 transition hover:bg-slate-700"
                      @click="openEditRegister(m)"
                    >
                      <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.registers.deleteAria')"
                      class="inline-flex items-center rounded border border-rose-500/30 bg-rose-500/10 p-1 text-rose-300 transition hover:bg-rose-500/20"
                      @click="confirmDeleteRegister(m)"
                    >
                      <Trash2 class="h-3.5 w-3.5" />
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="mappings.length === 0">
                <td colspan="6" class="px-4 py-8 text-center text-slate-500">{{ t('siteAdmin.webviewManage.registers.empty') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="mappingsPag.page.value"
          v-model:page-size="mappingsPag.pageSize.value"
          :total-items="mappingsPag.totalItems.value"
        />
      </div>
    </div>

    <!-- TAB 3: DASHBOARDS & WIDGETS (Full-Width WYSIWYG Tile Studio) -->
    <div v-if="activeTab === 'dashboards'" class="space-y-4">
      <!-- Dashboard Selector Bar (Full-width strip, drag-to-reorder pages) -->
      <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-900/60 p-3">
        <div
          class="no-scrollbar flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto"
          :class="draggedDashId ? 'select-none' : ''"
        >
          <button
            v-for="d in orderedDashboards"
            :key="d.id"
            type="button"
            draggable="true"
            :title="t('siteAdmin.webviewManage.dashboards.dragTitle')"
            class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition"
            :class="[
              selectedDash?.id === d.id
                ? 'border-amber-500/60 bg-amber-500/15 text-amber-200'
                : 'border-slate-800 bg-slate-950/60 text-slate-300 hover:border-slate-700 hover:text-white',
              draggedDashId === d.id ? 'opacity-40 cursor-grabbing' : 'cursor-grab',
            ]"
            @dragstart="onDashDragStart($event, d.id)"
            @dragover.prevent="onDashDragOver(d.id)"
            @drop.prevent="finishDashDrag"
            @dragend="finishDashDrag"
            @click="selectedDashId = d.id"
          >
            <GripVertical class="h-3.5 w-3.5 shrink-0 opacity-45" />
            <Star v-if="d.isDefault" class="h-3 w-3 shrink-0 text-amber-400" :title="t('siteAdmin.webviewManage.dashboards.defaultTooltip')" />
            <LayoutGrid v-else class="h-3.5 w-3.5 shrink-0 opacity-70" />
            <span>{{ d.name }}</span>
            <span class="rounded bg-slate-900/80 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
              {{ d.widgets.length }}
            </span>
          </button>

          <p v-if="dashboards.length === 0" class="px-2 text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.dashboards.emptyStrip') }}
          </p>
        </div>

        <button
          type="button"
          class="inline-flex h-9 shrink-0 items-center gap-1.5 rounded-lg bg-amber-500 px-3 text-xs font-semibold text-slate-950 transition hover:bg-amber-400"
          @click="openCreateDashboard"
        >
          <Plus class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.dashboards.newButton') }}
        </button>
      </div>

      <!-- Empty Dashboards State -->
      <div
        v-if="!selectedDash"
        class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
      >
        <LayoutGrid class="h-9 w-9 text-slate-700" />
        <p class="mt-3 text-sm font-medium text-slate-300">{{ t('siteAdmin.webviewManage.dashboards.emptyTitle') }}</p>
        <p class="mt-1 max-w-md text-xs text-slate-500">
          {{ t('siteAdmin.webviewManage.dashboards.emptyDesc') }}
        </p>
        <button
          type="button"
          class="mt-4 inline-flex h-9 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400"
          @click="openCreateDashboard"
        >
          <Plus class="h-4 w-4" /> {{ t('siteAdmin.webviewManage.dashboards.newButton') }}
        </button>
      </div>

      <!-- Selected Dashboard WYSIWYG Studio (100% Full Horizontal Width) -->
      <div v-else class="space-y-4">
        <!-- Studio Header & Live Layout Controls -->
        <div class="flex flex-col gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 sm:p-4">
          <div class="flex flex-wrap items-center justify-between gap-2.5">
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <h3 class="truncate text-base font-semibold tracking-tight text-white">
                {{ selectedDash.name }}
              </h3>
              <span class="rounded bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-400">
                {{ selectedDash.pollIntervalMs || 1000 }} ms
              </span>
              <span
                v-if="selectedDash.isDefault"
                class="rounded-full border border-amber-500/35 bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold uppercase text-amber-200"
              >
                {{ t('siteAdmin.webviewManage.dashboards.defaultBadge') }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-1.5">
              <button
                type="button"
                class="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-2.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
                @click="openEditDashboard(selectedDash)"
              >
                <SlidersHorizontal class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.dashboards.settingsButton') }}
              </button>
              <RouterLink
                :to="`/sites/${siteId}/webview/${selectedDash.id}`"
                class="inline-flex h-8 items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-2.5 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25"
              >
                <ExternalLink class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.dashboards.liveViewButton') }}
              </RouterLink>
              <button
                type="button"
                :title="t('siteAdmin.webviewManage.dashboards.deleteAria')"
                :aria-label="t('siteAdmin.webviewManage.dashboards.deleteAria')"
                class="flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
                @click="confirmDeleteDashboard(selectedDash)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          <!-- Scale Quick Bar + Add Tile CTA -->
          <div class="flex flex-wrap items-center justify-between gap-3 border-t border-slate-800/80 pt-3 text-xs">
            <div class="flex items-center gap-1.5">
              <span class="text-[11px] font-medium text-slate-400">{{ t('siteAdmin.webviewManage.dashboards.scaleLabel') }}</span>
              <div class="inline-flex rounded-lg border border-slate-700/80 bg-slate-950/80 p-0.5 text-[11px]">
                <button
                  v-for="opt in DASH_DENSITY_OPTIONS"
                  :key="opt.value"
                  type="button"
                  class="rounded-md px-2 py-1 font-medium transition"
                  :class="
                    selectedDashLayout.density === opt.value
                      ? 'bg-amber-500 text-slate-950'
                      : 'text-slate-300 hover:text-white'
                  "
                  @click="updateSelectedDashLayout({ density: opt.value })"
                >
                  {{ opt.label }}
                </button>
              </div>
            </div>

            <button
              type="button"
              class="inline-flex h-8 shrink-0 items-center gap-1 rounded-lg bg-amber-500 px-3 text-xs font-semibold text-slate-950 transition hover:bg-amber-400"
              @click="openCreateWidget"
            >
              <Plus class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.dashboards.addTileButton') }}
            </button>
          </div>
        </div>

        <!-- Live End-Result Tile Canvas (Exact same grid & tiles as WebView) -->
        <DashboardTileGrid
          :widgets="selectedDash.widgets"
          :site-id="siteId"
          :layout="selectedDash.layout"
          :mappings-by-id="mappingMap"
          :can-write="true"
          :editing="true"
          @add="openCreateWidget"
          @edit="openEditWidget"
          @delete="confirmDeleteWidget"
          @resize="resizeWidgetOnCanvas"
          @reorder="reorderWidgetsOnCanvas"
        />
      </div>
    </div>

    <!-- TAB 4: HISTORY KEYS -->
    <div v-if="activeTab === 'history'" class="space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h3 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.history.title') }}</h3>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.history.subtitle') }}
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2 self-start sm:self-auto">
          <button
            v-if="isSubSite"
            type="button"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25"
            @click="openImportModal('history')"
          >
            <Download class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
          </button>
          <button
            type="button"
            :disabled="availableHistoryMappings.length === 0"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40"
            @click="openCreateHistoryEntry"
          >
            <Plus class="h-4 w-4" /> {{ t('siteAdmin.webviewManage.history.addKeyButton') }}
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div v-for="he in historyPag.paginatedItems.value" :key="he.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <p class="min-w-0 break-words font-mono text-slate-200">
                {{ mappingMap[he.registerMappingId] ? registerKeyLabel(mappingMap[he.registerMappingId]) : he.registerMappingId }}
              </p>
              <StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
            </div>
            <div class="flex items-center gap-3 font-mono text-[11px] text-slate-400">
              <span>{{ t('siteAdmin.webviewManage.history.pollPrefix', { value: formatPollInterval(he.pollIntervalSeconds) }) }}</span>
              <span>|</span>
              <span>{{ t('siteAdmin.webviewManage.history.keepPrefix', { value: formatRetention(he.retentionDays) }) }}</span>
            </div>
            <div class="flex items-center gap-2">
              <button
                type="button"
                class="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 hover:bg-slate-700"
                @click="openEditHistoryEntry(he)"
              >
                <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
              </button>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.history.removeAria')"
                class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                @click="confirmDeleteHistoryEntry(he)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <div v-if="historyEntries.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.history.empty') }}
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.history.table.registerKey') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.history.table.pollInterval') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.history.table.retention') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.history.table.status') }}</th>
                <th class="px-4 py-3 text-right">{{ t('siteAdmin.webviewManage.history.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="he in historyPag.paginatedItems.value" :key="he.id" class="hover:bg-slate-800/30">
                <td class="px-4 py-3 font-mono text-slate-200">
                  {{ mappingMap[he.registerMappingId] ? registerKeyLabel(mappingMap[he.registerMappingId]) : he.registerMappingId }}
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                  {{ formatPollInterval(he.pollIntervalSeconds) }}
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                  {{ formatRetention(he.retentionDays) }}
                </td>
                <td class="px-4 py-3">
                  <StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
                </td>
                <td class="px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] text-slate-200 transition hover:bg-slate-700"
                      @click="openEditHistoryEntry(he)"
                    >
                      <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.history.removeAria')"
                      class="inline-flex items-center rounded border border-rose-500/30 bg-rose-500/10 p-1 text-rose-300 transition hover:bg-rose-500/20"
                      @click="confirmDeleteHistoryEntry(he)"
                    >
                      <Trash2 class="h-3.5 w-3.5" />
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="historyEntries.length === 0">
                <td colspan="5" class="px-4 py-8 text-center text-slate-500">{{ t('siteAdmin.webviewManage.history.empty') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="historyPag.page.value"
          v-model:page-size="historyPag.pageSize.value"
          :total-items="historyPag.totalItems.value"
        />
      </div>
    </div>

    <!-- TAB 5: ALARM RULES -->
    <div v-if="activeTab === 'alarms'" class="space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h3 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.alarms.title') }}</h3>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.subtitle') }}
          </p>
        </div>
        <div class="flex flex-wrap items-center gap-2 self-start sm:self-auto">
          <button
            v-if="isSubSite"
            type="button"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25"
            @click="openImportModal('alarms')"
          >
            <Download class="h-3.5 w-3.5" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
          </button>
          <button
            type="button"
            :disabled="mappings.length === 0"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40"
            @click="openCreateAlarmRule"
          >
            <Plus class="h-4 w-4" /> {{ t('siteAdmin.webviewManage.alarms.addButton') }}
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div v-for="r in alarmsPag.paginatedItems.value" :key="r.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="truncate text-sm font-semibold text-white">{{ r.name }}</p>
                <p class="text-[11px] text-slate-400">
                  {{ r.registerName || r.registerMappingId }}
                  <span v-if="r.deviceName"> ({{ r.deviceName }})</span>
                </p>
              </div>
              <span
                class="shrink-0 rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                :class="alarmSeverityBadgeClass(r.severity)"
              >
                {{ alarmSeverityLabel(r.severity) }}
              </span>
            </div>

            <div class="flex flex-wrap items-center gap-2">
              <span
                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                :class="alarmRuntimeBadgeClass(r)"
              >
                {{ alarmRuntimeLabel(r) }}
              </span>
              <span class="font-mono text-[11px] text-slate-200">
                {{ alarmConditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}
              </span>
              <span v-if="r.clearDeadband > 0" class="font-mono text-[10px] text-slate-400">
                {{ t('siteAdmin.webviewManage.alarms.deadbandParen', { value: r.clearDeadband }) }}
              </span>
            </div>

            <div class="flex items-center justify-between text-[11px] text-slate-400">
              <span class="font-mono">
                {{ t('siteAdmin.webviewManage.alarms.holdPollMobile', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}
              </span>
              <span v-if="r.notifyEmails.length > 0" class="inline-flex items-center gap-1 text-sky-300">
                <Mail class="h-3.5 w-3.5" /> {{ r.notifyEmails.length }}
              </span>
            </div>

            <div class="flex items-center gap-2 pt-0.5">
              <button
                type="button"
                class="inline-flex h-8 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 hover:bg-slate-700"
                @click="openEditAlarmRule(r)"
              >
                <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
              </button>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.alarms.deleteAria')"
                class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 hover:bg-rose-500/20"
                @click="confirmDeleteAlarmRule(r)"
              >
                <Trash2 class="h-3.5 w-3.5" />
              </button>
            </div>
          </div>
          <div v-if="alarmRules.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.alarms.empty') }}
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.alarms.table.rule') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.alarms.table.register') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.alarms.table.condition') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.alarms.table.holdPoll') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.alarms.table.severity') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.alarms.table.state') }}</th>
                <th class="px-4 py-3">{{ t('siteAdmin.webviewManage.alarms.table.notify') }}</th>
                <th class="px-4 py-3 text-right">{{ t('siteAdmin.webviewManage.alarms.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="r in alarmsPag.paginatedItems.value" :key="r.id" class="hover:bg-slate-800/30">
                <td class="px-4 py-3 font-medium text-white">{{ r.name }}</td>
                <td class="px-4 py-3 text-slate-300">
                  <p>{{ r.registerName || r.registerMappingId }}</p>
                  <p v-if="r.deviceName" class="text-[11px] text-slate-500">{{ r.deviceName }}</p>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-200">
                  <span>{{ alarmConditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}</span>
                  <span v-if="r.clearDeadband > 0" class="block text-[10px] text-slate-400">
                    {{
                      t('siteAdmin.webviewManage.alarms.deadbandLabel', {
                        value: `${r.clearDeadband}${r.unit ? ` ${r.unit}` : ''}`,
                      })
                    }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                  {{ t('siteAdmin.webviewManage.alarms.holdPollDesktop', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}
                </td>
                <td class="whitespace-nowrap px-4 py-3">
                  <span
                    class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                    :class="alarmSeverityBadgeClass(r.severity)"
                  >
                    {{ alarmSeverityLabel(r.severity) }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3">
                  <span
                    class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                    :class="alarmRuntimeBadgeClass(r)"
                  >
                    {{ alarmRuntimeLabel(r) }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-slate-300">
                  <span
                    v-if="r.notifyEmails.length > 0"
                    class="inline-flex items-center gap-1 text-[11px]"
                    :title="r.notifyEmails.join(', ')"
                  >
                    <Mail class="h-3.5 w-3.5 text-sky-400" />
                    {{ r.notifyEmails.length }}
                  </span>
                  <span v-else class="text-slate-500">-</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2 py-1 text-[11px] text-slate-200 transition hover:bg-slate-700"
                      @click="openEditAlarmRule(r)"
                    >
                      <Edit3 class="h-3 w-3" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.alarms.deleteAria')"
                      class="inline-flex items-center rounded border border-rose-500/30 bg-rose-500/10 p-1 text-rose-300 transition hover:bg-rose-500/20"
                      @click="confirmDeleteAlarmRule(r)"
                    >
                      <Trash2 class="h-3.5 w-3.5" />
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="alarmRules.length === 0">
                <td colspan="8" class="px-4 py-8 text-center text-slate-500">
                  {{ t('siteAdmin.webviewManage.alarms.empty') }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="alarmsPag.page.value"
          v-model:page-size="alarmsPag.pageSize.value"
          :total-items="alarmsPag.totalItems.value"
        />
      </div>
    </div>

    <!-- TAB 6: MEMBER WRITE POLICIES -->
    <div v-if="activeTab === 'policies'" class="space-y-4">
      <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <div class="px-4 pt-4 pb-3 sm:px-5 sm:pt-5">
          <h3 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.policies.title') }}</h3>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.policies.subtitle') }}
          </p>
        </div>

        <!-- Mobile Cards -->
        <div class="divide-y divide-slate-800/70 md:hidden">
          <div v-for="m in policiesPag.paginatedItems.value" :key="m.userId" class="flex items-center justify-between gap-3 p-4 text-xs">
            <div class="min-w-0">
              <p class="break-all font-medium text-white">{{ m.email }}</p>
              <p class="mt-0.5 font-mono text-[10px] text-slate-400">SITE_MEMBER</p>
            </div>
            <label class="inline-flex shrink-0 items-center gap-2 text-xs text-slate-200">
              <input
                type="checkbox"
                :checked="Boolean(policyMap[m.userId])"
                @change="toggleMemberWrite(m, ($event.target as HTMLInputElement).checked)"
              />
              {{ t('siteAdmin.webviewManage.policies.writeShort') }}
            </label>
          </div>
          <div v-if="siteMembersOnly.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.policies.empty') }}
          </div>
        </div>

        <!-- Desktop Table -->
        <div class="hidden overflow-x-auto md:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="px-5 py-2.5">{{ t('siteAdmin.webviewManage.policies.table.memberEmail') }}</th>
                <th class="px-4 py-2.5">{{ t('siteAdmin.webviewManage.policies.table.role') }}</th>
                <th class="px-5 py-2.5 text-right">{{ t('siteAdmin.webviewManage.policies.table.writePermission') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="m in policiesPag.paginatedItems.value" :key="m.userId" class="hover:bg-slate-800/30">
                <td class="px-5 py-3 font-medium text-white">{{ m.email }}</td>
                <td class="px-4 py-3 font-mono text-[11px] text-slate-400">SITE_MEMBER</td>
                <td class="px-5 py-3 text-right">
                  <label class="inline-flex items-center gap-2 text-xs text-slate-200">
                    <input
                      type="checkbox"
                      :checked="Boolean(policyMap[m.userId])"
                      @change="toggleMemberWrite(m, ($event.target as HTMLInputElement).checked)"
                    />
                    {{ t('siteAdmin.webviewManage.policies.allowWrites') }}
                  </label>
                </td>
              </tr>
              <tr v-if="siteMembersOnly.length === 0">
                <td colspan="3" class="px-5 py-6 text-center text-xs text-slate-500">
                  {{ t('siteAdmin.webviewManage.policies.empty') }}
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="policiesPag.page.value"
          v-model:page-size="policiesPag.pageSize.value"
          :total-items="policiesPag.totalItems.value"
        />
      </section>
    </div>

    <!-- MODAL: CREATE / EDIT DEVICE -->
    <Teleport to="body">
      <div v-if="deviceModalOpen" class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs" @click.self="deviceModalOpen = false">
        <form novalidate class="max-h-[90dvh] w-full max-w-md overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl space-y-4 sm:p-6" @submit.prevent="saveDevice">
          <div class="flex items-center justify-between">
            <h3 class="text-sm font-semibold text-white">
              {{ editingDeviceId ? t('siteAdmin.webviewManage.devices.modal.editTitle') : t('siteAdmin.webviewManage.devices.modal.addTitle') }}
            </h3>
            <button type="button" :aria-label="t('common.actions.closeModal')" class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white" @click="deviceModalOpen = false"><X class="h-4 w-4" /></button>
          </div>
          <div>
            <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.nameLabel') }}</label>
            <input
              v-model="devName"
              placeholder="PLC-1"
              class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-xs text-white focus:outline-none"
              :class="showDevErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
              @blur="devTouched.name = true"
            />
            <p v-if="showDevErr('name')" class="mt-1 text-[11px] text-rose-400">{{ showDevErr('name') }}</p>
          </div>
          <div class="grid gap-3 sm:grid-cols-3">
            <div class="sm:col-span-2">
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.ipLabel') }}</label>
              <HostIpInput
                v-model="devHost"
                :site-id="siteId"
                :placeholder="deviceHostPlaceholder"
                :invalid="!!showDevErr('host')"
                @blur="devTouched.host = true"
              />
              <p v-if="showDevErr('host')" class="mt-1 text-[11px] text-rose-400">{{ showDevErr('host') }}</p>
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.portLabel') }}</label>
              <NumericTextInput
                v-model="devPort"
                :min="1"
                :max="65535"
                required
                placeholder="502"
                :external-error="showDevErr('port')"
                @blur="devTouched.port = true"
              />
            </div>
          </div>
          <div>
            <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.protocolLabel') }}</label>
            <CustomSelect
              v-model="devProto"
              :options="PROTOCOL_OPTIONS"
              :aria-label="t('siteAdmin.webviewManage.devices.modal.protocolAria')"
            />
          </div>
          <label v-if="editingDeviceId" class="inline-flex items-center gap-2 text-xs text-slate-300">
            <input v-model="devActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
          </label>
          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="rounded-lg border border-slate-700 px-3.5 py-2 text-xs text-slate-300" @click="deviceModalOpen = false">
              {{ t('common.actions.cancel') }}
            </button>
            <button type="submit" class="rounded-lg bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400">
              {{ t('siteAdmin.webviewManage.devices.modal.saveButton') }}
            </button>
          </div>
        </form>
      </div>
    </Teleport>

    <!-- MODAL: CREATE / EDIT REGISTER (Dynamic Protocol Attributes) -->
    <Teleport to="body">
      <div v-if="regModalOpen" class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs" @click.self="regModalOpen = false">
        <form novalidate class="max-h-[90dvh] w-full max-w-lg overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl space-y-4 sm:p-6" @submit.prevent="saveRegister">
          <div class="flex items-center justify-between">
            <h3 class="text-sm font-semibold text-white">
              {{ editingRegId ? t('siteAdmin.webviewManage.registers.modal.editTitle') : t('siteAdmin.webviewManage.registers.modal.addTitle') }}
            </h3>
            <button type="button" :aria-label="t('common.actions.closeModal')" class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white" @click="regModalOpen = false"><X class="h-4 w-4" /></button>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.deviceLabel') }}</label>
              <CustomSelect
                v-model="regDeviceId"
                :options="deviceSelectOptions"
                :invalid="Boolean(showRegErr('deviceId'))"
                :aria-label="t('siteAdmin.webviewManage.registers.modal.deviceAria')"
              />
              <p v-if="showRegErr('deviceId')" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('deviceId') }}</p>
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.nameLabel') }}</label>
              <input
                v-model="regName"
                :placeholder="t('siteAdmin.webviewManage.registers.modal.namePlaceholder')"
                class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-xs text-white focus:outline-none"
                :class="showRegErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
                @blur="regTouched.name = true"
              />
              <p v-if="showRegErr('name')" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('name') }}</p>
            </div>
          </div>

          <!-- Dynamic Protocol Section: MODBUS_TCP -->
          <div v-if="!selectedRegDevice || selectedRegDevice.protocol === 'MODBUS_TCP'" class="space-y-3 rounded-xl border border-slate-800 bg-slate-950/60 p-4">
            <p class="text-[11px] font-semibold uppercase tracking-wider text-amber-300">
              {{ t('siteAdmin.webviewManage.registers.modal.modbusSectionTitle') }}
            </p>
            <div class="grid gap-3 sm:grid-cols-3">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.slaveAddressLabel') }}</label>
                <NumericTextInput
                  v-model="regSlave"
                  :min="0"
                  :max="255"
                  required
                  placeholder="1"
                  input-class="bg-slate-900"
                  :external-error="showRegErr('slave')"
                  @blur="regTouched.slave = true"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.functionCodeLabel') }}</label>
                <CustomSelect
                  v-model="regFC"
                  :options="FC_OPTIONS"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.functionCodeAria')"
                  trigger-class="bg-slate-900"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.registerAddressLabel') }}</label>
                <NumericTextInput
                  v-model="regAddr"
                  :min="0"
                  :max="65535"
                  required
                  placeholder="0"
                  input-class="bg-slate-900"
                  :external-error="showRegErr('addr')"
                  @blur="regTouched.addr = true"
                />
              </div>
            </div>

            <div class="grid gap-3 sm:grid-cols-3">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.dataTypeLabel') }}</label>
                <CustomSelect
                  v-model="regDataType"
                  :options="DATA_TYPE_OPTIONS"
                  :disabled="regFC === 'READ_COIL' || regFC === 'READ_DISCRETE'"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.dataTypeAria')"
                  trigger-class="bg-slate-900"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.wordOrderLabel') }}</label>
                <CustomSelect
                  v-model="regWordOrder"
                  :options="WORD_ORDER_OPTIONS"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.wordOrderAria')"
                  trigger-class="bg-slate-900"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.accessLabel') }}</label>
                <CustomSelect
                  v-model="regAccess"
                  :options="ACCESS_OPTIONS"
                  :disabled="regFC === 'READ_DISCRETE' || regFC === 'READ_INPUT'"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.accessAria')"
                  trigger-class="bg-slate-900"
                />
              </div>
            </div>

            <div class="grid gap-3 border-t border-slate-800 pt-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.unitLabel') }}</label>
                <input
                  v-model="regUnit"
                  maxlength="32"
                  :placeholder="t('siteAdmin.widgetEditor.unitPlaceholder')"
                  class="w-full rounded-lg border bg-slate-900 px-3 py-2 text-xs text-white focus:outline-none"
                  :class="showRegErr('unit') ? 'border-rose-500' : 'border-slate-700 focus:border-amber-500'"
                  @blur="regTouched.unit = true"
                />
                <p v-if="showRegErr('unit')" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('unit') }}</p>
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.precisionLabel') }}</label>
                <NumericTextInput
                  v-model="regPrecision"
                  :min="-5"
                  :max="5"
                  allow-negative
                  placeholder="0"
                  input-class="bg-slate-900"
                  :external-error="showRegErr('precision')"
                  @blur="regTouched.precision = true"
                />
              </div>
            </div>
          </div>

          <label v-if="editingRegId" class="inline-flex items-center gap-2 text-xs text-slate-300">
            <input v-model="regActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
          </label>

          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="rounded-lg border border-slate-700 px-3.5 py-2 text-xs text-slate-300" @click="regModalOpen = false">
              {{ t('common.actions.cancel') }}
            </button>
            <button type="submit" class="rounded-lg bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400">
              {{ t('siteAdmin.webviewManage.registers.modal.saveButton') }}
            </button>
          </div>
        </form>
      </div>
    </Teleport>

    <!-- MODAL: CREATE / EDIT DASHBOARD (Shared WYSIWYG Options) -->
    <DashboardOptionsModal
      :open="dashModalOpen"
      :dashboard="editingDash"
      :default-if-new="dashboards.length === 0"
      @close="dashModalOpen = false"
      @save="saveDashboard"
    />

    <!-- MODAL: CREATE / EDIT WIDGET TILE (Shared Live Preview Editor) -->
    <WidgetEditModal
      :open="widgetModalOpen"
      :widget="editingWidget"
      :devices="devices"
      :mappings="mappings"
      @close="widgetModalOpen = false"
      @save="saveWidget"
      @delete="confirmDeleteWidget"
    />

    <!-- MODAL: ADD / EDIT HISTORY KEY -->
    <Teleport to="body">
      <div v-if="histModalOpen" class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs" @click.self="histModalOpen = false">
        <form class="max-h-[90dvh] w-full max-w-lg overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl space-y-4 sm:p-6" @submit.prevent="saveHistoryEntry">
          <div class="flex items-center justify-between">
            <h3 class="text-sm font-semibold text-white">
              {{ editingHistId ? t('siteAdmin.webviewManage.history.modal.editTitle') : t('siteAdmin.webviewManage.history.modal.addTitle') }}
            </h3>
            <button type="button" :aria-label="t('common.actions.closeModal')" class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white" @click="histModalOpen = false"><X class="h-4 w-4" /></button>
          </div>

          <RegisterPicker
            v-if="!editingHistId"
            v-model="histMappingId"
            :devices="devices"
            :mappings="availableHistoryMappings"
            :register-label="t('siteAdmin.webviewManage.history.modal.registerKeyLabel')"
            :placeholder="t('siteAdmin.webviewManage.history.modal.searchPlaceholder')"
          />
          <div v-else class="rounded-lg border border-slate-800 bg-slate-950/60 px-3 py-2.5">
            <p class="text-[11px] text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.registerKeyLabel') }}</p>
            <p class="mt-0.5 font-mono text-xs text-slate-200">
              {{ mappingMap[histMappingId] ? registerKeyLabel(mappingMap[histMappingId]) : histMappingId }}
            </p>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.pollIntervalLabel') }}</label>
              <CustomSelect
                v-model="histPollSec"
                :options="HIST_POLL_OPTIONS"
                :aria-label="t('siteAdmin.webviewManage.history.modal.pollIntervalAria')"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.retentionLabel') }}</label>
              <CustomSelect
                v-model="histRetentionDays"
                :options="HIST_RETENTION_OPTIONS"
                :aria-label="t('siteAdmin.webviewManage.history.modal.retentionAria')"
              />
            </div>
          </div>

          <div class="space-y-1.5">
            <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-3.5 py-2.5 text-xs">
              <span class="inline-flex items-center gap-1.5 text-slate-400">
                <Database class="h-3.5 w-3.5 text-sky-400" />
                {{ t('siteAdmin.webviewManage.history.modal.estimatedStorage') }}
              </span>
              <span class="font-mono text-sm font-semibold tabular-nums text-white">
                ~{{ formatBytes(histStorageEstimate.totalBytes) }}
              </span>
            </div>
            <p class="px-0.5 text-[11px] leading-relaxed text-slate-500">
              <template v-if="histRetentionDays > 30 && histPollSec < 60">
                {{
                  t('siteAdmin.webviewManage.history.modal.resolutionReduced', {
                    poll: formatPollInterval(histPollSec),
                    retention: formatRetention(histRetentionDays),
                  })
                }}
              </template>
              <template v-else>
                {{
                  t('siteAdmin.webviewManage.history.modal.resolutionFull', {
                    poll: formatPollInterval(histPollSec),
                    retention: formatRetention(histRetentionDays),
                  })
                }}
              </template>
            </p>
          </div>

          <label v-if="editingHistId" class="inline-flex items-center gap-2 text-xs text-slate-300">
            <input v-model="histActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
          </label>

          <div class="flex justify-end gap-2 pt-2">
            <button type="button" class="rounded-lg border border-slate-700 px-3.5 py-2 text-xs text-slate-300" @click="histModalOpen = false">
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="submit"
              :disabled="!editingHistId && !histMappingId"
              class="rounded-lg bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400 disabled:opacity-40"
            >
              {{ editingHistId ? t('siteAdmin.webviewManage.saveChanges') : t('siteAdmin.webviewManage.history.addKeyButton') }}
            </button>
          </div>
        </form>
      </div>
    </Teleport>

    <!-- MODAL: ADD / EDIT ALARM RULE -->
    <Teleport to="body">
      <div
        v-if="alarmModalOpen"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="alarmModalOpen = false"
      >
        <form
          novalidate
          class="max-h-[90dvh] w-full max-w-2xl overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl space-y-4 sm:p-6"
          @submit.prevent="saveAlarmRule"
        >
          <div class="flex items-center justify-between">
            <h3 class="text-sm font-semibold text-white">
              {{ editingAlarmId ? t('siteAdmin.webviewManage.alarms.modal.editTitle') : t('siteAdmin.webviewManage.alarms.modal.addTitle') }}
            </h3>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="alarmModalOpen = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.alarms.modal.ruleNameLabel') }}</label>
              <input
                v-model="alarmName"
                maxlength="120"
                :placeholder="t('siteAdmin.webviewManage.alarms.modal.ruleNamePlaceholder')"
                class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-xs text-white focus:outline-none"
                :class="showAlarmErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
                @blur="alarmTouched.name = true"
              />
              <p v-if="showAlarmErr('name')" class="mt-1 text-[11px] text-rose-400">{{ showAlarmErr('name') }}</p>
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.alarms.modal.severityLabel') }}</label>
              <CustomSelect
                v-model="alarmSeverity"
                :options="ALARM_SEVERITY_OPTIONS"
                :aria-label="t('siteAdmin.webviewManage.alarms.modal.severityAria')"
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
            <p v-if="showAlarmErr('mappingId')" class="mt-1 text-[11px] text-rose-400">{{ showAlarmErr('mappingId') }}</p>
            <i18n-t
              v-if="alarmBoundMapping"
              keypath="siteAdmin.webviewManage.alarms.modal.evaluatedInUnits"
              tag="p"
              class="mt-1.5 text-[11px] text-slate-400"
            >
              <template #unit>
                <span class="font-mono text-slate-200">{{ alarmBoundMapping.protocolAttributes?.unit || t('siteAdmin.widgetEditor.none') }}</span>
              </template>
              <template #precision>
                <span class="font-mono text-slate-200">{{ alarmBoundMapping.protocolAttributes?.precision ?? 0 }}</span>
              </template>
            </i18n-t>
          </div>

          <div class="grid gap-3 sm:grid-cols-3">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.alarms.modal.conditionLabel') }}</label>
              <CustomSelect
                v-model="alarmCondition"
                :options="ALARM_CONDITION_OPTIONS"
                :aria-label="t('siteAdmin.webviewManage.alarms.modal.conditionAria')"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">
                {{ t('siteAdmin.webviewManage.alarms.modal.thresholdLabel') }}{{ alarmBoundMapping?.protocolAttributes?.unit ? ` (${alarmBoundMapping.protocolAttributes.unit})` : '' }}
              </label>
              <NumericTextInput
                v-model="alarmThreshold"
                allow-decimal
                allow-negative
                required
                placeholder="80.0"
                input-class="bg-slate-950"
                :external-error="showAlarmErr('threshold')"
                @blur="alarmTouched.threshold = true"
              />
            </div>
            <div v-if="alarmNeedsDeadband">
              <label class="mb-1 block text-xs text-slate-400">
                {{ t('siteAdmin.webviewManage.alarms.modal.deadbandLabel') }}{{ alarmBoundMapping?.protocolAttributes?.unit ? ` (${alarmBoundMapping.protocolAttributes.unit})` : '' }}
              </label>
              <NumericTextInput
                v-model="alarmDeadband"
                allow-decimal
                :min="0"
                placeholder="0"
                input-class="bg-slate-950"
                :external-error="showAlarmErr('deadband')"
                @blur="alarmTouched.deadband = true"
              />
            </div>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.alarms.modal.holdTimeLabel') }}</label>
              <NumericTextInput
                v-model="alarmHoldSec"
                :min="0"
                :max="86400"
                placeholder="0"
                input-class="bg-slate-950"
                :external-error="showAlarmErr('holdSec')"
                @blur="alarmTouched.holdSec = true"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.alarms.modal.pollIntervalLabel') }}</label>
              <NumericTextInput
                v-model="alarmPollSec"
                :min="1"
                :max="3600"
                required
                placeholder="10"
                input-class="bg-slate-950"
                :external-error="showAlarmErr('pollSec')"
                @blur="alarmTouched.pollSec = true"
              />
            </div>
          </div>

          <!-- Free-list Email Recipients -->
          <div class="space-y-2.5 rounded-xl border border-slate-800 bg-slate-950/60 p-4">
            <div class="flex items-center justify-between">
              <label class="text-xs font-medium text-slate-200">{{ t('siteAdmin.webviewManage.alarms.modal.emailRecipientsLabel') }}</label>
              <span class="text-[11px] text-slate-500">{{ alarmEmails.length }} / 50</span>
            </div>

            <div class="flex gap-2">
              <input
                v-model="alarmEmailDraft"
                type="text"
                :placeholder="t('siteAdmin.webviewManage.alarms.modal.emailInputPlaceholder')"
                class="flex-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-xs text-white placeholder-slate-500"
                @keydown.enter.prevent="addAlarmEmailsFromDraft"
              />
              <button
                type="button"
                class="rounded-lg border border-slate-700 bg-slate-800 px-3 py-2 text-xs font-medium text-slate-200 hover:bg-slate-700"
                @click="addAlarmEmailsFromDraft"
              >
                {{ t('siteAdmin.webviewManage.alarms.modal.addEmailButton') }}
              </button>
            </div>

            <p v-if="alarmEmailErr" class="text-[11px] text-rose-300">{{ alarmEmailErr }}</p>

            <div v-if="alarmEmails.length > 0" class="flex flex-wrap gap-1.5 pt-1">
              <span
                v-for="email in alarmEmails"
                :key="email"
                class="inline-flex items-center gap-1 rounded-full border border-sky-500/30 bg-sky-500/15 px-2.5 py-0.5 text-[11px] text-sky-200"
              >
                {{ email }}
                <button
                  type="button"
                  class="text-sky-300 hover:text-white"
                  :title="t('siteAdmin.webviewManage.alarms.modal.removeEmailTitle', { email })"
                  @click="removeAlarmEmail(email)"
                >
                  <X class="h-3 w-3" />
                </button>
              </span>
            </div>
            <p v-else class="text-[11px] text-slate-500">
              {{ t('siteAdmin.webviewManage.alarms.modal.noEmailRecipients') }}
            </p>

            <div v-if="members.length > 0" class="border-t border-slate-800 pt-2">
              <p class="mb-1.5 text-[10px] uppercase tracking-wider text-slate-500">
                {{ t('siteAdmin.webviewManage.alarms.modal.quickAddMember') }}
              </p>
              <div class="flex flex-wrap gap-1.5">
                <button
                  v-for="m in members"
                  :key="m.userId"
                  type="button"
                  :disabled="alarmEmails.includes(m.email.toLowerCase())"
                  class="rounded-md border border-slate-700 bg-slate-900 px-2 py-0.5 text-[11px] text-slate-300 hover:bg-slate-800 disabled:opacity-40"
                  @click="addMemberEmailQuick(m.email)"
                >
                  + {{ m.email }}
                </button>
              </div>
            </div>

            <label class="inline-flex items-center gap-2 pt-1 text-xs text-slate-300">
              <input v-model="alarmNotifyOnClear" type="checkbox" />
              {{ t('siteAdmin.webviewManage.alarms.modal.notifyOnClear') }}
            </label>
          </div>

          <label v-if="editingAlarmId" class="inline-flex items-center gap-2 text-xs text-slate-300">
            <input v-model="alarmActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.alarms.modal.ruleActive') }}
          </label>

          <div class="flex justify-end gap-2 pt-2">
            <button
              type="button"
              class="rounded-lg border border-slate-700 px-3.5 py-2 text-xs text-slate-300 hover:bg-slate-800"
              @click="alarmModalOpen = false"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="submit"
              class="rounded-lg bg-amber-500 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-amber-400"
            >
              {{ editingAlarmId ? t('siteAdmin.webviewManage.saveChanges') : t('siteAdmin.webviewManage.alarms.addButton') }}
            </button>
          </div>
        </form>
      </div>
    </Teleport>

    <!-- Sub-Site Import from Parent Modal -->
    <SubSiteImportModal
      :open="importModalOpen"
      :site-id="siteId"
      :entity-type="importModalEntity"
      @close="importModalOpen = false"
      @imported="loadAll"
    />

    <!-- Custom Delete Confirmation Modal -->
    <DeleteConfirmModal
      :open="deleteModal.open"
      :title="deleteModal.title"
      :item-name="deleteModal.itemName"
      :description="deleteModal.description"
      @close="deleteModal.open = false"
      @confirm="runDeleteConfirm"
    />
  </div>
</template>
