<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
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
  Sliders,
  SlidersHorizontal,
  Star,
  Trash2,
  X,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type {
  AlarmCondition,
  AlarmRule,
  AlarmSeverity,
  DeviceProtocol,
  HistoryEntry,
  ModbusAccessMode,
  ModbusDataType,
  ModbusFunctionCode,
  ModbusWordOrder,
  RegisterMapping,
  TelemetrySample,
  TileSize,
  WebviewDashboard,
  WebviewDevice,
  WebviewWidget,
} from '../../types/webview'
import { formatBytes, subnetPlaceholderIp } from '../../utils/format'
import { clampPrecision } from '../../utils/precision'
import {
  firstError,
  validateIntegerRange,
  validateIpAddress,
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
const router = useRouter()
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

type TabKey = 'devices' | 'mappings' | 'dashboards' | 'history' | 'alarms'
const VALID_TABS: TabKey[] = ['devices', 'mappings', 'dashboards', 'history', 'alarms']

function resolveRouteTab(): TabKey {
  const q = typeof route.query.tab === 'string' ? route.query.tab : ''
  return (VALID_TABS as string[]).includes(q) ? (q as TabKey) : 'devices'
}

const activeTab = ref<TabKey>(resolveRouteTab())
const initialLoading = ref(true)

const deviceModalRef = ref<HTMLElement | null>(null)
const regModalRef = ref<HTMLElement | null>(null)
const histModalRef = ref<HTMLElement | null>(null)

function selectTab(tab: TabKey) {
  activeTab.value = tab
  if (route.query.tab !== tab) {
    void router.replace({ query: { ...route.query, tab } })
  }
}

const devices = ref<WebviewDevice[]>([])
const mappings = ref<RegisterMapping[]>([])
const dashboards = ref<WebviewDashboard[]>([])
const historyEntries = ref<HistoryEntry[]>([])
const alarmRules = ref<AlarmRule[]>([])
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
const availableHistoryMappings = computed(() => {
  const used = new Set(historyEntries.value.map((e) => e.registerMappingId))
  return mappings.value.filter((m) => !used.has(m.id))
})

// Pagination for list/table tabs (25, 50, 100)
const devicesPag = usePagination(devices)
const mappingsPag = usePagination(mappings)
const historyPag = usePagination(historyEntries)
const alarmsPag = usePagination(alarmRules)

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

function registerMetaLabel(m: RegisterMapping): string {
  const dev = m.deviceId ? deviceMap.value[m.deviceId] : undefined
  const a = m.protocolAttributes
  const devPart = dev ? `${dev.name} (${dev.protocol})` : t('siteAdmin.webviewManage.devices.fallbackLabel')
  return `${devPart} | unit ${a?.slaveAddress ?? 1} ${a?.functionCode ?? ''}@${a?.registerAddress ?? 0}`
}

async function loadAll() {
  try {
    const [dRes, mRes, dbRes, hRes, aRes] = await Promise.all([
      apiRequest<{ devices: WebviewDevice[] }>(`/api/v1/webview/sites/${siteId.value}/operator/devices`),
      apiRequest<{ mappings: RegisterMapping[] }>(`/api/v1/webview/sites/${siteId.value}/operator/mappings`),
      apiRequest<{ dashboards: WebviewDashboard[] }>(`/api/v1/webview/sites/${siteId.value}/operator/dashboards`),
      apiRequest<{ entries: HistoryEntry[] }>(`/api/v1/webview/sites/${siteId.value}/operator/history-entries`),
      apiRequest<{ rules: AlarmRule[] }>(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`),
    ])
    devices.value = dRes.devices || []
    mappings.value = mRes.mappings || []
    dashboards.value = dbRes.dashboards || []
    historyEntries.value = hRes.entries || []
    alarmRules.value = aRes.rules || []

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
  } finally {
    initialLoading.value = false
  }
}

function activeInlineModalEl(): HTMLElement | null {
  if (histModalOpen.value) return histModalRef.value
  if (regModalOpen.value) return regModalRef.value
  if (deviceModalOpen.value) return deviceModalRef.value
  return null
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (histModalOpen.value) histModalOpen.value = false
    else if (widgetModalOpen.value) widgetModalOpen.value = false
    else if (dashModalOpen.value) dashModalOpen.value = false
    else if (regModalOpen.value) regModalOpen.value = false
    else if (deviceModalOpen.value) deviceModalOpen.value = false
    return
  }
  if (e.key === 'Tab') {
    const modal = activeInlineModalEl()
    if (!modal) return
    const focusables = Array.from(
      modal.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    ).filter((el) => el.offsetParent !== null)
    if (focusables.length === 0) return
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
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

// Alarm rule actions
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

    <!-- Tabs (horizontally scrollable strip with fade on mobile, wrapped on sm+) -->
    <div class="relative border-b border-slate-800">
      <div
        role="tablist"
        class="no-scrollbar -mx-4 flex items-center gap-1.5 overflow-x-auto px-4 pb-3 pr-8 sm:mx-0 sm:flex-wrap sm:gap-2 sm:px-0 sm:pr-0"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'devices'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'devices' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('devices')"
        >
          <Cpu class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.devices', { count: devices.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'mappings'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'mappings' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('mappings')"
        >
          <Sliders class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.mappings', { count: mappings.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'dashboards'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'dashboards' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('dashboards')"
        >
          <LayoutGrid class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.dashboards', { count: dashboards.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'history'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'history' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('history')"
        >
          <Database class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.history', { count: historyEntries.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'alarms'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'alarms' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('alarms')"
        >
          <Bell class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.alarms', { count: alarmRules.length }) }}
        </button>
      </div>
      <div
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 -right-4 bottom-3 w-8 bg-gradient-to-l from-slate-950 to-transparent sm:hidden"
      />
    </div>

    <!-- Initial Loading Skeleton -->
    <div
      v-if="initialLoading"
      aria-busy="true"
      :aria-label="t('siteAdmin.webviewManage.loadingAria')"
      class="space-y-4"
    >
      <div class="flex items-center justify-between gap-3">
        <div class="space-y-2">
          <div class="h-4 w-36 animate-pulse rounded bg-slate-800" />
          <div class="h-3 w-64 max-w-full animate-pulse rounded bg-slate-800/70" />
        </div>
        <div class="h-9 w-28 animate-pulse rounded-lg bg-slate-800" />
      </div>
      <div class="divide-y divide-slate-800/70 overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <div v-for="idx in 4" :key="idx" class="flex animate-pulse items-center justify-between gap-4 p-4">
          <div class="min-w-0 flex-1 space-y-2">
            <div class="h-4 w-40 rounded bg-slate-800" />
            <div class="h-3 w-56 max-w-full rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-20 shrink-0 rounded bg-slate-800" />
        </div>
      </div>
    </div>

    <!-- TAB 1: DEVICES -->
    <div v-else-if="activeTab === 'devices'" class="space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0">
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.devices.title') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.devices.subtitle') }}
          </p>
        </div>
        <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
          <button
            v-if="isSubSite"
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
            @click="openImportModal('devices')"
          >
            <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
          </button>
          <button
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
            @click="openCreateDevice"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.devices.addButton') }}
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile / Tablet Cards (< lg) -->
        <div class="divide-y divide-slate-800/70 lg:hidden">
          <div v-for="d in devicesPag.paginatedItems.value" :key="d.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="truncate text-sm font-semibold text-white" :title="d.name">{{ d.name }}</p>
                <p class="mt-0.5 truncate font-mono text-slate-300" :title="`${d.host}:${d.port}`">{{ d.host }}:{{ d.port }}</p>
              </div>
              <StatusBadge :status="d.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
            </div>
            <p class="font-mono text-[11px] text-slate-400">{{ d.protocol }}</p>
            <div class="flex items-center gap-2 pt-0.5">
              <button
                type="button"
                class="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-9 sm:flex-initial"
                @click="openEditDevice(d)"
              >
                <Edit3 class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
              </button>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.devices.deleteAria')"
                class="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 sm:h-9 sm:w-9"
                @click="confirmDeleteDevice(d)"
              >
                <Trash2 class="h-4 w-4 sm:h-3.5 sm:w-3.5" />
              </button>
            </div>
          </div>
          <div v-if="devices.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.devices.empty') }}
          </div>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.name') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.endpoint') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.protocol') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.devices.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.devices.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="d in devicesPag.paginatedItems.value" :key="d.id" class="hover:bg-slate-800/30">
                <td class="max-w-[240px] px-4 py-3 font-medium text-white">
                  <span class="block truncate" :title="d.name">{{ d.name }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">{{ d.host }}:{{ d.port }}</td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-400">{{ d.protocol }}</td>
                <td class="whitespace-nowrap px-4 py-3"><StatusBadge :status="d.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" /></td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                      @click="openEditDevice(d)"
                    >
                      <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.devices.deleteAria')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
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
    <div v-else-if="activeTab === 'mappings'" class="space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-2">
            <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.registers.title') }}</h2>
            <span
              v-if="!isSubSite && siteLimits?.maxRegisters !== undefined"
              class="inline-flex rounded-md border px-2 py-0.5 font-mono text-[11px] tabular-nums"
              :class="
                mappings.length >= siteLimits.maxRegisters
                  ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                  : 'border-slate-700 bg-slate-900/70 text-slate-300'
              "
            >
              {{ t('siteAdmin.webviewManage.registers.limitBadge', { used: mappings.length, max: siteLimits.maxRegisters }) }}
            </span>
          </div>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.registers.subtitle') }}
          </p>
        </div>
        <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
          <button
            v-if="isSubSite"
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
            @click="openImportModal('mappings')"
          >
            <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
          </button>
          <button
            type="button"
            :disabled="devices.length === 0 || (!isSubSite && siteLimits?.maxRegisters !== undefined && mappings.length >= siteLimits.maxRegisters)"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
            @click="openCreateRegister"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.registers.addButton') }}
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile / Tablet Cards (< xl, flattened without nested bordered card) -->
        <div class="divide-y divide-slate-800/70 xl:hidden">
          <div v-for="m in mappingsPag.paginatedItems.value" :key="m.id" class="p-4 text-xs">
            <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between md:gap-4">
              <div class="min-w-0 flex-1 space-y-2">
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0">
                    <p class="truncate text-sm font-semibold text-white" :title="m.name">{{ m.name }}</p>
                    <p class="truncate text-[11px] text-slate-400">{{ (m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-' }}</p>
                  </div>
                  <span class="shrink-0 rounded bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-300">
                    {{ m.protocolAttributes?.accessMode === 'READ_WRITE' ? 'R/W' : 'R' }}
                  </span>
                </div>

                <div class="space-y-1 border-t border-slate-800/60 pt-2 font-mono text-[11px] text-slate-300">
                  <p class="break-words">
                    unit {{ m.protocolAttributes?.slaveAddress ?? 1 }} |
                    {{ m.protocolAttributes?.functionCode }} @ {{ m.protocolAttributes?.registerAddress }}
                    [{{ m.protocolAttributes?.dataType }}/{{ m.protocolAttributes?.wordOrder || 'BIG' }}]
                    <span
                      v-if="m.protocolAttributes?.unit || m.protocolAttributes?.precision !== undefined"
                      class="ml-1.5 rounded bg-slate-800 px-1.5 py-0.5 text-[10px] text-sky-300"
                    >
                      {{ m.protocolAttributes?.unit || '' }}{{ m.protocolAttributes?.unit && m.protocolAttributes?.precision !== undefined ? ' ' : '' }}{{ m.protocolAttributes?.precision !== undefined ? `10^${-m.protocolAttributes.precision}` : '' }}
                    </span>
                  </p>
                  <p v-if="testResults[m.id]">
                    <span v-if="testResults[m.id]?.quality === 'GOOD'" class="text-emerald-300">
                      {{ t('siteAdmin.webviewManage.registers.testPrefix', { value: testResults[m.id].value }) }}
                    </span>
                    <span v-else class="break-words text-rose-300">
                      {{ t('siteAdmin.webviewManage.registers.badPrefix', { error: testResults[m.id].error || '' }) }}
                    </span>
                  </p>
                </div>
              </div>

              <div class="flex shrink-0 items-center gap-2">
                <button
                  type="button"
                  :disabled="testingId === m.id"
                  class="inline-flex h-10 flex-1 items-center justify-center gap-1 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25 disabled:opacity-40 md:h-8 md:flex-initial"
                  @click="testRead(m)"
                >
                  <Play class="h-3 w-3" aria-hidden="true" />
                  {{ testingId === m.id ? t('siteAdmin.webviewManage.registers.reading') : t('siteAdmin.webviewManage.registers.test') }}
                </button>
                <button
                  type="button"
                  class="inline-flex h-10 flex-1 items-center justify-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 md:h-8 md:flex-initial"
                  @click="openEditRegister(m)"
                >
                  <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                </button>
                <button
                  type="button"
                  :aria-label="t('siteAdmin.webviewManage.registers.deleteAria')"
                  class="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 md:h-8 md:w-8"
                  @click="confirmDeleteRegister(m)"
                >
                  <Trash2 class="h-4 w-4 md:h-3.5 md:w-3.5" />
                </button>
              </div>
            </div>
          </div>
          <div v-if="mappings.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.registers.empty') }}
          </div>
        </div>

        <!-- Desktop Table (xl+) -->
        <div class="hidden overflow-x-auto xl:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.name') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.device') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.protocolAttributes') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.access') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.registers.table.liveTest') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.registers.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="m in mappingsPag.paginatedItems.value" :key="m.id" class="hover:bg-slate-800/30">
                <td class="max-w-[220px] px-3.5 py-3 font-medium text-white">
                  <span class="block truncate" :title="m.name">{{ m.name }}</span>
                </td>
                <td class="max-w-[160px] px-3.5 py-3 text-slate-300">
                  <span class="block truncate" :title="(m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-'">
                    {{ (m.deviceId && deviceMap[m.deviceId]?.name) || m.deviceId || '-' }}
                  </span>
                </td>
                <td class="px-3.5 py-3 font-mono text-slate-300">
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
                <td class="whitespace-nowrap px-3.5 py-3 font-mono text-slate-400">
                  {{ m.protocolAttributes?.accessMode === 'READ_WRITE' ? 'R/W' : 'R' }}
                </td>
                <td class="max-w-[200px] px-3.5 py-3 font-mono">
                  <span v-if="testResults[m.id]?.quality === 'GOOD'" class="block truncate text-emerald-300" :title="String(testResults[m.id].value)">
                    {{ testResults[m.id].value }}
                  </span>
                  <span v-else-if="testResults[m.id]" class="block truncate text-rose-300" :title="testResults[m.id].error">
                    {{ t('siteAdmin.webviewManage.registers.badPrefix', { error: testResults[m.id].error || '' }) }}
                  </span>
                  <span v-else class="text-slate-600">-</span>
                </td>
                <td class="whitespace-nowrap px-3.5 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      :disabled="testingId === m.id"
                      class="inline-flex h-7 items-center gap-1 rounded border border-sky-500/40 bg-sky-500/15 px-2.5 text-[11px] text-sky-200 transition hover:bg-sky-500/25 disabled:opacity-40"
                      @click="testRead(m)"
                    >
                      <Play class="h-3 w-3" aria-hidden="true" />
                      {{ testingId === m.id ? t('siteAdmin.webviewManage.registers.reading') : t('siteAdmin.webviewManage.registers.test') }}
                    </button>
                    <button
                      type="button"
                      class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                      @click="openEditRegister(m)"
                    >
                      <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.registers.deleteAria')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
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
    <div v-else-if="activeTab === 'dashboards'" class="space-y-4">
      <!-- Dashboard Selector Bar (Full-width strip, drag-to-reorder pages) -->
      <div class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-800 bg-slate-900/60 p-3">
        <div class="relative min-w-0 flex-1">
          <div
            class="no-scrollbar flex items-center gap-1.5 overflow-x-auto pr-5"
            :class="draggedDashId ? 'select-none' : ''"
          >
            <button
              v-for="d in orderedDashboards"
              :key="d.id"
              type="button"
              draggable="true"
              :title="`${d.name} - ${t('siteAdmin.webviewManage.dashboards.dragTitle')}`"
              class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition sm:h-9"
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
              <GripVertical class="h-3.5 w-3.5 shrink-0 opacity-45" aria-hidden="true" />
              <Star v-if="d.isDefault" class="h-3 w-3 shrink-0 text-amber-400" :title="t('siteAdmin.webviewManage.dashboards.defaultTooltip')" />
              <LayoutGrid v-else class="h-3.5 w-3.5 shrink-0 opacity-70" aria-hidden="true" />
              <span class="max-w-[160px] truncate sm:max-w-[220px]">{{ d.name }}</span>
              <span class="rounded bg-slate-900/80 px-1.5 py-0.5 font-mono text-[10px] text-slate-400">
                {{ d.widgets.length }}
              </span>
            </button>

            <p v-if="dashboards.length === 0" class="px-2 text-xs text-slate-500">
              {{ t('siteAdmin.webviewManage.dashboards.emptyStrip') }}
            </p>
          </div>
          <div
            aria-hidden="true"
            class="pointer-events-none absolute inset-y-0 right-0 w-6 bg-gradient-to-l from-slate-900 to-transparent"
          />
        </div>

        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-amber-500/45 bg-amber-500/15 px-3 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
          @click="openCreateDashboard"
        >
          <Plus class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.newButton') }}
        </button>
      </div>

      <!-- Empty Dashboards State -->
      <div
        v-if="!selectedDash"
        role="status"
        class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
      >
        <LayoutGrid class="h-9 w-9 text-slate-600" aria-hidden="true" />
        <p class="mt-3 text-sm font-medium text-slate-200">{{ t('siteAdmin.webviewManage.dashboards.emptyTitle') }}</p>
        <p class="mt-1 max-w-md text-xs text-slate-400">
          {{ t('siteAdmin.webviewManage.dashboards.emptyDesc') }}
        </p>
        <button
          type="button"
          class="mt-4 inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          @click="openCreateDashboard"
        >
          <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.newButton') }}
        </button>
      </div>

      <!-- Selected Dashboard WYSIWYG Studio (100% Full Horizontal Width) -->
      <div v-else class="space-y-4">
        <!-- Studio Header -->
        <div class="flex flex-wrap items-center justify-between gap-2.5 rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 sm:p-4">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <h2 class="truncate text-base font-semibold tracking-tight text-white" :title="selectedDash.name">
              {{ selectedDash.name }}
            </h2>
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
              class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg bg-amber-500 px-3 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
              @click="openCreateWidget"
            >
              <Plus class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.addTileButton') }}
            </button>
            <button
              type="button"
              class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
              @click="openEditDashboard(selectedDash)"
            >
              <SlidersHorizontal class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.settingsButton') }}
            </button>
            <RouterLink
              :to="`/sites/${siteId}/webview/${selectedDash.id}`"
              class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25 sm:h-9"
            >
              <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.dashboards.liveViewButton') }}
            </RouterLink>
            <button
              type="button"
              :title="t('siteAdmin.webviewManage.dashboards.deleteAria')"
              :aria-label="t('siteAdmin.webviewManage.dashboards.deleteAria')"
              class="flex h-10 w-10 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 sm:h-9 sm:w-9"
              @click="confirmDeleteDashboard(selectedDash)"
            >
              <Trash2 class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <!-- Live End-Result Tile Canvas (Exact same grid & tiles as WebView) -->
        <DashboardTileGrid
          :widgets="selectedDash.widgets"
          :site-id="siteId"
          :layout="selectedDash.layout"
          :mappings-by-id="mappingMap"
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
    <div v-else-if="activeTab === 'history'" class="space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0">
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.history.title') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.history.subtitle') }}
          </p>
        </div>
        <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
          <button
            v-if="isSubSite"
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
            @click="openImportModal('history')"
          >
            <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
          </button>
          <button
            type="button"
            :disabled="availableHistoryMappings.length === 0"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
            @click="openCreateHistoryEntry"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.history.addKeyButton') }}
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile / Tablet Cards (< lg) -->
        <div class="divide-y divide-slate-800/70 lg:hidden">
          <div v-for="he in historyPag.paginatedItems.value" :key="he.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <p class="truncate text-sm font-semibold text-white">
                  {{ mappingMap[he.registerMappingId]?.name || he.registerMappingId }}
                </p>
                <p v-if="mappingMap[he.registerMappingId]" class="mt-0.5 break-words font-mono text-[11px] text-slate-400">
                  {{ registerMetaLabel(mappingMap[he.registerMappingId]) }}
                </p>
              </div>
              <StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
            </div>
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-slate-400">
              <span>{{ t('siteAdmin.webviewManage.history.pollPrefix', { value: formatPollInterval(he.pollIntervalSeconds) }) }}</span>
              <span aria-hidden="true">|</span>
              <span>{{ t('siteAdmin.webviewManage.history.keepPrefix', { value: formatRetention(he.retentionDays) }) }}</span>
            </div>
            <div class="flex items-center gap-2 pt-0.5">
              <button
                type="button"
                class="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-9 sm:flex-initial"
                @click="openEditHistoryEntry(he)"
              >
                <Edit3 class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
              </button>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.history.removeAria')"
                class="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 sm:h-9 sm:w-9"
                @click="confirmDeleteHistoryEntry(he)"
              >
                <Trash2 class="h-4 w-4 sm:h-3.5 sm:w-3.5" />
              </button>
            </div>
          </div>
          <div v-if="historyEntries.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.history.empty') }}
          </div>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.registerKey') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.pollInterval') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.retention') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.history.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="he in historyPag.paginatedItems.value" :key="he.id" class="hover:bg-slate-800/30">
                <td class="max-w-[360px] px-4 py-3">
                  <p class="truncate font-medium text-white" :title="mappingMap[he.registerMappingId]?.name || he.registerMappingId">
                    {{ mappingMap[he.registerMappingId]?.name || he.registerMappingId }}
                  </p>
                  <p
                    v-if="mappingMap[he.registerMappingId]"
                    class="truncate font-mono text-[11px] text-slate-400"
                    :title="registerMetaLabel(mappingMap[he.registerMappingId])"
                  >
                    {{ registerMetaLabel(mappingMap[he.registerMappingId]) }}
                  </p>
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                  {{ formatPollInterval(he.pollIntervalSeconds) }}
                </td>
                <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                  {{ formatRetention(he.retentionDays) }}
                </td>
                <td class="whitespace-nowrap px-4 py-3">
                  <StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <button
                      type="button"
                      class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                      @click="openEditHistoryEntry(he)"
                    >
                      <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </button>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.history.removeAria')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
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
    <div v-else-if="activeTab === 'alarms'" class="space-y-4">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div class="min-w-0">
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.alarms.title') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('siteAdmin.webviewManage.alarms.subtitle') }}
          </p>
        </div>
        <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
          <button
            v-if="isSubSite"
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
            @click="openImportModal('alarms')"
          >
            <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
          </button>
          <RouterLink
            v-if="mappings.length > 0"
            :to="`/sites/${siteId}/manage/webview/alarms/new`"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.alarms.addButton') }}
          </RouterLink>
          <button
            v-else
            type="button"
            disabled
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 opacity-40 sm:h-9"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.alarms.addButton') }}
          </button>
        </div>
      </div>

      <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <!-- Mobile / Tablet Cards (< xl) -->
        <div class="divide-y divide-slate-800/70 xl:hidden">
          <div v-for="r in alarmsPag.paginatedItems.value" :key="r.id" class="p-4 text-xs">
            <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between md:gap-4">
              <div class="min-w-0 flex-1 space-y-2">
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0">
                    <p class="truncate text-sm font-semibold text-white" :title="r.name">{{ r.name }}</p>
                    <p class="truncate text-[11px] text-slate-400">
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

                <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-slate-400">
                  <span class="font-mono">
                    {{ t('siteAdmin.webviewManage.alarms.holdPollMobile', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}
                  </span>
                  <span v-if="r.notifyEmails.length > 0" class="inline-flex items-center gap-1 text-sky-300">
                    <Mail class="h-3.5 w-3.5" aria-hidden="true" /> {{ r.notifyEmails.length }}
                  </span>
                </div>
              </div>

              <div class="flex shrink-0 items-center gap-2">
                <RouterLink
                  :to="`/sites/${siteId}/manage/webview/alarms/${r.id}`"
                  class="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 md:h-8 md:flex-initial"
                >
                  <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                </RouterLink>
                <button
                  type="button"
                  :aria-label="t('siteAdmin.webviewManage.alarms.deleteAria')"
                  class="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 md:h-8 md:w-8"
                  @click="confirmDeleteAlarmRule(r)"
                >
                  <Trash2 class="h-4 w-4 md:h-3.5 md:w-3.5" />
                </button>
              </div>
            </div>
          </div>
          <div v-if="alarmRules.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('siteAdmin.webviewManage.alarms.empty') }}
          </div>
        </div>

        <!-- Desktop Table (xl+) -->
        <div class="hidden overflow-x-auto xl:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.rule') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.register') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.condition') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.holdPoll') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.severity') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.state') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.notify') }}</th>
                <th class="whitespace-nowrap px-3.5 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.alarms.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="r in alarmsPag.paginatedItems.value" :key="r.id" class="hover:bg-slate-800/30">
                <td class="max-w-[200px] px-3.5 py-3 font-medium text-white">
                  <span class="block truncate" :title="r.name">{{ r.name }}</span>
                </td>
                <td class="max-w-[200px] px-3.5 py-3 text-slate-300">
                  <p class="truncate" :title="r.registerName || r.registerMappingId">{{ r.registerName || r.registerMappingId }}</p>
                  <p v-if="r.deviceName" class="truncate text-[11px] text-slate-500" :title="r.deviceName">{{ r.deviceName }}</p>
                </td>
                <td class="whitespace-nowrap px-3.5 py-3 font-mono text-slate-200">
                  <span>{{ alarmConditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}</span>
                  <span v-if="r.clearDeadband > 0" class="block text-[10px] text-slate-400">
                    {{
                      t('siteAdmin.webviewManage.alarms.deadbandLabel', {
                        value: `${r.clearDeadband}${r.unit ? ` ${r.unit}` : ''}`,
                      })
                    }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-3.5 py-3 font-mono text-slate-300">
                  {{ t('siteAdmin.webviewManage.alarms.holdPollDesktop', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}
                </td>
                <td class="whitespace-nowrap px-3.5 py-3">
                  <span
                    class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                    :class="alarmSeverityBadgeClass(r.severity)"
                  >
                    {{ alarmSeverityLabel(r.severity) }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-3.5 py-3">
                  <span
                    class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                    :class="alarmRuntimeBadgeClass(r)"
                  >
                    {{ alarmRuntimeLabel(r) }}
                  </span>
                </td>
                <td class="whitespace-nowrap px-3.5 py-3 text-slate-300">
                  <span
                    v-if="r.notifyEmails.length > 0"
                    class="inline-flex items-center gap-1 text-[11px]"
                    :title="r.notifyEmails.join(', ')"
                  >
                    <Mail class="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
                    {{ r.notifyEmails.length }}
                  </span>
                  <span v-else class="text-slate-500">-</span>
                </td>
                <td class="whitespace-nowrap px-3.5 py-3 text-right">
                  <div class="inline-flex items-center justify-end gap-1.5">
                    <RouterLink
                      :to="`/sites/${siteId}/manage/webview/alarms/${r.id}`"
                      class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                    >
                      <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                    </RouterLink>
                    <button
                      type="button"
                      :aria-label="t('siteAdmin.webviewManage.alarms.deleteAria')"
                      class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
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

    <!-- MODAL: CREATE / EDIT DEVICE -->
    <Teleport to="body">
      <div
        v-if="deviceModalOpen"
        role="dialog"
        aria-modal="true"
        aria-labelledby="device-modal-title"
        class="safe-top safe-bottom fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="deviceModalOpen = false"
      >
        <form
          ref="deviceModalRef"
          novalidate
          class="flex max-h-[90dvh] w-full max-w-md flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          @submit.prevent="saveDevice"
        >
          <div class="flex shrink-0 items-center justify-between border-b border-slate-800 px-5 py-4">
            <h3 id="device-modal-title" class="text-sm font-semibold text-white">
              {{ editingDeviceId ? t('siteAdmin.webviewManage.devices.modal.editTitle') : t('siteAdmin.webviewManage.devices.modal.addTitle') }}
            </h3>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="-mr-1 flex h-10 w-10 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
              @click="deviceModalOpen = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
            <div>
              <label for="device-name-input" class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.nameLabel') }}</label>
              <input
                id="device-name-input"
                v-model="devName"
                placeholder="PLC-1"
                class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white sm:h-9"
                :class="showDevErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
                @blur="devTouched.name = true"
              />
              <p v-if="showDevErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showDevErr('name') }}</p>
            </div>
            <div class="grid items-end gap-3 sm:grid-cols-3">
              <div class="sm:col-span-2">
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.ipLabel') }}</label>
                <HostIpInput
                  v-model="devHost"
                  :site-id="siteId"
                  :placeholder="deviceHostPlaceholder"
                  :invalid="!!showDevErr('host')"
                  @blur="devTouched.host = true"
                />
                <p v-if="showDevErr('host')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showDevErr('host') }}</p>
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.devices.modal.portLabel') }}</label>
                <NumericTextInput
                  v-model="devPort"
                  :min="1"
                  :max="65535"
                  required
                  placeholder="502"
                  input-class="h-10 sm:h-9"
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
                trigger-class="min-h-[40px] sm:min-h-[36px]"
              />
            </div>
            <label v-if="editingDeviceId" class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
              <input v-model="devActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
            </label>
          </div>
          <div class="flex shrink-0 justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
            <button
              type="button"
              class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 sm:h-9"
              @click="deviceModalOpen = false"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="submit"
              class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
            >
              {{ t('siteAdmin.webviewManage.devices.modal.saveButton') }}
            </button>
          </div>
        </form>
      </div>
    </Teleport>

    <!-- MODAL: CREATE / EDIT REGISTER (Dynamic Protocol Attributes) -->
    <Teleport to="body">
      <div
        v-if="regModalOpen"
        role="dialog"
        aria-modal="true"
        aria-labelledby="register-modal-title"
        class="safe-top safe-bottom fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="regModalOpen = false"
      >
        <form
          ref="regModalRef"
          novalidate
          class="flex max-h-[90dvh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          @submit.prevent="saveRegister"
        >
          <div class="flex shrink-0 items-center justify-between border-b border-slate-800 px-5 py-4">
            <h3 id="register-modal-title" class="text-sm font-semibold text-white">
              {{ editingRegId ? t('siteAdmin.webviewManage.registers.modal.editTitle') : t('siteAdmin.webviewManage.registers.modal.addTitle') }}
            </h3>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="-mr-1 flex h-10 w-10 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
              @click="regModalOpen = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
            <div class="grid items-end gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.deviceLabel') }}</label>
                <CustomSelect
                  v-model="regDeviceId"
                  :options="deviceSelectOptions"
                  :invalid="Boolean(showRegErr('deviceId'))"
                  :aria-label="t('siteAdmin.webviewManage.registers.modal.deviceAria')"
                  trigger-class="min-h-[40px] sm:min-h-[36px]"
                />
                <p v-if="showRegErr('deviceId')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('deviceId') }}</p>
              </div>
              <div>
                <label for="register-name-input" class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.nameLabel') }}</label>
                <input
                  id="register-name-input"
                  v-model="regName"
                  :placeholder="t('siteAdmin.webviewManage.registers.modal.namePlaceholder')"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-xs text-white sm:h-9"
                  :class="showRegErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-500'"
                  @blur="regTouched.name = true"
                />
                <p v-if="showRegErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('name') }}</p>
              </div>
            </div>

            <!-- Dynamic Protocol Section: MODBUS_TCP -->
            <div v-if="!selectedRegDevice || selectedRegDevice.protocol === 'MODBUS_TCP'" class="space-y-3 rounded-xl border border-slate-800 bg-slate-950/60 p-4">
              <p class="text-[11px] font-semibold uppercase tracking-wider text-amber-300">
                {{ t('siteAdmin.webviewManage.registers.modal.modbusSectionTitle') }}
              </p>
              <div class="grid items-end gap-3 sm:grid-cols-3">
                <div>
                  <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.slaveAddressLabel') }}</label>
                  <NumericTextInput
                    v-model="regSlave"
                    :min="0"
                    :max="255"
                    required
                    placeholder="1"
                    input-class="h-10 bg-slate-900 sm:h-9"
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
                    trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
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
                    input-class="h-10 bg-slate-900 sm:h-9"
                    :external-error="showRegErr('addr')"
                    @blur="regTouched.addr = true"
                  />
                </div>
              </div>

              <div class="grid items-end gap-3 sm:grid-cols-3">
                <div>
                  <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.dataTypeLabel') }}</label>
                  <CustomSelect
                    v-model="regDataType"
                    :options="DATA_TYPE_OPTIONS"
                    :disabled="regFC === 'READ_COIL' || regFC === 'READ_DISCRETE'"
                    :aria-label="t('siteAdmin.webviewManage.registers.modal.dataTypeAria')"
                    trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
                  />
                </div>
                <div>
                  <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.wordOrderLabel') }}</label>
                  <CustomSelect
                    v-model="regWordOrder"
                    :options="WORD_ORDER_OPTIONS"
                    :aria-label="t('siteAdmin.webviewManage.registers.modal.wordOrderAria')"
                    trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
                  />
                </div>
                <div>
                  <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.accessLabel') }}</label>
                  <CustomSelect
                    v-model="regAccess"
                    :options="ACCESS_OPTIONS"
                    :disabled="regFC === 'READ_DISCRETE' || regFC === 'READ_INPUT'"
                    :aria-label="t('siteAdmin.webviewManage.registers.modal.accessAria')"
                    trigger-class="min-h-[40px] bg-slate-900 sm:min-h-[36px]"
                  />
                </div>
              </div>

              <div class="grid items-end gap-3 border-t border-slate-800 pt-3 sm:grid-cols-2">
                <div>
                  <label for="register-unit-input" class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.unitLabel') }}</label>
                  <input
                    id="register-unit-input"
                    v-model="regUnit"
                    maxlength="32"
                    :placeholder="t('siteAdmin.widgetEditor.unitPlaceholder')"
                    class="h-10 w-full rounded-lg border bg-slate-900 px-3 text-xs text-white sm:h-9"
                    :class="showRegErr('unit') ? 'border-rose-500' : 'border-slate-700 focus:border-amber-500'"
                    @blur="regTouched.unit = true"
                  />
                  <p v-if="showRegErr('unit')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showRegErr('unit') }}</p>
                </div>
                <div>
                  <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.registers.modal.precisionLabel') }}</label>
                  <NumericTextInput
                    v-model="regPrecision"
                    :min="-5"
                    :max="5"
                    allow-negative
                    placeholder="0"
                    input-class="h-10 bg-slate-900 sm:h-9"
                    :external-error="showRegErr('precision')"
                    @blur="regTouched.precision = true"
                  />
                </div>
              </div>
            </div>

            <label v-if="editingRegId" class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
              <input v-model="regActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
            </label>
          </div>

          <div class="flex shrink-0 justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
            <button
              type="button"
              class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 sm:h-9"
              @click="regModalOpen = false"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="submit"
              class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
            >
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
      <div
        v-if="histModalOpen"
        role="dialog"
        aria-modal="true"
        aria-labelledby="history-modal-title"
        class="safe-top safe-bottom fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="histModalOpen = false"
      >
        <form
          ref="histModalRef"
          class="flex max-h-[90dvh] w-full max-w-lg flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          @submit.prevent="saveHistoryEntry"
        >
          <div class="flex shrink-0 items-center justify-between border-b border-slate-800 px-5 py-4">
            <h3 id="history-modal-title" class="text-sm font-semibold text-white">
              {{ editingHistId ? t('siteAdmin.webviewManage.history.modal.editTitle') : t('siteAdmin.webviewManage.history.modal.addTitle') }}
            </h3>
            <button
              type="button"
              :aria-label="t('common.actions.closeModal')"
              class="-mr-1 flex h-10 w-10 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
              @click="histModalOpen = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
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
              <p class="mt-0.5 break-words font-mono text-xs text-slate-200">
                {{ mappingMap[histMappingId] ? registerKeyLabel(mappingMap[histMappingId]) : histMappingId }}
              </p>
            </div>

            <div class="grid items-end gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.pollIntervalLabel') }}</label>
                <CustomSelect
                  v-model="histPollSec"
                  :options="HIST_POLL_OPTIONS"
                  :aria-label="t('siteAdmin.webviewManage.history.modal.pollIntervalAria')"
                  trigger-class="min-h-[40px] sm:min-h-[36px]"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.retentionLabel') }}</label>
                <CustomSelect
                  v-model="histRetentionDays"
                  :options="HIST_RETENTION_OPTIONS"
                  :aria-label="t('siteAdmin.webviewManage.history.modal.retentionAria')"
                  trigger-class="min-h-[40px] sm:min-h-[36px]"
                />
              </div>
            </div>

            <div class="space-y-1.5">
              <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-3.5 py-2.5 text-xs">
                <span class="inline-flex items-center gap-1.5 text-slate-400">
                  <Database class="h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
                  {{ t('siteAdmin.webviewManage.history.modal.estimatedStorage') }}
                </span>
                <span class="shrink-0 font-mono text-sm font-semibold tabular-nums text-white">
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

            <label v-if="editingHistId" class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
              <input v-model="histActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
            </label>
          </div>

          <div class="flex shrink-0 justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
            <button
              type="button"
              class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 sm:h-9"
              @click="histModalOpen = false"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="submit"
              :disabled="!editingHistId && !histMappingId"
              class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
            >
              {{ editingHistId ? t('siteAdmin.webviewManage.saveChanges') : t('siteAdmin.webviewManage.history.addKeyButton') }}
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
