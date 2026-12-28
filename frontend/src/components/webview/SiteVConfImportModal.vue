<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, ArrowLeft, ArrowRight, Check, FileUp, Upload } from 'lucide-vue-next'
import { apiRequest, mayHaveBeenSaved } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type {
  VConfImportResult,
  VConfPreviewDevice,
  VConfPreviewResult,
} from '../../types/webview'
import { subnetPlaceholderIp } from '../../utils/format'
import { validateIpAddress, validatePort } from '../../utils/validation'
import HostIpInput from '../HostIpInput.vue'
import NumericTextInput from '../NumericTextInput.vue'
import WebviewResourcePickerModal from './WebviewResourcePickerModal.vue'
import {
  conditionSymbol,
  formatPollShort,
  registerMeta,
  isBlockedManagementPort,
  isIpInCidrs,
  utf8ByteLength,
  type PickerDataset,
  type PickerSelection,
  type ResourceCategory,
} from './pickerTypes'

const MAX_VCONF_BYTES = 5 * 1024 * 1024
const MAX_NAME_BYTES = 100
const MAX_ALARM_NAME_CHARS = 120

type ImportStage = 'upload' | 'select' | 'configure' | 'summary'
type OverlapAction = 'skip' | 'rename' | 'overwrite'
type ResultOutcome = 'new' | 'overwrite' | 'skip'

interface PlannedEntry {
  key: string
  category: ResourceCategory
  originalName: string
  finalName: string
  existsOnSite: boolean
  canRename: boolean
  overlapAction: OverlapAction
  /** True site outcome shown on Summary (Rename produces a new entry). */
  outcome: ResultOutcome
  /** Whether the entry's name input is editable in Stage 2. */
  nameEditable: boolean
  historyAttachedToRenamed: boolean
  detail: string
  // Device-specific fields
  originalHost?: string
  finalHost?: string
  originalPort?: number
  finalPort?: number
  // Validation errors
  nameError?: string
  hostError?: string
  portError?: string
  hasIssue: boolean
}

const props = defineProps<{
  open: boolean
  siteId: string
  initialTab?: ResourceCategory
  onImported?: () => void | Promise<void>
}>()

const emit = defineEmits<{
  close: []
}>()

const toast = useToastStore()
const { t } = useI18n()

const fileInputRef = ref<HTMLInputElement | null>(null)

const stage = ref<ImportStage>('upload')
const dragging = ref(false)
const fileName = ref('')
const rawContent = ref('')
const parsing = ref(false)
const parseError = ref<string | null>(null)
const preview = ref<VConfPreviewResult | null>(null)
const submitting = ref(false)

const currentSelection = ref<PickerSelection>({
  devices: [],
  mappings: [],
  dashboards: [],
  history: [],
  alarms: [],
})
const selectedCount = ref(0)

const deviceHostInputs = ref<Record<string, string>>({})
const devicePortInputs = ref<Record<string, string>>({})
const nameInputs = ref<Record<string, string>>({})
const overlapActions = ref<Record<string, OverlapAction>>({})
const applyToAll = ref(false)
const configureFilter = ref<'all' | 'issues'>('all')

function resetAll() {
  unconfirmedImport = false
  stage.value = 'upload'
  dragging.value = false
  fileName.value = ''
  rawContent.value = ''
  parsing.value = false
  parseError.value = null
  preview.value = null
  submitting.value = false
  currentSelection.value = { devices: [], mappings: [], dashboards: [], history: [], alarms: [] }
  selectedCount.value = 0
  deviceHostInputs.value = {}
  devicePortInputs.value = {}
  nameInputs.value = {}
  overlapActions.value = {}
  applyToAll.value = false
  configureFilter.value = 'all'
  if (fileInputRef.value) fileInputRef.value.value = ''
}

watch(
  () => [props.open, props.siteId] as const,
  ([isOpen]) => {
    if (isOpen) resetAll()
  },
)

const lanSubnets = computed(() => preview.value?.lanSubnets || [])
const isManagedVpn = computed(() => (preview.value?.vpnMode || '').toUpperCase() === 'MANAGED')
const managedEndpointSet = computed(
  () => new Set((preview.value?.managedEndpoints || []).map((ip) => ip.trim().toLowerCase())),
)
const hostPlaceholder = computed(() => {
  if (isManagedVpn.value && preview.value?.managedEndpoints?.length) {
    return preview.value.managedEndpoints[0]
  }
  return subnetPlaceholderIp(lanSubnets.value)
})

const existingNameSets = computed<Record<ResourceCategory, Set<string>>>(() => ({
  devices: new Set(preview.value?.existingDeviceNames || []),
  mappings: new Set(preview.value?.existingMappingNames || []),
  dashboards: new Set(preview.value?.existingDashboardNames || []),
  history: new Set(),
  alarms: new Set(preview.value?.existingAlarmNames || []),
}))

const dataset = computed<PickerDataset | null>(() => {
  const p = preview.value
  if (!p) return null
  return {
    devices: (p.devices || []).map((dev) => ({
      id: dev.name,
      title: dev.name,
      subtitle: `${dev.host}:${dev.port}`,
      meta: dev.protocol,
      deviceName: dev.name,
      searchText: `${dev.name} ${dev.host} ${dev.port} ${dev.protocol}`.toLowerCase(),
      payload: dev,
    })),
    mappings: (p.mappings || []).map((m) => {
      const detail = registerMeta(m.protocolAttributes, t)
      return {
        id: m.name,
        title: m.name,
        subtitle: m.deviceName,
        meta: detail,
        deviceName: m.deviceName,
        deviceId: m.deviceName,
        searchText: `${m.name} ${m.deviceName} ${detail}`.toLowerCase(),
        payload: m,
      }
    }),
    dashboards: (p.dashboards || []).map((dash) => {
      const pollSec = Math.max(1, Math.round(dash.pollIntervalMs / 1000))
      const tileLabel = t('siteAdmin.subSiteImport.tileCount', { count: dash.widgetCount })
      const pollLabel = t('siteAdmin.subSiteImport.pollSec', { n: pollSec })
      return {
        id: dash.name,
        title: dash.name,
        subtitle: tileLabel,
        meta: pollLabel,
        registerIds: dash.registerNames || [],
        searchText: `${dash.name} ${tileLabel} ${pollLabel}`.toLowerCase(),
        payload: dash,
      }
    }),
    history: (p.historyEntries || []).map((h) => ({
      id: h.registerName,
      title: h.registerName,
      subtitle: h.deviceName,
      meta: t('siteAdmin.subSiteImport.pollMeta', {
        poll: formatPollShort(h.pollIntervalSeconds, t),
        days: h.retentionDays,
      }),
      deviceName: h.deviceName,
      deviceId: h.deviceName,
      registerIds: [h.registerName],
      searchText: `${h.registerName} ${h.deviceName}`.toLowerCase(),
      payload: h,
    })),
    alarms: (p.alarmRules || []).map((r) => {
      const cond = `${conditionSymbol(r.condition)} ${r.threshold}`
      const sevLabel = t(`operator.alarms.severity.${r.severity}`)
      return {
        id: r.name,
        title: r.name,
        subtitle: r.deviceName ? `${r.registerName} (${r.deviceName})` : r.registerName,
        meta: `${cond} | ${sevLabel}`,
        deviceName: r.deviceName,
        deviceId: r.deviceName,
        registerIds: [r.registerName],
        searchText: `${r.name} ${r.registerName} ${r.deviceName} ${r.severity} ${sevLabel} ${cond}`.toLowerCase(),
        payload: r,
      }
    }),
  }
})

function effectiveNameFor(
  key: string,
  originalName: string,
  exists: boolean,
  act: OverlapAction,
  suggestedName?: string,
): string {
  if (exists && (act === 'skip' || act === 'overwrite')) return originalName
  const typed = nameInputs.value[key]
  if (typed !== undefined) return typed.trim()
  if (exists && act === 'rename') return (suggestedName || originalName).trim()
  return originalName.trim()
}

function validateHostForDevice(dev: VConfPreviewDevice, host: string): string | undefined {
  const h = host.trim()
  const baseErr = validateIpAddress(h, t('siteAdmin.webviewManage.devices.modal.ipField'))
  if (baseErr) return baseErr
  if (isManagedVpn.value) {
    if (managedEndpointSet.value.size === 0) {
      return dev.hostAllowed && h === dev.host ? undefined : t('siteAdmin.vconfImport.noManagedEndpointsShort')
    }
    if (!managedEndpointSet.value.has(h.toLowerCase())) {
      return t('siteAdmin.vconfImport.errNotManagedEndpoint')
    }
    return undefined
  }
  if (lanSubnets.value.length === 0) {
    return dev.hostAllowed && h === dev.host ? undefined : t('siteAdmin.vconfImport.noSubnetsShort')
  }
  if (!isIpInCidrs(h, lanSubnets.value)) {
    return t('siteAdmin.vconfImport.errOutsideLan', { subnets: lanSubnets.value.join(', ') })
  }
  return undefined
}

function validatePortForDevice(rawPort: string): { port: number; error?: string } {
  const s = rawPort.trim()
  const baseErr = validatePort(s, t('siteAdmin.webviewManage.devices.modal.portLabel'))
  const parsed = Number(s)
  if (baseErr) {
    return { port: parsed, error: baseErr }
  }
  if (isBlockedManagementPort(parsed)) {
    return { port: parsed, error: t('siteAdmin.vconfImport.errBlockedPort', { port: parsed }) }
  }
  return { port: parsed }
}

function outcomeFor(exists: boolean, act: OverlapAction): ResultOutcome {
  if (!exists) return 'new'
  if (act === 'rename') return 'new'
  return act
}

// Compute the resolved import plan across all selected items, with live validation
// for subnets, ports, existing-site collisions, and intra-batch duplicate names.
const plannedEntries = computed<PlannedEntry[]>(() => {
  const p = preview.value
  if (!p) return []
  const sel = currentSelection.value
  const entries: PlannedEntry[] = []

  const finalDevNameByOrig = new Map<string, string>()
  const finalMapNameByOrig = new Map<string, string>()
  const renamedMappingKeys = new Set<string>()

  const selDevSet = new Set(sel.devices)
  for (const d of p.devices || []) {
    if (!selDevSet.has(d.name)) continue
    const ovAct: OverlapAction = d.existsOnSite ? overlapActions.value[d.key] || 'skip' : 'skip'
    const outcome = outcomeFor(d.existsOnSite, ovAct)
    const nameEditable = outcome === 'new'
    const finalName = effectiveNameFor(d.key, d.name, d.existsOnSite, ovAct, d.suggestedName)
    finalDevNameByOrig.set(d.name, finalName)

    const rawHost = deviceHostInputs.value[d.name] !== undefined ? deviceHostInputs.value[d.name] : d.host
    const finalHost = rawHost.trim()
    // A skipped device keeps its current address on the site, so the file's address is irrelevant.
    const hostError = outcome === 'skip' ? undefined : validateHostForDevice(d, finalHost)

    const rawPort = devicePortInputs.value[d.name] !== undefined ? devicePortInputs.value[d.name] : String(d.port)
    const portCheck = validatePortForDevice(rawPort)
    const portError = outcome === 'skip' ? undefined : portCheck.error

    entries.push({
      key: d.key,
      category: 'devices',
      originalName: d.name,
      finalName,
      existsOnSite: d.existsOnSite,
      canRename: true,
      overlapAction: ovAct,
      outcome,
      nameEditable,
      historyAttachedToRenamed: false,
      detail:
        outcome === 'skip'
          ? '-'
          : `${finalHost || d.host}:${Number.isInteger(portCheck.port) ? portCheck.port : d.port}`,
      originalHost: d.host,
      finalHost,
      originalPort: d.port,
      finalPort: portCheck.port,
      hostError,
      portError,
      hasIssue: Boolean(hostError || portError),
    })
  }

  const selMapSet = new Set(sel.mappings)
  for (const m of p.mappings || []) {
    if (!selMapSet.has(m.name)) continue
    const ovAct: OverlapAction = m.existsOnSite ? overlapActions.value[m.key] || 'skip' : 'skip'
    const outcome = outcomeFor(m.existsOnSite, ovAct)
    const nameEditable = outcome === 'new'
    const finalName = effectiveNameFor(m.key, m.name, m.existsOnSite, ovAct, m.suggestedName)
    finalMapNameByOrig.set(m.name, finalName)
    if (outcome === 'new' && (m.existsOnSite || finalName !== m.name)) {
      renamedMappingKeys.add(m.key)
    }

    const resolvedDev = finalDevNameByOrig.get(m.deviceName) || m.deviceName
    entries.push({
      key: m.key,
      category: 'mappings',
      originalName: m.name,
      finalName,
      existsOnSite: m.existsOnSite,
      canRename: true,
      overlapAction: ovAct,
      outcome,
      nameEditable,
      historyAttachedToRenamed: false,
      detail: resolvedDev,
      hasIssue: false,
    })
  }

  const selDashSet = new Set(sel.dashboards)
  for (const d of p.dashboards || []) {
    if (!selDashSet.has(d.name)) continue
    const ovAct: OverlapAction = d.existsOnSite ? overlapActions.value[d.key] || 'skip' : 'skip'
    const outcome = outcomeFor(d.existsOnSite, ovAct)
    const nameEditable = outcome === 'new'
    const finalName = effectiveNameFor(d.key, d.name, d.existsOnSite, ovAct, d.suggestedName)
    entries.push({
      key: d.key,
      category: 'dashboards',
      originalName: d.name,
      finalName,
      existsOnSite: d.existsOnSite,
      canRename: true,
      overlapAction: ovAct,
      outcome,
      nameEditable,
      historyAttachedToRenamed: false,
      detail: t('siteAdmin.subSiteImport.tileCount', { count: d.widgetCount }),
      hasIssue: false,
    })
  }

  const selHistSet = new Set(sel.history)
  for (const h of p.historyEntries || []) {
    if (!selHistSet.has(h.registerName)) continue
    const parentKey = `mapping:${h.registerName}`
    const attachedToRenamed = renamedMappingKeys.has(parentKey)
    const effectiveOverlap = h.existsOnSite && !attachedToRenamed
    const rawOv = overlapActions.value[h.key] || 'skip'
    const ovAct: OverlapAction = rawOv === 'rename' ? 'skip' : rawOv
    const outcome: ResultOutcome = effectiveOverlap ? (ovAct === 'overwrite' ? 'overwrite' : 'skip') : 'new'
    const resolvedReg = finalMapNameByOrig.get(h.registerName) || h.registerName

    entries.push({
      key: h.key,
      category: 'history',
      originalName: h.registerName,
      finalName: resolvedReg,
      existsOnSite: effectiveOverlap,
      canRename: false,
      overlapAction: ovAct,
      outcome,
      nameEditable: false,
      historyAttachedToRenamed: h.existsOnSite && attachedToRenamed,
      detail: t('siteAdmin.subSiteImport.pollMeta', {
        poll: formatPollShort(h.pollIntervalSeconds, t),
        days: h.retentionDays,
      }),
      hasIssue: false,
    })
  }

  const selAlarmSet = new Set(sel.alarms)
  for (const a of p.alarmRules || []) {
    if (!selAlarmSet.has(a.name)) continue
    const ovAct: OverlapAction = a.existsOnSite ? overlapActions.value[a.key] || 'skip' : 'skip'
    const outcome = outcomeFor(a.existsOnSite, ovAct)
    const nameEditable = outcome === 'new'
    const finalName = effectiveNameFor(a.key, a.name, a.existsOnSite, ovAct, a.suggestedName)
    const resolvedReg = finalMapNameByOrig.get(a.registerName) || a.registerName

    entries.push({
      key: a.key,
      category: 'alarms',
      originalName: a.name,
      finalName,
      existsOnSite: a.existsOnSite,
      canRename: true,
      overlapAction: ovAct,
      outcome,
      nameEditable,
      historyAttachedToRenamed: false,
      detail: `${resolvedReg} · ${conditionSymbol(a.condition)} ${a.threshold}`,
      hasIssue: false,
    })
  }

  // Name validation for all newly created entries (brand new or renamed)
  const targetNameCounts = new Map<string, number>()
  for (const e of entries) {
    if (!e.nameEditable || !e.finalName) continue
    const k = `${e.category}:${e.finalName}`
    targetNameCounts.set(k, (targetNameCounts.get(k) || 0) + 1)
  }

  for (const e of entries) {
    if (!e.nameEditable) continue
    if (!e.finalName) {
      e.nameError = t('siteAdmin.vconfImport.errNameEmpty')
    } else if (e.category === 'alarms' && [...e.finalName].length > MAX_ALARM_NAME_CHARS) {
      e.nameError = t('siteAdmin.vconfImport.errAlarmNameTooLong')
    } else if (e.category !== 'alarms' && utf8ByteLength(e.finalName) > MAX_NAME_BYTES) {
      e.nameError = t('siteAdmin.vconfImport.errNameTooLong')
    } else if (existingNameSets.value[e.category].has(e.finalName)) {
      e.nameError = t('siteAdmin.vconfImport.errNameExists')
    } else if ((targetNameCounts.get(`${e.category}:${e.finalName}`) || 0) > 1) {
      e.nameError = t('siteAdmin.vconfImport.errNameDuplicate')
    }
    if (e.nameError) e.hasIssue = true
  }

  return entries
})

const validationIssueCount = computed(() => plannedEntries.value.filter((e) => e.hasIssue).length)
const overlappingEntries = computed(() => plannedEntries.value.filter((e) => e.existsOnSite))
const attentionCount = computed(
  () => plannedEntries.value.filter((e) => e.hasIssue || e.existsOnSite).length,
)

const CATEGORIES: ResourceCategory[] = ['devices', 'mappings', 'dashboards', 'history', 'alarms']

const groupedConfigureSections = computed(() => {
  const list =
    configureFilter.value === 'issues'
      ? plannedEntries.value.filter((e) => e.hasIssue || e.existsOnSite)
      : plannedEntries.value
  return CATEGORIES.map((cat) => ({
    category: cat,
    label: t(`siteAdmin.subSiteImport.tabs.${cat}`),
    items: list.filter((e) => e.category === cat),
  })).filter((g) => g.items.length > 0)
})

const groupedSummarySections = computed(() =>
  CATEGORIES.map((cat) => ({
    category: cat,
    label: t(`siteAdmin.subSiteImport.tabs.${cat}`),
    items: plannedEntries.value.filter((e) => e.category === cat),
  })).filter((g) => g.items.length > 0),
)

const summaryCounts = computed(() => {
  let created = 0
  let overwrite = 0
  let skip = 0
  for (const e of plannedEntries.value) {
    if (e.outcome === 'new') created++
    else if (e.outcome === 'overwrite') overwrite++
    else skip++
  }
  return { created, overwrite, skip }
})

const modalSubtitle = computed(() => {
  if (stage.value === 'upload') return t('siteAdmin.vconfImport.uploadSubtitle')
  const src = preview.value?.sourceSiteName
  return src
    ? t('siteAdmin.vconfImport.selectSubtitleFrom', { file: fileName.value, site: src })
    : t('siteAdmin.vconfImport.selectSubtitle', { file: fileName.value })
})

const wizardSteps = computed(() => [
  { key: 'select' as const, num: 1, label: t('siteAdmin.vconfImport.steps.select') },
  { key: 'configure' as const, num: 2, label: t('siteAdmin.vconfImport.steps.configure') },
  { key: 'summary' as const, num: 3, label: t('siteAdmin.vconfImport.steps.summary') },
])

function stageIndex(s: ImportStage): number {
  if (s === 'select') return 1
  if (s === 'configure') return 2
  if (s === 'summary') return 3
  return 0
}

function detailColumnHeader(cat: ResourceCategory): string {
  switch (cat) {
    case 'mappings':
      return t('siteAdmin.vconfImport.colDevice')
    case 'dashboards':
      return t('siteAdmin.vconfImport.colContents')
    case 'history':
      return t('siteAdmin.vconfImport.colSchedule')
    case 'alarms':
      return t('siteAdmin.vconfImport.colTarget')
    default:
      return ''
  }
}

async function handleFile(file: File | undefined) {
  if (!file) return
  parseError.value = null
  if (file.size > MAX_VCONF_BYTES) {
    parseError.value = t('siteAdmin.vconfImport.fileTooLarge')
    return
  }
  parsing.value = true
  try {
    const content = await file.text()
    const res = await apiRequest<VConfPreviewResult>(
      `/api/v1/webview/sites/${props.siteId}/operator/vconf/preview`,
      {
        method: 'POST',
        body: JSON.stringify({ content }),
      },
    )
    fileName.value = file.name
    rawContent.value = content
    preview.value = res
    deviceHostInputs.value = {}
    devicePortInputs.value = {}
    nameInputs.value = {}
    overlapActions.value = {}
    applyToAll.value = false
    configureFilter.value = 'all'
    stage.value = 'select'
  } catch (err) {
    parseError.value = err instanceof Error ? err.message : t('siteAdmin.vconfImport.parseFailed')
  } finally {
    parsing.value = false
    if (fileInputRef.value) fileInputRef.value.value = ''
  }
}

function onFileInputChange(e: Event) {
  const target = e.target as HTMLInputElement
  void handleFile(target.files?.[0])
}

function onDrop(e: DragEvent) {
  dragging.value = false
  void handleFile(e.dataTransfer?.files?.[0])
}

function onSelectionChange(sel: PickerSelection, total: number) {
  currentSelection.value = sel
  selectedCount.value = total
}

function goToConfigure(sel: PickerSelection) {
  currentSelection.value = sel
  const nextActions: Record<string, OverlapAction> = { ...overlapActions.value }
  for (const d of preview.value?.devices || []) {
    if (d.existsOnSite && !nextActions[d.key]) nextActions[d.key] = 'skip'
  }
  for (const m of preview.value?.mappings || []) {
    if (m.existsOnSite && !nextActions[m.key]) nextActions[m.key] = 'skip'
  }
  for (const d of preview.value?.dashboards || []) {
    if (d.existsOnSite && !nextActions[d.key]) nextActions[d.key] = 'skip'
  }
  for (const h of preview.value?.historyEntries || []) {
    if (h.existsOnSite && !nextActions[h.key]) nextActions[h.key] = 'skip'
  }
  for (const a of preview.value?.alarmRules || []) {
    if (a.existsOnSite && !nextActions[a.key]) nextActions[a.key] = 'skip'
  }
  overlapActions.value = nextActions
  configureFilter.value = 'all'
  stage.value = 'configure'
}

function suggestedNameForKey(key: string): string | undefined {
  const p = preview.value
  if (!p) return undefined
  for (const d of p.devices || []) if (d.key === key) return d.suggestedName
  for (const m of p.mappings || []) if (m.key === key) return m.suggestedName
  for (const d of p.dashboards || []) if (d.key === key) return d.suggestedName
  for (const a of p.alarmRules || []) if (a.key === key) return a.suggestedName
  return undefined
}

function setOverlapAction(entry: PlannedEntry, action: OverlapAction) {
  if (applyToAll.value) {
    const nextActs: Record<string, OverlapAction> = { ...overlapActions.value }
    const nextNames: Record<string, string> = { ...nameInputs.value }
    for (const ov of overlappingEntries.value) {
      const targetAct: OverlapAction = action === 'rename' && !ov.canRename ? 'skip' : action
      nextActs[ov.key] = targetAct
      if (targetAct === 'rename' && nextNames[ov.key] === undefined) {
        const sug = suggestedNameForKey(ov.key)
        if (sug) nextNames[ov.key] = sug
      }
    }
    overlapActions.value = nextActs
    nameInputs.value = nextNames
    return
  }

  overlapActions.value = { ...overlapActions.value, [entry.key]: action }
  if (action === 'rename' && nameInputs.value[entry.key] === undefined) {
    const sug = suggestedNameForKey(entry.key)
    if (sug) {
      nameInputs.value = { ...nameInputs.value, [entry.key]: sug }
    }
  }
}

function setNameInput(key: string, value: string) {
  nameInputs.value = { ...nameInputs.value, [key]: value }
}

function setHostInput(devName: string, value: string) {
  deviceHostInputs.value = { ...deviceHostInputs.value, [devName]: value }
}

function setPortInput(devName: string, value: string) {
  devicePortInputs.value = { ...devicePortInputs.value, [devName]: value }
}

function goToSummary() {
  if (validationIssueCount.value > 0) return
  stage.value = 'summary'
}

function handleClose() {
  if (submitting.value) return
  resetAll()
  emit('close')
}

/** The import was sent without a clear answer: it may or may not have gone through. */
let unconfirmedImport = false

/** An import is saved as a whole, and its new names were free before: all of them exist, or none does. */
async function findUnconfirmedImport(): Promise<VConfImportResult | null> {
  if (!unconfirmedImport) return null
  const now = await apiRequest<VConfPreviewResult>(`/api/v1/webview/sites/${props.siteId}/operator/vconf/preview`, {
    method: 'POST',
    body: JSON.stringify({ content: rawContent.value }),
  })
  const names: Record<ResourceCategory, string[]> = {
    devices: now.existingDeviceNames,
    mappings: now.existingMappingNames,
    dashboards: now.existingDashboardNames,
    history: now.historyEntries.filter((h) => h.existsOnSite).map((h) => h.registerName),
    alarms: now.existingAlarmNames,
  }
  const added = plannedEntries.value.filter((e) => e.outcome === 'new')
  const named = added.filter((e) => e.category !== 'history')
  // History has no name of its own, so it only counts when nothing else is new.
  const proof = named.length > 0 ? named : added
  // Without anything new there is nothing to look for, and importing again changes nothing.
  if (proof.length === 0 || !proof.every((e) => names[e.category].includes(e.finalName))) return null
  const { created, overwrite, skip } = summaryCounts.value
  return { created, renamed: 0, overwritten: overwrite, skipped: skip }
}

async function executeImport() {
  if (submitting.value || !rawContent.value || validationIssueCount.value > 0) return
  submitting.value = true
  const sel = currentSelection.value

  const hostOverrides: Record<string, string> = {}
  const portOverrides: Record<string, number> = {}
  const nameOverrides: Record<string, string> = {}
  const actions: Record<string, OverlapAction> = {}

  for (const e of plannedEntries.value) {
    if (e.category === 'devices') {
      if (e.finalHost && e.finalHost !== e.originalHost) {
        hostOverrides[e.originalName] = e.finalHost
      }
      if (e.finalPort && e.finalPort !== e.originalPort) {
        portOverrides[e.originalName] = e.finalPort
      }
    }
    if (e.existsOnSite) {
      actions[e.key] = e.overlapAction
    }
    if (e.nameEditable && e.finalName && e.finalName !== e.originalName) {
      nameOverrides[e.key] = e.finalName
    }
  }

  const body: Record<string, unknown> = {
    content: rawContent.value,
    deviceNames: sel.devices,
    registerNames: sel.mappings,
    dashboardNames: sel.dashboards,
    historyRegisterNames: sel.history,
    alarmNames: sel.alarms,
  }
  if (Object.keys(hostOverrides).length > 0) body.deviceHostOverrides = hostOverrides
  if (Object.keys(portOverrides).length > 0) body.devicePortOverrides = portOverrides
  if (Object.keys(nameOverrides).length > 0) body.nameOverrides = nameOverrides
  if (Object.keys(actions).length > 0) body.overlapActions = actions

  try {
    let res = await findUnconfirmedImport()
    if (!res) {
      unconfirmedImport = true
      res = await apiRequest<VConfImportResult>(`/api/v1/webview/sites/${props.siteId}/operator/vconf/import`, {
        method: 'POST',
        body: JSON.stringify(body),
      }).catch(async (err: unknown) => {
        if (!mayHaveBeenSaved(err)) unconfirmedImport = false
        const imported = await findUnconfirmedImport().catch(() => null)
        if (!imported) throw err
        return imported
      })
    }
    toast.success(
      t('siteAdmin.vconfImport.importedToast', {
        created: res.created + res.renamed,
        overwritten: res.overwritten,
        skipped: res.skipped,
      }),
    )
    void props.onImported?.()
    resetAll()
    emit('close')
  } catch (err) {
    toast.error(err, t('siteAdmin.vconfImport.importFailed'))
  } finally {
    submitting.value = false
  }
}

function asPreviewDevice(payload: unknown): VConfPreviewDevice | null {
  return payload as VConfPreviewDevice | null
}

function hasExistsFlag(payload: unknown): boolean {
  return Boolean((payload as { existsOnSite?: boolean } | null)?.existsOnSite)
}
</script>

<template>
  <WebviewResourcePickerModal
    :open="open"
    :title="t('siteAdmin.vconfImport.title')"
    :subtitle="modalSubtitle"
    :dataset="dataset"
    :initial-tab="initialTab"
    :default-select-all="true"
    :submitting="submitting"
    :empty-category-text="t('siteAdmin.vconfImport.emptyCategory')"
    :confirm-label="t('siteAdmin.vconfImport.nextConfigure', { count: selectedCount })"
    confirm-icon="arrow"
    :custom-view="stage !== 'select'"
    max-width="4xl"
    @close="handleClose"
    @selection-change="onSelectionChange"
    @confirm="goToConfigure"
  >
    <!-- Anchored Minimal 3-Stage Stepper -->
    <template #top-bar>
      <div
        v-if="stage !== 'upload'"
        class="flex shrink-0 items-center gap-6 border-b border-slate-800 bg-slate-950/60 px-5 py-2.5"
      >
        <ol class="flex items-center gap-5 text-xs">
          <li
            v-for="s in wizardSteps"
            :key="s.key"
            class="flex items-center gap-2"
          >
            <span
              class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full font-mono text-[10px] font-semibold"
              :class="
                stageIndex(stage) > s.num
                  ? 'bg-emerald-500/15 text-emerald-300 ring-1 ring-emerald-500/40'
                  : stageIndex(stage) === s.num
                    ? 'bg-amber-500 text-slate-950'
                    : 'border border-slate-700 text-slate-500'
              "
            >
              <Check v-if="stageIndex(stage) > s.num" class="h-3 w-3" aria-hidden="true" />
              <template v-else>{{ s.num }}</template>
            </span>
            <span
              class="font-medium"
              :class="
                stageIndex(stage) === s.num
                  ? 'text-white'
                  : stageIndex(stage) > s.num
                    ? 'text-slate-300'
                    : 'text-slate-500'
              "
            >
              {{ s.label }}
            </span>
          </li>
        </ol>
      </div>
    </template>

    <!-- Stage 0: Upload | Stage 2: Configure & Resolve | Stage 3: Summary -->
    <template #custom>
      <!-- Stage 0: Upload File -->
      <div v-if="stage === 'upload'" class="flex flex-1 flex-col justify-center gap-4 px-5 py-8">
        <input
          ref="fileInputRef"
          type="file"
          accept=".vconf,application/json"
          class="hidden"
          @change="onFileInputChange"
        />

        <button
          type="button"
          :disabled="parsing"
          class="flex flex-col items-center justify-center gap-2.5 rounded-xl border border-dashed px-6 py-12 text-center transition"
          :class="
            dragging
              ? 'border-amber-400 bg-amber-500/[0.07]'
              : 'border-slate-700 bg-slate-950/40 hover:border-amber-500/50 hover:bg-slate-950/70'
          "
          @click="fileInputRef?.click()"
          @dragover.prevent="dragging = true"
          @dragleave.prevent="dragging = false"
          @drop.prevent="onDrop"
        >
          <div class="flex h-10 w-10 items-center justify-center rounded-lg border border-slate-800 bg-slate-900 text-amber-400">
            <FileUp class="h-5 w-5" aria-hidden="true" />
          </div>
          <p class="text-sm font-medium text-white">
            {{ parsing ? t('siteAdmin.vconfImport.readingFile') : t('siteAdmin.vconfImport.dropTitle') }}
          </p>
          <p class="text-xs text-slate-400">
            {{ t('siteAdmin.vconfImport.dropHint') }}
          </p>
        </button>

        <div
          v-if="parseError"
          class="flex items-start gap-2.5 rounded-lg border border-rose-500/35 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-200"
        >
          <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
          <span>{{ parseError }}</span>
        </div>
      </div>

      <!-- Stage 2: Fixed-Grid Tabular Configure & Resolve -->
      <div v-else-if="stage === 'configure'" class="flex min-h-0 flex-1 flex-col">
        <!-- Toolbar -->
        <div class="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-slate-800/80 px-5 py-2.5">
          <div class="flex items-center gap-4">
            <div class="inline-flex items-center gap-1 rounded-lg bg-slate-950 p-0.5 text-xs ring-1 ring-slate-800">
              <button
                type="button"
                class="min-h-10 rounded-md px-2.5 py-1 font-medium transition sm:min-h-0"
                :class="configureFilter === 'all' ? 'bg-slate-800 text-white' : 'text-slate-400 hover:text-slate-200'"
                @click="configureFilter = 'all'"
              >
                {{ t('siteAdmin.vconfImport.filterAll', { count: plannedEntries.length }) }}
              </button>
              <button
                v-if="attentionCount > 0"
                type="button"
                class="min-h-10 rounded-md px-2.5 py-1 font-medium transition sm:min-h-0"
                :class="configureFilter === 'issues' ? 'bg-slate-800 text-amber-300' : 'text-slate-400 hover:text-slate-200'"
                @click="configureFilter = 'issues'"
              >
                {{ t('siteAdmin.vconfImport.filterAttention', { count: attentionCount }) }}
              </button>
            </div>

            <span v-if="validationIssueCount > 0" class="inline-flex items-center gap-1.5 text-xs text-rose-300">
              <AlertTriangle class="h-3.5 w-3.5 shrink-0 text-rose-400" aria-hidden="true" />
              {{ t('siteAdmin.vconfImport.configureIssuesBanner', { count: validationIssueCount }) }}
            </span>
          </div>

          <label
            v-if="overlappingEntries.length > 0"
            class="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-300 hover:text-white"
          >
            <input
              v-model="applyToAll"
              type="checkbox"
              class="h-3.5 w-3.5 rounded border-slate-600 accent-amber-500"
            />
            {{ t('siteAdmin.vconfImport.applyToAll') }}
          </label>
        </div>

        <!-- Fixed-Column Tables Grouped by Category -->
        <div class="min-h-[340px] flex-1 overflow-auto">
          <div class="sm:min-w-[660px]">
          <div v-for="group in groupedConfigureSections" :key="group.category">
            <!-- Category Table Header -->
            <div
              class="sticky top-0 z-10 grid items-center gap-3 border-y border-slate-700/90 bg-slate-950/95 px-5 py-2 text-[11px] font-medium text-slate-400 backdrop-blur-xs"
              :class="
                group.category === 'devices'
                  ? 'sm:grid-cols-[minmax(0,1fr)_168px_78px_212px]'
                  : 'sm:grid-cols-[minmax(0,1fr)_184px_212px]'
              "
            >
              <span class="truncate">{{ group.label }} ({{ group.items.length }})</span>
              <template v-if="group.category === 'devices'">
                <span class="hidden truncate sm:block" :title="isManagedVpn ? t('siteAdmin.vpn.title') : lanSubnets.join(', ')">
                  {{ t('siteAdmin.vconfImport.fieldIp') }}
                  <span v-if="isManagedVpn" class="ml-1 font-mono text-[10px] text-slate-500">
                    ({{ t('siteAdmin.vconfImport.managedEndpointsTag') }})
                  </span>
                  <span v-else-if="lanSubnets.length > 0" class="ml-1 font-mono text-[10px] text-slate-500">
                    {{ lanSubnets[0] }}
                  </span>
                </span>
                <span class="hidden sm:block">{{ t('siteAdmin.vconfImport.fieldPort') }}</span>
              </template>
              <span v-else class="hidden truncate sm:block">{{ detailColumnHeader(group.category) }}</span>
              <span class="hidden text-right sm:block">{{ t('siteAdmin.vconfImport.colAction') }}</span>
            </div>

            <!-- Category Rows -->
            <div class="divide-y divide-slate-700/80">
              <div
                v-for="entry in group.items"
                :key="entry.key"
                class="px-5 py-2.5 transition-colors"
                :class="
                  entry.hasIssue
                    ? 'bg-rose-500/[0.08]'
                    : entry.outcome === 'skip'
                      ? 'bg-slate-950/55 opacity-60'
                      : 'odd:bg-slate-900/35 even:bg-slate-950/45'
                "
              >
                <div
                  class="grid items-center gap-3 text-xs"
                  :class="
                    group.category === 'devices'
                      ? 'grid-cols-[minmax(0,1fr)_78px] sm:grid-cols-[minmax(0,1fr)_168px_78px_212px]'
                      : 'grid-cols-[minmax(0,1fr)_auto] sm:grid-cols-[minmax(0,1fr)_184px_212px]'
                  "
                >
                  <!-- Column 1: Name (Input if editable, clean truncated text otherwise) -->
                  <div class="col-span-2 min-w-0 sm:col-span-1">
                    <input
                      v-if="entry.nameEditable"
                      :value="nameInputs[entry.key] !== undefined ? nameInputs[entry.key] : entry.finalName"
                      type="text"
                      :maxlength="entry.category === 'alarms' ? MAX_ALARM_NAME_CHARS : MAX_NAME_BYTES"
                      :aria-label="t('siteAdmin.vconfImport.fieldName')"
                      class="h-10 w-full rounded-md border bg-slate-950 px-2.5 text-xs text-white placeholder-slate-500 transition focus:outline-none sm:h-9"
                      :class="
                        entry.nameError
                          ? 'border-rose-500/70 focus:border-rose-400'
                          : 'border-slate-700/80 focus:border-amber-500/80'
                      "
                      @input="setNameInput(entry.key, ($event.target as HTMLInputElement).value)"
                    />
                    <span
                      v-else
                      class="block truncate font-medium text-slate-200"
                      :title="entry.finalName"
                    >
                      {{ entry.finalName }}
                    </span>
                  </div>

                  <!-- Column 2 (+3 for devices): HostIpInput & NumericTextInput OR single-line detail -->
                  <template v-if="group.category === 'devices' && entry.outcome !== 'skip'">
                    <HostIpInput
                      :model-value="deviceHostInputs[entry.originalName] !== undefined ? deviceHostInputs[entry.originalName] : (entry.originalHost || '')"
                      :site-id="siteId"
                      :placeholder="hostPlaceholder"
                      :invalid="Boolean(entry.hostError)"
                      input-class="h-10 rounded-md px-2.5 sm:h-9"
                      @update:model-value="setHostInput(entry.originalName, $event)"
                    />
                    <NumericTextInput
                      :model-value="devicePortInputs[entry.originalName] !== undefined ? devicePortInputs[entry.originalName] : String(entry.originalPort ?? 502)"
                      :min="1"
                      :max="65535"
                      required
                      placeholder="502"
                      hide-error
                      input-class="rounded-md bg-slate-950 px-2"
                      :external-error="entry.portError || null"
                      @update:model-value="setPortInput(entry.originalName, $event)"
                    />
                  </template>
                  <span
                    v-else
                    class="truncate font-mono text-[11px] text-slate-400"
                    :class="{ 'col-span-2': group.category === 'devices' }"
                    :title="entry.detail"
                  >
                    {{ entry.detail }}
                  </span>

                  <!-- Right Column (fixed 212px): Overlap Switcher OR quiet status -->
                  <div class="flex items-center justify-end" :class="{ 'col-span-2 sm:col-span-1': group.category === 'devices' }">
                    <div
                      v-if="entry.existsOnSite"
                      class="inline-flex overflow-hidden rounded-md border border-slate-700/80 bg-slate-950 p-0.5"
                    >
                      <button
                        type="button"
                        class="min-h-10 rounded px-2 py-1 text-[11px] font-medium transition sm:min-h-0"
                        :class="
                          entry.overlapAction === 'skip'
                            ? 'bg-slate-700 text-white'
                            : 'text-slate-400 hover:text-slate-200'
                        "
                        @click="setOverlapAction(entry, 'skip')"
                      >
                        {{ t('siteAdmin.vconfImport.actionSkip') }}
                      </button>
                      <button
                        v-if="entry.canRename"
                        type="button"
                        class="min-h-10 rounded px-2 py-1 text-[11px] font-medium transition sm:min-h-0"
                        :class="
                          entry.overlapAction === 'rename'
                            ? 'bg-emerald-500 text-slate-950'
                            : 'text-slate-400 hover:text-slate-200'
                        "
                        @click="setOverlapAction(entry, 'rename')"
                      >
                        {{ t('siteAdmin.vconfImport.actionRename') }}
                      </button>
                      <button
                        type="button"
                        class="min-h-10 rounded px-2 py-1 text-[11px] font-medium transition sm:min-h-0"
                        :class="
                          entry.overlapAction === 'overwrite'
                            ? 'bg-amber-500 text-slate-950'
                            : 'text-slate-400 hover:text-slate-200'
                        "
                        @click="setOverlapAction(entry, 'overwrite')"
                      >
                        {{ t('siteAdmin.vconfImport.actionOverwrite') }}
                      </button>
                    </div>

                    <span
                      v-else
                      class="inline-flex items-center gap-1.5 text-[11px] text-emerald-400"
                    >
                      <span class="h-1.5 w-1.5 rounded-full bg-emerald-400" aria-hidden="true" />
                      {{ t('siteAdmin.vconfImport.planCreate') }}
                    </span>
                  </div>
                </div>

                <!-- Full-width inline validation error line (never shifts grid columns) -->
                <div v-if="entry.hasIssue" class="mt-1.5 flex flex-wrap gap-x-4 gap-y-0.5 text-[11px] text-rose-400">
                  <span v-if="entry.nameError">{{ entry.nameError }}</span>
                  <span v-if="entry.hostError">{{ entry.hostError }}</span>
                  <span v-if="entry.portError">{{ entry.portError }}</span>
                </div>
              </div>
            </div>
          </div>
          </div>
        </div>
      </div>

      <!-- Stage 3: Clean Result Summary (New / Overwrite / Skip only) -->
      <div v-else-if="stage === 'summary'" class="flex min-h-0 flex-1 flex-col">
        <!-- Quiet Inline Result Counts Strip -->
        <div class="flex shrink-0 flex-wrap items-center gap-6 border-b border-slate-700/80 bg-slate-950/40 px-5 py-3">
          <div class="inline-flex items-center gap-2 leading-none">
            <span class="h-2 w-2 shrink-0 rounded-full bg-emerald-400" aria-hidden="true" />
            <span class="font-mono text-xs font-semibold tabular-nums leading-none text-white">{{ summaryCounts.created }}</span>
            <span class="text-xs leading-none text-slate-400">{{ t('siteAdmin.vconfImport.summaryNew') }}</span>
          </div>
          <div class="inline-flex items-center gap-2 leading-none">
            <span class="h-2 w-2 shrink-0 rounded-full bg-amber-400" aria-hidden="true" />
            <span class="font-mono text-xs font-semibold tabular-nums leading-none text-white">{{ summaryCounts.overwrite }}</span>
            <span class="text-xs leading-none text-slate-400">{{ t('siteAdmin.vconfImport.summaryOverwrite') }}</span>
          </div>
          <div class="inline-flex items-center gap-2 leading-none">
            <span class="h-2 w-2 shrink-0 rounded-full bg-slate-500" aria-hidden="true" />
            <span class="font-mono text-xs font-semibold tabular-nums leading-none text-slate-300">{{ summaryCounts.skip }}</span>
            <span class="text-xs leading-none text-slate-500">{{ t('siteAdmin.vconfImport.summarySkip') }}</span>
          </div>
        </div>

        <!-- Resulting Site Items Table -->
        <div class="min-h-[340px] flex-1 overflow-auto">
          <div class="sm:min-w-[540px]">
          <div v-for="group in groupedSummarySections" :key="group.category">
            <div
              class="sticky top-0 z-10 grid sm:grid-cols-[minmax(0,1fr)_220px_104px] items-center gap-3 border-y border-slate-700/90 bg-slate-950/95 px-5 py-2 text-[11px] font-medium text-slate-400 backdrop-blur-xs"
            >
              <span class="truncate">{{ group.label }} ({{ group.items.length }})</span>
              <span class="hidden truncate sm:block">
                {{ group.category === 'devices' ? t('siteAdmin.vconfImport.colEndpoint') : detailColumnHeader(group.category) }}
              </span>
              <span class="hidden text-right sm:block">{{ t('siteAdmin.vconfImport.colResult') }}</span>
            </div>

            <div class="divide-y divide-slate-700/80">
              <div
                v-for="entry in group.items"
                :key="entry.key"
                class="grid grid-cols-[minmax(0,1fr)_auto] sm:grid-cols-[minmax(0,1fr)_220px_104px] items-center gap-3 px-5 py-2.5 text-xs"
                :class="entry.outcome === 'skip' ? 'bg-slate-950/55 opacity-55' : 'odd:bg-slate-900/35 even:bg-slate-950/45'"
              >
                <span class="truncate font-medium text-slate-100" :title="entry.finalName">
                  {{ entry.finalName }}
                </span>
                <span class="truncate font-mono text-[11px] text-slate-400 max-sm:order-last max-sm:col-span-2" :title="entry.detail">
                  {{ entry.detail }}
                </span>
                <div class="flex items-center justify-end gap-1.5 text-[11px] font-medium">
                  <template v-if="entry.outcome === 'new'">
                    <span class="h-1.5 w-1.5 rounded-full bg-emerald-400" aria-hidden="true" />
                    <span class="text-emerald-300">{{ t('siteAdmin.vconfImport.planCreate') }}</span>
                  </template>
                  <template v-else-if="entry.outcome === 'overwrite'">
                    <span class="h-1.5 w-1.5 rounded-full bg-amber-400" aria-hidden="true" />
                    <span class="text-amber-300">{{ t('siteAdmin.vconfImport.actionOverwrite') }}</span>
                  </template>
                  <template v-else>
                    <span class="text-slate-500">{{ t('siteAdmin.vconfImport.actionSkip') }}</span>
                  </template>
                </div>
              </div>
            </div>
          </div>
          </div>
        </div>
      </div>
    </template>

    <!-- Footers: Bordered Cancel on left, Back + Next/Import grouped on right -->
    <template #custom-footer>
      <div
        v-if="stage === 'upload'"
        class="flex shrink-0 items-center justify-between gap-3 border-t border-slate-800 bg-slate-950/50 px-5 py-3"
      >
        <button
          type="button"
          class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700/90 bg-slate-900/60 px-3.5 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:bg-slate-800 hover:text-white sm:h-9"
          @click="handleClose"
        >
          {{ t('common.actions.cancel') }}
        </button>
        <div />
      </div>

      <div
        v-else-if="stage === 'configure'"
        class="flex shrink-0 items-center justify-between gap-3 border-t border-slate-800 bg-slate-950/50 px-5 py-3"
      >
        <button
          type="button"
          class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700/90 bg-slate-900/60 px-3.5 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:bg-slate-800 hover:text-white sm:h-9"
          @click="handleClose"
        >
          {{ t('common.actions.cancel') }}
        </button>

        <div class="flex items-center gap-2">
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700/90 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
            @click="stage = 'select'"
          >
            <ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
            {{ t('siteAdmin.vconfImport.back') }}
          </button>
          <button
            type="button"
            :disabled="validationIssueCount > 0 || plannedEntries.length === 0"
            class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
            @click="goToSummary"
          >
            {{ t('siteAdmin.vconfImport.nextSummary') }}
            <ArrowRight class="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </div>
      </div>

      <div
        v-else-if="stage === 'summary'"
        class="flex shrink-0 items-center justify-between gap-3 border-t border-slate-800 bg-slate-950/50 px-5 py-3"
      >
        <button
          type="button"
          :disabled="submitting"
          class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700/90 bg-slate-900/60 px-3.5 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:bg-slate-800 hover:text-white disabled:opacity-50 sm:h-9"
          @click="handleClose"
        >
          {{ t('common.actions.cancel') }}
        </button>

        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="submitting"
            class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700/90 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 disabled:opacity-50 sm:h-9"
            @click="stage = 'configure'"
          >
            <ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
            {{ t('siteAdmin.vconfImport.back') }}
          </button>
          <button
            type="button"
            :disabled="submitting || validationIssueCount > 0"
            class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
            @click="executeImport"
          >
            <Upload class="h-3.5 w-3.5" aria-hidden="true" />
            {{ submitting ? t('siteAdmin.vconfImport.importing') : t('siteAdmin.vconfImport.confirmImport') }}
          </button>
        </div>
      </div>
    </template>

    <!-- Stage 1: Quiet Semantic Row Indicators -->
    <template #row-badges="{ tab, item }">
      <span
        v-if="hasExistsFlag(item.payload)"
        class="inline-flex shrink-0 items-center gap-1.5 text-[11px] text-amber-300"
      >
        <span class="h-1.5 w-1.5 rounded-full bg-amber-400" aria-hidden="true" />
        {{ t('siteAdmin.vconfImport.overlapBadge') }}
      </span>
      <span
        v-if="tab === 'devices' && asPreviewDevice(item.payload) && !asPreviewDevice(item.payload)!.hostAllowed"
        class="inline-flex shrink-0 items-center gap-1.5 text-[11px] text-rose-300"
      >
        <span class="h-1.5 w-1.5 rounded-full bg-rose-400" aria-hidden="true" />
        {{ isManagedVpn ? t('siteAdmin.vconfImport.unknownEndpointBadge') : t('siteAdmin.vconfImport.outsideLanBadge') }}
      </span>
    </template>

    <!-- Stage 1: Change File placed next to Next on the right -->
    <template #footer-secondary>
      <button
        type="button"
        :disabled="submitting"
        class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700/80 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 disabled:opacity-50 sm:h-9"
        @click="resetAll"
      >
        <FileUp class="h-3.5 w-3.5" aria-hidden="true" />
        {{ t('siteAdmin.vconfImport.changeFile') }}
      </button>
    </template>
  </WebviewResourcePickerModal>
</template>
