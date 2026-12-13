<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  Check,
  ChevronRight,
  Copy,
  Cpu,
  Database,
  ExternalLink,
  Gauge,
  Layers,
  Minus,
  Monitor,
  Plus,
  Power,
  Radio,
  RefreshCw,
  Settings,
  Share2,
  ShieldCheck,
  Trash2,
  Users,
  X,
} from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import { useSiteStore } from '../../stores/sites'
import { useLocaleStore } from '../../stores/locale'
import { copyToClipboard } from '../../utils/clipboard'
import { validateCidrList, validateOptionalText, validateRequiredText } from '../../utils/validation'
import type { PortalDetail, PortalSummary, Site, SiteLimits, SiteMember, SiteRole, SiteRuntimeMetricsResponse, User } from '../../types/iam'
import type { AlarmSummary } from '../../types/webview'
import {
  formatBytes,
  formatDateTime,
  formatDurationSeconds,
  formatElapsedSince,
  shortKey,
} from '../../utils/format'
import StatusBadge from '../../components/StatusBadge.vue'
import ConfirmActionModal from '../../components/ConfirmActionModal.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import WireguardConfEditor from '../../components/WireguardConfEditor.vue'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'
import AdminSiteVpnPanel from '../../components/AdminSiteVpnPanel.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const { t, te } = useI18n()
const localeStore = useLocaleStore()

type SiteTab = 'metrics' | 'services' | 'wireguard' | 'sub-sites' | 'members' | 'settings'
type ServiceKey = 'webviewEnabled' | 'vncEnabled'

interface PlatformServiceDef {
  key: ServiceKey
  name: string
  description: string
  badgeClass: string
}

const platformServices = computed<PlatformServiceDef[]>(() => [
  {
    key: 'vncEnabled',
    name: 'WebVNC',
    description: t('platformAdmin.sites.services.vncDesc'),
    badgeClass: 'bg-emerald-500/15 text-emerald-300',
  },
  {
    key: 'webviewEnabled',
    name: 'WebView',
    description: t('platformAdmin.sites.services.webviewDesc'),
    badgeClass: 'bg-sky-500/15 text-sky-300',
  },
])

const SITE_ROLE_OPTIONS: SelectOption<SiteRole>[] = [
  { value: 'SITE_MEMBER', label: 'SITE_MEMBER' },
  { value: 'SITE_OPERATOR', label: 'SITE_OPERATOR' },
]

const tabs = computed<{ id: SiteTab; label: string; icon: typeof Activity }[]>(() => [
  { id: 'metrics', label: t('platformAdmin.siteDetail.tabs.metrics'), icon: Activity },
  { id: 'services', label: t('platformAdmin.siteDetail.tabs.services'), icon: Layers },
  { id: 'wireguard', label: t('platformAdmin.siteDetail.tabs.wireguard'), icon: ShieldCheck },
  { id: 'sub-sites', label: t('platformAdmin.siteDetail.tabs.subSites'), icon: Share2 },
  { id: 'members', label: t('platformAdmin.siteDetail.tabs.members'), icon: Users },
  { id: 'settings', label: t('platformAdmin.siteDetail.tabs.settings'), icon: Settings },
])

function formatAccountStatus(status: string): string {
  const key = `common.status.${status}`
  return te(key) ? t(key) : status
}

const route = useRoute()
const router = useRouter()
const toast = useToastStore()
const siteStore = useSiteStore()

const siteId = computed(() => String(route.params.siteId || ''))

function parseTab(val: unknown): SiteTab {
  const s = typeof val === 'string' ? val : ''
  if (s === 'services' || s === 'wireguard' || s === 'sub-sites' || s === 'members' || s === 'settings') return s
  return 'metrics'
}

const activeTab = ref<SiteTab>(parseTab(route.query.tab))

function setTab(tab: SiteTab) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
  if (tab === 'members' && !membersLoaded.value) {
    void loadMembersAndUsers()
  }
  if (tab === 'sub-sites' && !subSitesLoaded.value) {
    void loadSubSites()
  }
  if (tab === 'metrics') {
    void loadMetrics(true)
    startPolling()
  } else {
    stopPolling()
  }
}

watch(
  () => route.query.tab,
  (q) => {
    const next = parseTab(q)
    if (next !== activeTab.value) {
      activeTab.value = next
      if (next === 'members' && !membersLoaded.value) {
        void loadMembersAndUsers()
      }
      if (next === 'sub-sites' && !subSitesLoaded.value) {
        void loadSubSites()
      }
    }
  },
)

// Core site + live runtime metrics state
const siteFull = ref<Site | null>(null)
const data = ref<SiteRuntimeMetricsResponse | null>(null)
const alarmSummary = ref<AlarmSummary>({
  activeCount: 0,
  activeCritical: 0,
  activeWarning: 0,
  activeInfo: 0,
  unacknowledgedCount: 0,
  unacknowledgedCritical: 0,
  unacknowledgedWarning: 0,
  unacknowledgedInfo: 0,
})
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref<string | null>(null)
const nowMs = ref(Date.now())
const copiedKey = ref<string | null>(null)

// Services & Settings edit state
const editName = ref('')
const editNameSubmitted = ref(false)
const editNameTouched = ref(false)
const savingSettings = ref(false)
const togglingActive = ref(false)
const showDeleteModal = ref(false)

// Resource Limits edit state (empty string = platform ceiling / unlimited)
const limitMaxRouters = ref('')
const limitMaxChildPeers = ref('')
const limitMaxVpnUsers = ref('')
const limitMaxSubSites = ref('')
const limitMaxDevices = ref('')
const limitMaxRegisters = ref('')
const limitMinPollSec = ref('1')
const limitMaxRetentionDays = ref('365')
const limitMaxStorageMb = ref('')
const savingLimits = ref(false)

const limitPollOptions = computed<SelectOption<string>[]>(() => {
  const base: SelectOption<string>[] = [
    { value: '1', label: t('platformAdmin.siteDetail.settings.pollOptions.s1') },
    { value: '5', label: t('platformAdmin.siteDetail.settings.pollOptions.s5') },
    { value: '10', label: t('platformAdmin.siteDetail.settings.pollOptions.s10') },
    { value: '15', label: t('platformAdmin.siteDetail.settings.pollOptions.s15') },
    { value: '30', label: t('platformAdmin.siteDetail.settings.pollOptions.s30') },
    { value: '60', label: t('platformAdmin.siteDetail.settings.pollOptions.m1') },
    { value: '300', label: t('platformAdmin.siteDetail.settings.pollOptions.m5') },
    { value: '900', label: t('platformAdmin.siteDetail.settings.pollOptions.m15') },
    { value: '3600', label: t('platformAdmin.siteDetail.settings.pollOptions.h1') },
  ]
  const cur = limitMinPollSec.value.trim()
  if (cur && !base.some((o) => o.value === cur)) {
    base.push({ value: cur, label: t('platformAdmin.siteDetail.settings.pollOptions.customSec', { sec: cur }) })
  }
  return base
})

const limitRetentionOptions = computed<SelectOption<string>[]>(() => {
  const base: SelectOption<string>[] = [
    { value: '1', label: t('platformAdmin.siteDetail.settings.retentionOptions.d1') },
    { value: '7', label: t('platformAdmin.siteDetail.settings.retentionOptions.d7') },
    { value: '30', label: t('platformAdmin.siteDetail.settings.retentionOptions.d30') },
    { value: '90', label: t('platformAdmin.siteDetail.settings.retentionOptions.d90') },
    { value: '365', label: t('platformAdmin.siteDetail.settings.retentionOptions.d365') },
  ]
  const cur = limitMaxRetentionDays.value.trim()
  if (cur && !base.some((o) => o.value === cur)) {
    base.push({ value: cur, label: t('platformAdmin.siteDetail.settings.retentionOptions.customDays', { days: cur }) })
  }
  return base
})

function populateLimitsForm(lim?: SiteLimits) {
  limitMaxRouters.value = lim?.maxRouters !== undefined ? String(lim.maxRouters) : ''
  limitMaxChildPeers.value = lim?.maxChildPeersPerRouter !== undefined ? String(lim.maxChildPeersPerRouter) : ''
  limitMaxVpnUsers.value = lim?.maxVpnUsers !== undefined ? String(lim.maxVpnUsers) : ''
  limitMaxSubSites.value = lim?.maxSubSites !== undefined ? String(lim.maxSubSites) : ''
  limitMaxDevices.value = lim?.maxDevices !== undefined ? String(lim.maxDevices) : ''
  limitMaxRegisters.value = lim?.maxRegisters !== undefined ? String(lim.maxRegisters) : ''
  limitMinPollSec.value = lim?.minHistoryPollSeconds !== undefined ? String(lim.minHistoryPollSeconds) : '1'
  limitMaxRetentionDays.value = lim?.maxHistoryRetentionDays !== undefined ? String(lim.maxHistoryRetentionDays) : '365'
  limitMaxStorageMb.value = lim?.maxStorageMb !== undefined ? String(lim.maxStorageMb) : ''
}

function parseOptionalLimit(
  raw: string,
  fieldLabel: string,
  min: number,
  max: number,
): { ok: true; value?: number } | { ok: false; error: string } {
  const trimmed = raw.trim()
  if (trimmed === '') return { ok: true, value: undefined }
  if (!/^\d+$/.test(trimmed)) {
    return { ok: false, error: t('platformAdmin.siteDetail.settings.limitsInvalidNumber', { field: fieldLabel }) }
  }
  const n = Number(trimmed)
  if (!Number.isSafeInteger(n) || n < min || n > max) {
    return { ok: false, error: t('platformAdmin.siteDetail.settings.limitsInvalidNumber', { field: fieldLabel }) }
  }
  return { ok: true, value: n }
}

interface PendingConfirmAction {
  title: string
  itemName: string
  description: string
  confirmLabel: string
  tone: 'warning' | 'danger' | 'success' | 'primary'
  run: () => Promise<void>
}
const pendingConfirm = ref<PendingConfirmAction | null>(null)
const confirmingAction = ref(false)

async function executePendingConfirm() {
  if (!pendingConfirm.value || confirmingAction.value) return
  const action = pendingConfirm.value
  confirmingAction.value = true
  try {
    await action.run()
    pendingConfirm.value = null
  } finally {
    confirmingAction.value = false
  }
}

const editNameErr = computed(() =>
  editNameSubmitted.value || editNameTouched.value
    ? validateRequiredText(editName.value, t('platformAdmin.sites.validation.siteNameField'), { min: 2, max: 100 })
    : null,
)

// WireGuard rotation state
const wgConf = ref('')
const wgOverrideSubnets = ref('')
const wgNeedsNarrowing = ref(false)
const wgWarnings = ref<string[]>([])
const rotatingWg = ref(false)

// Members state
const membersLoaded = ref(false)
const loadingMembers = ref(false)
const siteMembers = ref<SiteMember[]>([])
const siteMembersPag = usePagination(siteMembers)
const users = ref<User[]>([])
const assignUserId = ref('')
const assignRole = ref<SiteRole>('SITE_MEMBER')
const savingMember = ref(false)

// Sub-Sites state
const subSitesLoaded = ref(false)
const loadingSubSites = ref(false)
const subSitesError = ref<string | null>(null)
const subSites = ref<PortalSummary[]>([])
const subSitesPag = usePagination(subSites)
const showCreateSubSite = ref(false)
const creatingSubSite = ref(false)
const newSubSiteName = ref('')
const newSubSiteDesc = ref('')
const newSubSiteServices = ref<Record<ServiceKey, boolean>>({
  vncEnabled: true,
  webviewEnabled: true,
})
const newSubSiteActive = ref(true)
const createSubSiteSubmitted = ref(false)

const newSubSiteNameErr = computed(() =>
  createSubSiteSubmitted.value
    ? validateRequiredText(newSubSiteName.value, t('platformAdmin.sites.validation.subSiteNameField'), { min: 1, max: 120 })
    : null,
)
const newSubSiteDescErr = computed(() =>
  createSubSiteSubmitted.value
    ? validateOptionalText(newSubSiteDesc.value, t('platformAdmin.sites.validation.descriptionField'), 500)
    : null,
)

async function loadSubSites() {
  if (!siteId.value) return
  loadingSubSites.value = true
  subSitesError.value = null
  try {
    const res = await apiRequest<{ portals: PortalSummary[] }>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals`,
    )
    subSites.value = res.portals || []
    subSitesLoaded.value = true
  } catch (err) {
    subSitesError.value = err instanceof Error ? err.message : t('platformAdmin.siteDetail.toast.loadSubSitesFailed')
    toast.error(err, t('platformAdmin.siteDetail.toast.loadSubSitesFailed'))
  } finally {
    loadingSubSites.value = false
  }
}

function openCreateSubSiteModal() {
  createSubSiteSubmitted.value = false
  newSubSiteName.value = ''
  newSubSiteDesc.value = ''
  newSubSiteServices.value = {
    vncEnabled: Boolean(site.value?.vncEnabled),
    webviewEnabled: Boolean(site.value?.webviewEnabled),
  }
  newSubSiteActive.value = true
  showCreateSubSite.value = true
}

function toggleNewSubSiteService(key: ServiceKey) {
  if (!site.value?.[key]) return
  newSubSiteServices.value = {
    ...newSubSiteServices.value,
    [key]: !newSubSiteServices.value[key],
  }
}

async function createSubSite() {
  if (!site.value || creatingSubSite.value) return
  createSubSiteSubmitted.value = true
  const nErr = validateRequiredText(newSubSiteName.value, t('platformAdmin.sites.validation.subSiteNameField'), { min: 1, max: 120 })
  const dErr = validateOptionalText(newSubSiteDesc.value, t('platformAdmin.sites.validation.descriptionField'), 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  creatingSubSite.value = true
  try {
    const created = await apiRequest<PortalDetail>(`/api/v1/iam/admin/sites/${site.value.id}/portals`, {
      method: 'POST',
      body: JSON.stringify({
        name: newSubSiteName.value.trim(),
        description: newSubSiteDesc.value.trim(),
        vncEnabled: Boolean(site.value.vncEnabled && newSubSiteServices.value.vncEnabled),
        webviewEnabled: Boolean(site.value.webviewEnabled && newSubSiteServices.value.webviewEnabled),
        isActive: newSubSiteActive.value,
      }),
    })
    showCreateSubSite.value = false
    toast.success(t('platformAdmin.sites.toast.createdSubSite', { name: created.name }))
    void siteStore.fetchSites()
    await router.push(`/admin/sites/${site.value.id}/sub-sites/${created.id}?tab=endpoints`)
  } catch (err) {
    toast.error(err, t('platformAdmin.sites.toast.createSubSiteFailed'))
  } finally {
    creatingSubSite.value = false
  }
}

const userSelectOptions = computed<SelectOption<string>[]>(() =>
  users.value.filter((u) => !u.isPlatformAdmin).map((u) => ({ value: u.id, label: u.email })),
)

let pollTimer: number | null = null
let clockTimer: number | null = null

const site = computed<Site | null>(() => {
  if (!data.value && !siteFull.value) return null
  if (siteFull.value && data.value?.site) {
    return {
      ...siteFull.value,
      ...data.value.site,
      wireguard: siteFull.value.wireguard ?? data.value.site.wireguard,
    }
  }
  return siteFull.value ?? data.value?.site ?? null
})

async function loadSiteRecord() {
  if (!siteId.value) return
  try {
    const s = await apiRequest<Site>(`/api/v1/iam/sites/${siteId.value}`)
    siteFull.value = s
    if (!editNameTouched.value) {
      editName.value = s.name
    }
    populateLimitsForm(s.limits)
  } catch (err) {
    if (!data.value) {
      loadError.value = err instanceof Error ? err.message : t('platformAdmin.siteDetail.toast.loadSiteFailed')
    }
  }
}

async function loadMetrics(silent = false) {
  if (!siteId.value) return
  if (silent) {
    refreshing.value = true
  } else {
    loading.value = true
  }
  try {
    const res = await apiRequest<SiteRuntimeMetricsResponse>(`/api/v1/iam/admin/sites/${siteId.value}/metrics`)
    data.value = res
    nowMs.value = Date.now()
    loadError.value = null
    if (!editName.value && res.site?.name) {
      editName.value = res.site.name
    }

    if (res.site.webviewEnabled) {
      try {
        const aRes = await apiRequest<{ summary: AlarmSummary }>(
          `/api/v1/webview/sites/${siteId.value}/alarms?state=ACTIVE&limit=1`,
        )
        alarmSummary.value = aRes.summary || {
          activeCount: 0,
          activeCritical: 0,
          activeWarning: 0,
          activeInfo: 0,
          unacknowledgedCount: 0,
          unacknowledgedCritical: 0,
          unacknowledgedWarning: 0,
          unacknowledgedInfo: 0,
        }
      } catch {
        // Keep last summary on transient error
      }
    } else {
      alarmSummary.value = {
        activeCount: 0,
        activeCritical: 0,
        activeWarning: 0,
        activeInfo: 0,
        unacknowledgedCount: 0,
        unacknowledgedCritical: 0,
        unacknowledgedWarning: 0,
        unacknowledgedInfo: 0,
      }
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : t('platformAdmin.siteDetail.toast.loadMetricsFailed')
    loadError.value = msg
    if (!silent) {
      toast.error(err, t('platformAdmin.siteDetail.toast.loadMetricsFailed'))
    }
  } finally {
    loading.value = false
    refreshing.value = false
  }
}

async function loadMembersAndUsers() {
  if (!siteId.value) return
  loadingMembers.value = true
  try {
    const [mRes, uRes] = await Promise.all([
      apiRequest<{ members: SiteMember[] }>(`/api/v1/iam/admin/sites/${siteId.value}/members`),
      apiRequest<{ users: User[] }>('/api/v1/iam/admin/users'),
    ])
    siteMembers.value = mRes.members || []
    users.value = uRes.users || []
    membersLoaded.value = true
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.loadMembersFailed'))
  } finally {
    loadingMembers.value = false
  }
}

async function loadAll() {
  await Promise.all([loadSiteRecord(), loadMetrics(false)])
  if (activeTab.value === 'members') {
    await loadMembersAndUsers()
  }
  if (activeTab.value === 'sub-sites') {
    await loadSubSites()
  }
}

function startPolling() {
  stopPolling()
  if (activeTab.value !== 'metrics') return
  pollTimer = window.setInterval(() => {
    if (!document.hidden && !refreshing.value && activeTab.value === 'metrics') {
      void loadMetrics(true)
    }
  }, 5000)
}

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

function requestToggleService(svc: PlatformServiceDef) {
  if (!site.value || savingSettings.value) return
  const enabling = !site.value[svc.key]
  pendingConfirm.value = {
    title: enabling
      ? t('platformAdmin.subSiteDetail.services.confirmEnableTitle', { service: svc.name })
      : t('platformAdmin.subSiteDetail.services.confirmDisableTitle', { service: svc.name }),
    itemName: `${site.value.name} (${svc.name})`,
    description: enabling
      ? t('platformAdmin.siteDetail.services.confirmEnableDesc', { service: svc.name })
      : t('platformAdmin.siteDetail.services.confirmDisableDesc', { service: svc.name }),
    confirmLabel: enabling
      ? t('platformAdmin.subSiteDetail.services.confirmEnableTitle', { service: svc.name })
      : t('platformAdmin.subSiteDetail.services.confirmDisableTitle', { service: svc.name }),
    tone: enabling ? 'success' : 'warning',
    run: () => toggleService(svc.key),
  }
}

async function toggleService(key: ServiceKey) {
  if (!site.value || savingSettings.value) return
  savingSettings.value = true
  try {
    const nextPayload = {
      name: site.value.name,
      vncEnabled: key === 'vncEnabled' ? !site.value.vncEnabled : site.value.vncEnabled,
      webviewEnabled: key === 'webviewEnabled' ? !site.value.webviewEnabled : site.value.webviewEnabled,
    }
    const updated = await apiRequest<Site>(`/api/v1/iam/admin/sites/${site.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify(nextPayload),
    })
    siteFull.value = updated
    if (data.value) {
      data.value = { ...data.value, site: { ...data.value.site, ...updated } }
    }
    toast.success(t('platformAdmin.subSiteDetail.toast.servicesUpdated', { name: updated.name }))
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.servicesUpdateFailed'))
  } finally {
    savingSettings.value = false
  }
}

async function saveSiteName() {
  if (!site.value || savingSettings.value) return
  editNameSubmitted.value = true
  const nameErr = validateRequiredText(editName.value, t('platformAdmin.sites.validation.siteNameField'), { min: 2, max: 100 })
  if (nameErr) {
    toast.error(nameErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingSettings.value = true
  try {
    const updated = await apiRequest<Site>(`/api/v1/iam/admin/sites/${site.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({
        name: editName.value.trim(),
        vncEnabled: site.value.vncEnabled,
        webviewEnabled: site.value.webviewEnabled,
      }),
    })
    siteFull.value = updated
    editName.value = updated.name
    editNameTouched.value = false
    if (data.value) {
      data.value = { ...data.value, site: { ...data.value.site, ...updated } }
    }
    toast.success(t('platformAdmin.siteDetail.toast.renamedSite', { name: updated.name }))
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.renameFailed'))
  } finally {
    savingSettings.value = false
  }
}

async function saveSiteLimits() {
  if (!site.value || savingLimits.value) return
  const fields: Array<{
    key: keyof SiteLimits
    raw: string
    label: string
    min: number
    max: number
  }> = [
    { key: 'maxRouters', raw: limitMaxRouters.value, label: t('platformAdmin.siteDetail.settings.limitsMaxRouters'), min: 0, max: 500 },
    { key: 'maxChildPeersPerRouter', raw: limitMaxChildPeers.value, label: t('platformAdmin.siteDetail.settings.limitsMaxChildPeers'), min: 0, max: 5 },
    { key: 'maxVpnUsers', raw: limitMaxVpnUsers.value, label: t('platformAdmin.siteDetail.settings.limitsMaxVpnUsers'), min: 0, max: 200 },
    { key: 'maxSubSites', raw: limitMaxSubSites.value, label: t('platformAdmin.siteDetail.settings.limitsMaxSubSites'), min: 0, max: 1000 },
    { key: 'maxDevices', raw: limitMaxDevices.value, label: t('platformAdmin.siteDetail.settings.limitsMaxDevices'), min: 0, max: 1000 },
    { key: 'maxRegisters', raw: limitMaxRegisters.value, label: t('platformAdmin.siteDetail.settings.limitsMaxRegisters'), min: 0, max: 100000 },
    { key: 'minHistoryPollSeconds', raw: limitMinPollSec.value, label: t('platformAdmin.siteDetail.settings.limitsMinPollSec'), min: 1, max: 86400 },
    { key: 'maxHistoryRetentionDays', raw: limitMaxRetentionDays.value, label: t('platformAdmin.siteDetail.settings.limitsMaxRetentionDays'), min: 1, max: 365 },
    { key: 'maxStorageMb', raw: limitMaxStorageMb.value, label: t('platformAdmin.siteDetail.settings.limitsMaxStorageMb'), min: 1, max: 10485760 },
  ]
  const payload: SiteLimits = {}
  for (const f of fields) {
    const parsed = parseOptionalLimit(f.raw, f.label, f.min, f.max)
    if (!parsed.ok) {
      toast.error(parsed.error, t('siteAdmin.members.validationErrorTitle'))
      return
    }
    if (parsed.value !== undefined) {
      payload[f.key] = parsed.value
    }
  }
  savingLimits.value = true
  try {
    const updated = await apiRequest<Site>(`/api/v1/iam/admin/sites/${site.value.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ limits: payload }),
    })
    siteFull.value = updated
    populateLimitsForm(updated.limits)
    if (data.value) {
      data.value = { ...data.value, site: { ...data.value.site, ...updated } }
    }
    void siteStore.fetchSites()
    toast.success(t('platformAdmin.siteDetail.toast.limitsUpdated'))
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.limitsUpdateFailed'))
  } finally {
    savingLimits.value = false
  }
}

async function rotateSiteConf() {
  if (!site.value || !wgConf.value.trim() || rotatingWg.value) return
  const subnetErr =
    wgNeedsNarrowing.value && !wgOverrideSubnets.value.trim()
      ? t('platformAdmin.sites.validation.narrowingRequired')
      : validateCidrList(wgOverrideSubnets.value, t('platformAdmin.sites.validation.lanSubnetsField'))
  if (subnetErr) {
    toast.error(subnetErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  rotatingWg.value = true
  wgWarnings.value = []
  try {
    const overrides = wgOverrideSubnets.value
      .split(',')
      .map((s) => s.trim())
      .filter(Boolean)
    const res = await apiRequest<{ site: Site; warnings?: string[] }>(
      `/api/v1/iam/admin/sites/${site.value.id}/conf`,
      {
        method: 'POST',
        body: JSON.stringify({
          wireguardConf: wgConf.value,
          ...(overrides.length ? { overrideAllowedIPs: overrides } : {}),
        }),
      },
    )
    siteFull.value = res.site
    wgWarnings.value = res.warnings || []
    wgConf.value = ''
    wgOverrideSubnets.value = ''
    wgNeedsNarrowing.value = false
    toast.success(t('platformAdmin.siteDetail.toast.wgRotated'))
    await loadMetrics(true)
  } catch (err) {
    if (err instanceof ApiError && err.isCatchAllAllowedIPs()) {
      wgNeedsNarrowing.value = true
      toast.warning(
        t('platformAdmin.siteDetail.toast.wgNarrowingMsg'),
        t('platformAdmin.sites.toast.narrowingTitle'),
      )
    } else {
      toast.error(err, t('platformAdmin.siteDetail.toast.wgRotateFailed'))
    }
  } finally {
    rotatingWg.value = false
  }
}

async function addOrUpdateMember() {
  if (!site.value || savingMember.value) return
  if (!assignUserId.value) {
    toast.error(t('platformAdmin.subSiteDetail.toast.selectUserRequired'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingMember.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${site.value.id}/members/${assignUserId.value}`, {
      method: 'PUT',
      body: JSON.stringify({ role: assignRole.value }),
    })
    toast.success(t('platformAdmin.siteDetail.toast.memberRoleUpdated'))
    await loadMembersAndUsers()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberAssignFailed'))
  } finally {
    savingMember.value = false
  }
}

async function removeMember(userId: string) {
  if (!site.value) return
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${site.value.id}/members/${userId}`, {
      method: 'DELETE',
    })
    toast.success(t('platformAdmin.subSiteDetail.toast.memberRemoved'))
    await loadMembersAndUsers()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberRemoveFailed'))
  }
}

function requestToggleSiteActive() {
  if (!site.value || togglingActive.value) return
  const activating = !site.value.isActive
  pendingConfirm.value = {
    title: activating
      ? t('platformAdmin.siteDetail.settings.activateRunnerTitle')
      : t('platformAdmin.siteDetail.settings.deactivateRunnerTitle'),
    itemName: `${site.value.name} (${site.value.slug})`,
    description: activating
      ? t('platformAdmin.siteDetail.settings.activateRunnerConfirmDesc')
      : t('platformAdmin.siteDetail.settings.deactivateRunnerConfirmDesc'),
    confirmLabel: activating
      ? t('platformAdmin.siteDetail.settings.activateSiteBtn')
      : t('platformAdmin.siteDetail.settings.deactivateSiteBtn'),
    tone: activating ? 'success' : 'warning',
    run: toggleSiteActive,
  }
}

async function toggleSiteActive() {
  if (!site.value || togglingActive.value) return
  const cur = site.value
  togglingActive.value = true
  try {
    const action = cur.isActive ? 'deactivate' : 'activate'
    const { warnings, ...updated } = await apiRequest<Site & { warnings?: string[] }>(
      `/api/v1/iam/admin/sites/${cur.id}/${action}`,
      { method: 'POST' },
    )
    siteFull.value = updated
    if (data.value) {
      data.value = { ...data.value, site: { ...data.value.site, ...updated } }
    }
    toast.success(
      cur.isActive
        ? t('platformAdmin.siteDetail.toast.siteDeactivated', { name: cur.name })
        : t('platformAdmin.siteDetail.toast.siteActivated', { name: cur.name }),
    )
    if (warnings?.length) {
      toast.warning(warnings.join(' '))
    }
    await loadMetrics(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.siteStateFailed'))
  } finally {
    togglingActive.value = false
  }
}

async function confirmDeleteSite() {
  const cur = site.value
  showDeleteModal.value = false
  if (!cur) return
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${cur.id}`, { method: 'DELETE' })
    toast.success(t('platformAdmin.siteDetail.toast.siteDeleted', { name: cur.name }))
    await router.push('/admin/sites')
  } catch (err) {
    toast.error(err, t('platformAdmin.siteDetail.toast.siteDeleteFailed'))
  }
}

async function copyText(val: string) {
  if (!(await copyToClipboard(val))) {
    toast.error(t('platformAdmin.vpnPanel.toast.copyFailed'))
    return
  }
  copiedKey.value = val
  window.setTimeout(() => {
    if (copiedKey.value === val) copiedKey.value = null
  }, 1500)
}

const webview = computed(() => data.value?.webview ?? null)
const webviewSessions = computed(() => webview.value?.sessions ?? [])
const devices = computed(() => webview.value?.devices ?? [])
const healthyDeviceCount = computed(() => devices.value.filter((d) => d.healthy).length)
const failingDeviceCount = computed(() => devices.value.filter((d) => !d.healthy).length)
const vncSessions = computed(() => data.value?.vncActiveSessions ?? [])
const vncCombinedBytes = computed(() =>
  vncSessions.value.reduce((acc, s) => acc + (s.bytesIn || 0) + (s.bytesOut || 0), 0),
)
const totalSessions = computed(() => (webview.value?.activeWsClients ?? 0) + vncSessions.value.length)
const cache = computed(() => data.value?.cache ?? null)
const tsdb = computed(() => data.value?.tsdb ?? null)
const tsdbAggBytes = computed(() =>
  tsdb.value ? tsdb.value.estimatedAgg1mBytes + tsdb.value.estimatedAgg1hBytes : 0,
)
const pendingAlarmsCount = computed(() => data.value?.pendingAlarms?.length ?? 0)

watch(siteId, () => {
  siteFull.value = null
  data.value = null
  membersLoaded.value = false
  siteMembers.value = []
  subSitesLoaded.value = false
  subSites.value = []
  subSitesError.value = null
  editName.value = ''
  editNameTouched.value = false
  editNameSubmitted.value = false
  wgConf.value = ''
  wgOverrideSubnets.value = ''
  wgNeedsNarrowing.value = false
  wgWarnings.value = []
  void loadAll()
})

const createSubSiteModalRef = ref<HTMLElement | null>(null)
const createSubSiteNameInput = ref<HTMLInputElement | null>(null)
let previouslyFocused: HTMLElement | null = null

watch(showCreateSubSite, async (isOpen) => {
  if (isOpen) {
    previouslyFocused = document.activeElement as HTMLElement | null
    await nextTick()
    createSubSiteNameInput.value?.focus()
  } else if (previouslyFocused) {
    previouslyFocused.focus()
    previouslyFocused = null
  }
})

function onKeydown(e: KeyboardEvent) {
  if (!showCreateSubSite.value) return
  if (e.key === 'Escape') {
    showCreateSubSite.value = false
    return
  }
  if (e.key === 'Tab' && createSubSiteModalRef.value) {
    const focusables = Array.from(
      createSubSiteModalRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    )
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
  void loadAll()
  startPolling()
  clockTimer = window.setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
  stopPolling()
  if (clockTimer !== null) {
    window.clearInterval(clockTimer)
    clockTimer = null
  }
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Top navigation & action bar -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
      <div class="min-w-0 space-y-1.5">
        <div class="flex flex-wrap items-center gap-2 text-xs text-slate-400">
          <RouterLink
            to="/admin/sites"
            class="inline-flex items-center gap-1 text-slate-400 transition hover:text-white"
          >
            <ArrowLeft class="h-3.5 w-3.5" />
            {{ t('platformAdmin.sites.title') }}
          </RouterLink>
          <span class="text-slate-600">/</span>
          <span class="truncate font-mono text-slate-300">{{ site?.slug || siteId }}</span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
            {{ site?.name || t('platformAdmin.siteDetail.defaultTitle') }}
          </h1>
          <StatusBadge v-if="site" :status="site.status" size="sm" />
          <span
            v-if="site"
            class="hidden rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300 sm:inline-flex"
          >
            {{ site.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
          </span>
          <span
            v-if="site?.webviewEnabled"
            class="hidden rounded bg-sky-500/15 px-1.5 py-0.5 text-[11px] font-medium text-sky-300 sm:inline-flex"
          >
            WebView
          </span>
          <span
            v-if="site?.vncEnabled"
            class="hidden rounded bg-emerald-500/15 px-1.5 py-0.5 text-[11px] font-medium text-emerald-300 sm:inline-flex"
          >
            WebVNC
          </span>
        </div>
      </div>

      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <RouterLink
          :to="`/admin/runners/${siteId}`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-9"
        >
          <Cpu class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('platformAdmin.siteDetail.tunnelMetrics') }}
        </RouterLink>
        <RouterLink
          v-if="site"
          :to="`/sites/${site.id}/overview`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
        >
          <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('platformAdmin.subSiteDetail.operatorView') }}
        </RouterLink>
        <template v-if="activeTab === 'metrics'">
          <button
            type="button"
            class="hidden h-9 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 md:inline-flex"
            :disabled="refreshing"
            @click="loadMetrics(true)"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': refreshing }" aria-hidden="true" />
            {{ t('common.actions.refresh') }}
          </button>
        </template>
      </div>
    </div>

    <!-- Common Site Sub-Page Tabs -->
    <div class="no-scrollbar overflow-x-auto border-b border-slate-800">
      <div role="tablist" :aria-label="t('platformAdmin.siteDetail.tabsAria')" class="flex min-w-max items-center gap-1">
        <button
          v-for="tab in tabs"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          class="inline-flex min-h-11 items-center gap-1.5 border-b-2 px-3.5 py-2.5 text-xs font-medium transition sm:min-h-10"
          :class="
            activeTab === tab.id
              ? 'border-indigo-400 text-white'
              : 'border-transparent text-slate-400 hover:border-slate-700 hover:text-slate-200'
          "
          @click="setTab(tab.id)"
        >
          <component :is="tab.icon" class="h-3.5 w-3.5" aria-hidden="true" />
          {{ tab.label }}
        </button>
      </div>
    </div>

    <!-- Loading skeleton -->
    <div v-if="loading && !site" aria-busy="true" class="space-y-4">
      <div class="h-24 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    </div>

    <!-- Load error -->
    <div
      v-else-if="loadError && !site"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-start gap-2.5">
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
        <div>
          <p class="font-semibold text-rose-100">{{ t('platformAdmin.siteDetail.unableToLoad') }}</p>
          <p class="mt-0.5 text-rose-300">{{ loadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadAll"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <template v-else-if="site">
      <!-- Metrics tab -->
      <div v-if="activeTab === 'metrics'" class="space-y-5 sm:space-y-6">
        <!-- Application-Level Summary Strip (2-col mobile, 3-col sm/lg, 5-col xl+) -->
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="grid grid-cols-2 sm:grid-cols-3 xl:grid-cols-5 xl:divide-x xl:divide-slate-800/80">
            <div class="p-3.5 sm:p-4">
              <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.activeSessions') }}</p>
              <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
                {{ totalSessions }}
              </p>
              <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
                {{ webview?.activeWsClients ?? 0 }} WebView | {{ vncSessions.length }} VNC
              </p>
            </div>

            <div class="border-l border-slate-800/80 p-3.5 sm:p-4 xl:border-l-0">
              <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.valkeyCache') }}</p>
              <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
                {{ cache ? cache.webviewSampleCount : 0 }}
                <span class="text-xs font-normal text-slate-500">{{ t('platformAdmin.siteDetail.metrics.samplesUnit') }}</span>
              </p>
              <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
                {{ t('platformAdmin.siteDetail.metrics.authzEntries', { count: cache ? cache.authzCacheEntries : 0 }) }}
              </p>
            </div>

            <div class="border-t border-slate-800/80 p-3.5 sm:border-l sm:border-t-0 sm:p-4 xl:border-l-0">
              <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.webviewDevices') }}</p>
              <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
                {{ healthyDeviceCount }}
                <span class="text-xs font-normal text-slate-500">/ {{ devices.length }}</span>
              </p>
              <p
                class="mt-0.5 truncate font-mono text-[11px]"
                :class="failingDeviceCount > 0 ? 'text-amber-300' : 'text-slate-500'"
              >
                {{
                  failingDeviceCount > 0
                    ? t('platformAdmin.siteDetail.metrics.backingOff', { count: failingDeviceCount })
                    : t('platformAdmin.siteDetail.metrics.allHealthy')
                }}
              </p>
            </div>

            <div class="border-l border-t border-slate-800/80 p-3.5 sm:border-l-0 sm:p-4 xl:border-t-0">
              <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.vncSessions') }}</p>
              <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
                {{ vncSessions.length }}
              </p>
              <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
                {{ vncSessions.length > 0 ? formatBytes(vncCombinedBytes) : t('platformAdmin.siteDetail.metrics.noLiveTraffic') }}
              </p>
            </div>

            <div class="col-span-2 border-t border-slate-800/80 p-3.5 sm:border-l sm:p-4 xl:col-span-1 xl:border-l-0 xl:border-t-0">
              <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.siteDetail.metrics.alarms') }}</p>
              <p
                class="mt-1.5 font-mono text-base font-semibold tabular-nums sm:text-lg"
                :class="alarmSummary.activeCount > 0 ? 'text-rose-300' : pendingAlarmsCount > 0 ? 'text-amber-300' : 'text-white'"
              >
                {{ alarmSummary.activeCount }}
                <span class="text-xs font-normal text-slate-500">{{ t('platformAdmin.siteDetail.metrics.activeUnit') }}</span>
              </p>
              <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
                <template v-if="alarmSummary.activeCritical > 0 || alarmSummary.activeWarning > 0">
                  {{
                    t('platformAdmin.siteDetail.metrics.alarmSummaryCritWarn', {
                      crit: alarmSummary.activeCritical,
                      warn: alarmSummary.activeWarning,
                      hold: pendingAlarmsCount,
                    })
                  }}
                </template>
                <template v-else>
                  {{
                    t('platformAdmin.siteDetail.metrics.alarmSummaryPending', {
                      hold: pendingAlarmsCount,
                      unacked: alarmSummary.unacknowledgedCount,
                    })
                  }}
                </template>
              </p>
            </div>
          </div>
        </section>

        <!-- Aggregated Valkey Cache State -->
        <section v-if="cache" class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
              <Database class="h-4 w-4 text-indigo-400" aria-hidden="true" />
              {{ t('platformAdmin.siteDetail.metrics.valkeyStateTitle') }}
            </h2>
            <span v-if="data?.collectedAt" class="hidden font-mono text-[11px] tabular-nums text-slate-500 sm:inline">
              {{ t('platformAdmin.siteDetail.metrics.snapshotAt', { time: formatDateTime(data.collectedAt) }) }}
            </span>
          </div>
          <dl class="grid grid-cols-2 text-xs xl:grid-cols-4 xl:divide-x xl:divide-slate-800/70">
            <div class="p-3.5 sm:p-4">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.warmRegisterSamples') }}</dt>
              <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
                {{ cache.webviewSampleCount }}
              </dd>
            </div>
            <div class="border-l border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.sampleQuality') }}</dt>
              <dd class="mt-1.5 flex flex-wrap items-center gap-1 font-mono text-[10px] tabular-nums sm:text-[11px]">
                <span class="rounded bg-emerald-500/15 px-1.5 py-0.5 text-emerald-300">GOOD {{ cache.goodSamples }}</span>
                <span class="rounded bg-amber-500/15 px-1.5 py-0.5 text-amber-300">STALE {{ cache.staleSamples }}</span>
                <span class="rounded bg-rose-500/15 px-1.5 py-0.5 text-rose-300">BAD {{ cache.badSamples }}</span>
              </dd>
            </div>
            <div class="border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-t-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.sampleCacheTtl') }}</dt>
              <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-slate-100">
                {{
                  cache.sampleCacheTtlSeconds > 0
                    ? formatDurationSeconds(cache.sampleCacheTtlSeconds)
                    : t('platformAdmin.siteDetail.metrics.empty')
                }}
              </dd>
            </div>
            <div class="border-l border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0 xl:border-t-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.cachedAuthzEntries') }}</dt>
              <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-slate-100">
                {{ cache.authzCacheEntries }}
              </dd>
            </div>
          </dl>
        </section>

        <!-- Time-Series Database Usage (TimescaleDB) -->
        <section v-if="tsdb" class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
              <Database class="h-4 w-4 text-sky-400" aria-hidden="true" />
              {{ t('platformAdmin.siteDetail.metrics.tsdbTitle') }}
            </h2>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">
              <template v-if="tsdb.available">
                {{
                  t('platformAdmin.siteDetail.metrics.tsdbSeriesCount', {
                    active: tsdb.activeSeries,
                    configured: tsdb.configuredSeries,
                  })
                }}
              </template>
              <template v-else>
                {{ t('platformAdmin.siteDetail.metrics.unavailable') }}
              </template>
            </span>
          </div>

          <div v-if="!tsdb.available" class="px-4 py-5 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.tsdbUnavailableDesc') }}
          </div>

          <dl v-else class="grid grid-cols-2 text-xs xl:grid-cols-4 xl:divide-x xl:divide-slate-800/70">
            <div class="p-3.5 sm:p-4">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.estimatedStorage') }}</dt>
              <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
                {{ formatBytes(tsdb.estimatedTotalBytes) }}
              </dd>
              <p class="mt-1 hidden font-mono text-[11px] tabular-nums text-slate-500 sm:block">
                {{
                  t('platformAdmin.siteDetail.metrics.rawAndAggBytes', {
                    raw: formatBytes(tsdb.estimatedRawBytes),
                    agg: formatBytes(tsdbAggBytes),
                  })
                }}
              </p>
            </div>

            <div class="border-l border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.rawSamples30d') }}</dt>
              <dd class="mt-1 font-mono text-base font-semibold tabular-nums text-slate-100">
                {{ tsdb.rawSamples.toLocaleString(localeStore.intlLocale) }}
              </dd>
              <p class="mt-1 font-mono text-[11px] tabular-nums text-slate-500">
                {{ t('platformAdmin.siteDetail.metrics.estBytes', { bytes: formatBytes(tsdb.estimatedRawBytes) }) }}
              </p>
            </div>

            <div class="border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-t-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.aggregates1y') }}</dt>
              <dd class="mt-1 font-mono text-xs font-semibold tabular-nums text-slate-100 sm:text-sm">
                {{ tsdb.agg1mBuckets.toLocaleString(localeStore.intlLocale) }}
                <span class="text-[11px] font-normal text-slate-500">1m</span>
                |
                {{ tsdb.agg1hBuckets.toLocaleString(localeStore.intlLocale) }}
                <span class="text-[11px] font-normal text-slate-500">1h</span>
              </dd>
              <p class="mt-1 font-mono text-[11px] tabular-nums text-slate-500">
                {{ t('platformAdmin.siteDetail.metrics.estBytes', { bytes: formatBytes(tsdbAggBytes) }) }}
              </p>
            </div>

            <div class="border-l border-t border-slate-800/70 p-3.5 sm:p-4 xl:border-l-0 xl:border-t-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.archivedSpan') }}</dt>
              <template v-if="tsdb.oldestSampleAt && tsdb.newestSampleAt">
                <dd class="mt-1 font-mono text-[11px] tabular-nums text-slate-200">
                  {{ formatDateTime(tsdb.oldestSampleAt) }}
                </dd>
                <p class="mt-0.5 font-mono text-[11px] tabular-nums text-slate-400">
                  {{ t('platformAdmin.siteDetail.metrics.toDateTime', { time: formatDateTime(tsdb.newestSampleAt) }) }}
                </p>
              </template>
              <dd v-else class="mt-1 font-mono text-xs text-slate-500">
                {{ t('platformAdmin.siteDetail.metrics.noArchivedSamples') }}
              </dd>
            </div>
          </dl>
        </section>

        <!-- Live WebView Sessions -->
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
              <Radio class="h-4 w-4 text-sky-400" aria-hidden="true" />
              {{ t('platformAdmin.siteDetail.metrics.webviewSessionsTitle') }}
            </h2>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">
              {{ t('platformAdmin.siteDetail.metrics.clientsCount', { count: webview?.activeWsClients ?? 0 }) }}<span class="hidden sm:inline"> | {{ t('platformAdmin.siteDetail.metrics.subscribedRegistersCount', { count: webview?.subscribedMappings ?? 0 }) }}</span>
            </span>
          </div>

          <div v-if="!site.webviewEnabled && webviewSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.webviewNotEnabled') }}
          </div>

          <div v-else-if="webviewSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.noWebviewClients') }}
          </div>

          <div v-else>
            <div class="divide-y divide-slate-800/70 lg:hidden">
              <div v-for="ws in webviewSessions" :key="ws.clientId" class="flex items-center justify-between gap-2 p-3.5 text-xs">
                <div class="min-w-0">
                  <p class="truncate font-mono text-slate-100">{{ ws.userEmail || shortKey(ws.userId, 8, 4) }}</p>
                  <p class="mt-0.5 font-mono text-[11px] text-slate-400">
                    {{ t('platformAdmin.siteDetail.metrics.regsShort', { count: ws.subscribedCount }) }}
                  </p>
                </div>
                <span class="shrink-0 font-mono text-[11px] tabular-nums text-slate-300">
                  {{ formatElapsedSince(ws.connectedAt, nowMs) }}
                </span>
              </div>
            </div>
            <div class="hidden overflow-x-auto lg:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.siteDetail.metrics.colUser') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.siteDetail.metrics.colClientId') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colSubscribedRegs') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colPollInterval') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.siteDetail.metrics.colConnected') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="ws in webviewSessions" :key="ws.clientId" class="hover:bg-slate-800/30">
                    <td class="max-w-[240px] px-4 py-2.5 font-mono text-slate-100 sm:px-5">
                      <span class="block truncate">{{ ws.userEmail || shortKey(ws.userId, 8, 4) }}</span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 font-mono text-slate-400" :title="ws.clientId">
                      {{ shortKey(ws.clientId, 8, 4) }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                      {{ ws.subscribedCount }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">
                      {{ ws.pollIntervalMs > 0 ? `${ws.pollIntervalMs} ms` : '-' }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300 sm:px-5">
                      {{ formatElapsedSince(ws.connectedAt, nowMs) }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>

        <!-- Live VNC Sessions -->
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
              <Monitor class="h-4 w-4 text-emerald-400" aria-hidden="true" />
              {{ t('platformAdmin.siteDetail.metrics.vncSessionsTitle') }}
            </h2>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">
              {{ t('platformAdmin.siteDetail.metrics.activeCount', { count: vncSessions.length }) }}
            </span>
          </div>

          <div v-if="!site.vncEnabled && vncSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.vncNotEnabled') }}
          </div>

          <div v-else-if="vncSessions.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.noVncSessions') }}
          </div>

          <div v-else>
            <div class="divide-y divide-slate-800/70 xl:hidden">
              <div v-for="sess in vncSessions" :key="sess.sessionId" class="flex items-center justify-between gap-2 p-3.5 text-xs">
                <div class="min-w-0">
                  <p class="truncate font-medium text-slate-100">{{ sess.targetName }}</p>
                  <p class="mt-0.5 truncate font-mono text-[11px] text-slate-400">
                    {{ sess.userEmail || shortKey(sess.userId, 8, 4) }}
                  </p>
                </div>
                <span class="shrink-0 font-mono text-[11px] tabular-nums text-slate-200">
                  {{ formatElapsedSince(sess.startedAt, nowMs) }}
                </span>
              </div>
            </div>
            <div class="hidden overflow-x-auto xl:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.siteDetail.metrics.colTarget') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.siteDetail.metrics.colUser') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colDuration') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colBrowserToTarget') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colTargetToBrowser') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.siteDetail.metrics.colLastActivity') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="sess in vncSessions" :key="sess.sessionId" class="hover:bg-slate-800/30">
                    <td class="px-4 py-2.5 sm:px-5">
                      <p class="font-medium text-slate-100">{{ sess.targetName }}</p>
                      <p class="font-mono text-[10px] text-slate-500">{{ shortKey(sess.sessionId, 8, 4) }}</p>
                    </td>
                    <td class="max-w-[220px] px-4 py-2.5 font-mono text-slate-200">
                      <span class="block truncate">{{ sess.userEmail || shortKey(sess.userId, 8, 4) }}</span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                      {{ formatElapsedSince(sess.startedAt, nowMs) }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-sky-300">
                      {{ formatBytes(sess.bytesIn) }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-emerald-300">
                      {{ formatBytes(sess.bytesOut) }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400 sm:px-5">
                      {{ t('platformAdmin.vpnPanel.agoDuration', { duration: formatElapsedSince(sess.lastActivityAt, nowMs) }) }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>

        <!-- WebView Devices -->
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="flex items-center gap-2 text-sm font-semibold text-white">
              <Gauge class="h-4 w-4 text-sky-400" aria-hidden="true" />
              {{ t('platformAdmin.siteDetail.metrics.webviewDevices') }}
            </h2>
            <span v-if="webview?.updatedAt" class="hidden font-mono text-[11px] tabular-nums text-slate-500 sm:inline">
              {{ t('platformAdmin.siteDetail.metrics.updatedAt', { time: formatDateTime(webview.updatedAt) }) }}
            </span>
          </div>

          <div v-if="!site.webviewEnabled && devices.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.webviewNotEnabled') }}
          </div>

          <div v-else-if="devices.length === 0" class="px-4 py-5 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.metrics.noDevicesReported') }}
          </div>

          <div v-else>
            <div class="divide-y divide-slate-800/70 xl:hidden">
              <div v-for="dev in devices" :key="dev.deviceId" class="space-y-2 p-4 text-xs">
                <div class="flex items-center justify-between gap-2">
                  <p class="font-medium text-white">{{ dev.name }}</p>
                  <span
                    class="rounded-full px-2 py-0.5 font-mono text-[10px] font-medium"
                    :class="
                      dev.healthy
                        ? 'bg-emerald-500/15 text-emerald-300'
                        : 'bg-amber-500/15 text-amber-300'
                    "
                  >
                    {{
                      dev.healthy
                        ? t('platformAdmin.siteDetail.metrics.healthyBadge')
                        : t('platformAdmin.siteDetail.metrics.backoffBadge', { count: dev.failures })
                    }}
                  </span>
                </div>
                <div class="grid grid-cols-2 gap-2 font-mono text-[11px] text-slate-400">
                  <div>
                    <span class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.pollLabel') }} </span>
                    <span class="text-slate-200">
                      {{ dev.inFlight ? t('platformAdmin.siteDetail.metrics.inFlight') : t('platformAdmin.siteDetail.metrics.idleLower') }}
                    </span>
                  </div>
                  <div>
                    <span class="text-slate-500">{{ t('platformAdmin.siteDetail.metrics.lastLabel') }} </span>
                    <span class="text-slate-200">
                      {{
                        dev.lastPolledAt
                          ? t('platformAdmin.vpnPanel.agoDuration', { duration: formatElapsedSince(dev.lastPolledAt, nowMs) })
                          : '-'
                      }}
                    </span>
                  </div>
                </div>
              </div>
            </div>

            <div class="hidden overflow-x-auto xl:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.siteDetail.metrics.colDevice') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.siteDetail.metrics.colHealth') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.siteDetail.metrics.colPollActivity') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colFailures') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.metrics.colLastPolled') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.siteDetail.metrics.colNextRetry') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="dev in devices" :key="dev.deviceId" class="hover:bg-slate-800/30">
                    <td class="px-4 py-2.5 sm:px-5">
                      <p class="font-medium text-slate-100">{{ dev.name }}</p>
                      <p class="font-mono text-[10px] text-slate-500">{{ dev.deviceId }}</p>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5">
                      <span
                        class="inline-flex rounded-full px-2 py-0.5 font-mono text-[10px] font-medium"
                        :class="
                          dev.healthy
                            ? 'bg-emerald-500/15 text-emerald-300'
                            : 'bg-amber-500/15 text-amber-300'
                        "
                      >
                        {{
                          dev.healthy
                            ? t('platformAdmin.siteDetail.metrics.healthyBadge')
                            : t('platformAdmin.siteDetail.metrics.backingOffBadge')
                        }}
                      </span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-300">
                      {{ dev.inFlight ? t('platformAdmin.siteDetail.metrics.polling') : t('platformAdmin.siteDetail.metrics.idle') }}
                    </td>
                    <td
                      class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums"
                      :class="dev.failures > 0 ? 'text-amber-300' : 'text-slate-400'"
                    >
                      {{ dev.failures }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">
                      {{ dev.lastPolledAt ? formatDateTime(dev.lastPolledAt) : '-' }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400 sm:px-5">
                      {{ dev.nextRetryAt ? formatDateTime(dev.nextRetryAt) : '-' }}
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
        </section>
      </div>

      <!-- Services tab -->
      <div v-else-if="activeTab === 'services'" class="space-y-4">
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.services.title') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.services.subtitle') }}
            </p>
          </div>
          <div class="divide-y divide-slate-800/70">
            <div
              v-for="svc in platformServices"
              :key="svc.key"
              class="flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-center sm:justify-between sm:px-5"
            >
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <p class="text-sm font-medium text-white">{{ svc.name }}</p>
                  <span
                    class="rounded-full px-2 py-0.5 font-mono text-[10px] font-medium uppercase"
                    :class="site[svc.key] ? 'bg-emerald-500/15 text-emerald-300' : 'bg-slate-800 text-slate-400'"
                  >
                    {{ site[svc.key] ? t('platformAdmin.subSiteDetail.services.enabled') : t('platformAdmin.subSiteDetail.services.disabled') }}
                  </span>
                </div>
                <p class="mt-1 text-xs text-slate-400">{{ svc.description }}</p>
              </div>
              <button
                type="button"
                :disabled="savingSettings"
                class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:h-9 sm:self-auto"
                :class="
                  site[svc.key]
                    ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                    : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                "
                @click="requestToggleService(svc)"
              >
                <Minus v-if="site[svc.key]" class="h-3.5 w-3.5" aria-hidden="true" />
                <Plus v-else class="h-3.5 w-3.5" aria-hidden="true" />
                {{ site[svc.key] ? t('platformAdmin.subSiteDetail.services.disableService') : t('platformAdmin.subSiteDetail.services.enableService') }}
              </button>
            </div>
          </div>
        </section>
      </div>

      <!-- WireGuard tab -->
      <div v-else-if="activeTab === 'wireguard'" class="space-y-5">
        <AdminSiteVpnPanel v-if="site.vpnMode === 'MANAGED'" :site-id="site.id" :site-limits="site.limits" />

        <template v-else>
          <section v-if="site.wireguard" class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.wireguard.metadataTitle') }}</h2>
              <p class="mt-0.5 text-xs text-slate-400">
                {{ t('platformAdmin.siteDetail.wireguard.metadataSubtitle') }}
              </p>
            </div>
            <RouterLink
              :to="`/admin/runners/${site.id}`"
              class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-8"
            >
              <Cpu class="h-3.5 w-3.5 text-indigo-400" aria-hidden="true" />
              {{ t('platformAdmin.siteDetail.wireguard.inspectTraffic') }}
            </RouterLink>
          </div>
          <dl class="grid gap-x-6 gap-y-4 text-xs sm:grid-cols-2 lg:grid-cols-3">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.remoteEndpoint') }}</dt>
              <dd class="mt-1 break-all font-mono text-slate-200">
                {{ site.wireguard.endpointHost }}:{{ site.wireguard.endpointPort }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.allowedLanSubnets') }}</dt>
              <dd class="mt-1 break-words font-mono text-slate-200">
                {{ site.wireguard.lanSubnets.join(', ') }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.mtuKeepalive') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">
                {{ site.wireguard.mtu || 1420 }} / {{ site.wireguard.persistentKeepalive }}s
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.peerPublicKey') }}</dt>
              <dd class="mt-1 flex items-center gap-1.5 font-mono text-slate-200">
                <span class="truncate" :title="site.wireguard.publicKey">{{ site.wireguard.publicKey }}</span>
                <button
                  type="button"
                  :title="t('platformAdmin.siteDetail.wireguard.peerPublicKey')"
                  :aria-label="t('platformAdmin.siteDetail.wireguard.peerPublicKey')"
                  class="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-7 sm:w-7"
                  @click="copyText(site.wireguard.publicKey)"
                >
                  <Check v-if="copiedKey === site.wireguard.publicKey" class="h-3.5 w-3.5 text-emerald-400" aria-hidden="true" />
                  <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.clientPublicKey') }}</dt>
              <dd class="mt-1 flex items-center gap-1.5 font-mono text-slate-200">
                <span class="truncate" :title="site.wireguard.clientPublicKey">{{ site.wireguard.clientPublicKey }}</span>
                <button
                  type="button"
                  :title="t('platformAdmin.siteDetail.wireguard.clientPublicKey')"
                  :aria-label="t('platformAdmin.siteDetail.wireguard.clientPublicKey')"
                  class="inline-flex h-9 w-9 shrink-0 items-center justify-center rounded-md text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-7 sm:w-7"
                  @click="copyText(site.wireguard.clientPublicKey)"
                >
                  <Check v-if="copiedKey === site.wireguard.clientPublicKey" class="h-3.5 w-3.5 text-emerald-400" aria-hidden="true" />
                  <Copy v-else class="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.wireguard.configFingerprint') }}</dt>
              <dd class="mt-1 truncate font-mono text-slate-200" :title="site.wireguard.confFingerprint">
                {{ shortKey(site.wireguard.confFingerprint, 16, 8) }}
              </dd>
            </div>
          </dl>
        </section>

        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.wireguard.rotateTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('platformAdmin.siteDetail.wireguard.rotateSubtitle') }}
          </p>
          <form class="mt-4 space-y-3" @submit.prevent="rotateSiteConf">
            <WireguardConfEditor
              v-model="wgConf"
              v-model:override-subnets="wgOverrideSubnets"
              :needs-narrowing="wgNeedsNarrowing"
              :warnings="wgWarnings"
            />
            <button
              type="submit"
              :disabled="rotatingWg || !wgConf.trim()"
              class="inline-flex h-10 items-center justify-center rounded-lg bg-sky-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-sky-400 disabled:opacity-50 sm:h-9"
            >
              {{ rotatingWg ? t('platformAdmin.siteDetail.wireguard.rotating') : t('platformAdmin.siteDetail.wireguard.rotateAction') }}
            </button>
          </form>
        </section>
        </template>
      </div>

      <!-- Sub-Sites tab -->
      <div v-else-if="activeTab === 'sub-sites'" class="space-y-4">
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex flex-col gap-3 border-b border-slate-800 px-4 py-3 sm:flex-row sm:items-center sm:justify-between sm:px-5">
            <div>
              <div class="flex flex-wrap items-center gap-2">
                <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.sites.subSitesTitle') }}</h2>
                <span
                  v-if="site.limits?.maxSubSites !== undefined"
                  class="rounded-md border px-2 py-0.5 font-mono text-[11px] tabular-nums"
                  :class="
                    subSites.length >= site.limits.maxSubSites
                      ? 'border-amber-500/40 bg-amber-500/15 text-amber-200'
                      : 'border-slate-700 bg-slate-950/70 text-slate-300'
                  "
                >
                  {{ t('platformAdmin.siteDetail.subSites.limitBadge', { used: subSites.length, max: site.limits.maxSubSites }) }}
                </span>
              </div>
              <p class="mt-0.5 text-xs text-slate-400">
                {{
                  site.limits?.maxSubSites === 0
                    ? t('platformAdmin.siteDetail.subSites.disabledNotice')
                    : t('platformAdmin.siteDetail.subSites.subtitle')
                }}
              </p>
            </div>
            <button
              type="button"
              :disabled="site.limits?.maxSubSites !== undefined && subSites.length >= site.limits.maxSubSites"
              class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:cursor-not-allowed disabled:opacity-40 sm:h-9"
              @click="openCreateSubSiteModal"
            >
              <Plus class="h-4 w-4" aria-hidden="true" />
              {{ t('platformAdmin.sites.createSubSite') }}
            </button>
          </div>

          <div v-if="loadingSubSites && !subSitesLoaded" aria-busy="true" class="divide-y divide-slate-800/70">
            <div v-for="idx in 2" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
              <div class="space-y-2">
                <div class="h-4 w-40 rounded bg-slate-800" />
                <div class="h-3 w-32 rounded bg-slate-800/70" />
              </div>
              <div class="h-7 w-24 rounded-lg bg-slate-800/70" />
            </div>
          </div>

          <div
            v-else-if="subSitesError && subSites.length === 0"
            role="alert"
            class="flex flex-col items-start justify-between gap-3 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
          >
            <span>{{ subSitesError }}</span>
            <button
              type="button"
              class="inline-flex h-10 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
              @click="loadSubSites"
            >
              {{ t('common.actions.retry') }}
            </button>
          </div>

          <div v-else-if="subSites.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.subSites.empty') }}
          </div>

          <div v-else>
            <!-- Mobile & Tablet Cards (< xl so 6-col table stays spacious) -->
            <div class="divide-y divide-slate-800/70 xl:hidden">
              <div v-for="p in subSitesPag.paginatedItems.value" :key="p.id" class="space-y-2.5 p-4 text-xs">
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0">
                    <RouterLink
                      :to="`/admin/sites/${site.id}/sub-sites/${p.id}`"
                      class="truncate text-sm font-semibold text-white transition hover:text-indigo-300"
                    >
                      {{ p.name }}
                    </RouterLink>
                    <p class="mt-0.5 truncate font-mono text-[11px] text-slate-500">{{ p.slug }}</p>
                  </div>
                  <StatusBadge :status="p.status" size="sm" class="shrink-0" />
                </div>
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
                    <template v-for="svc in platformServices" :key="svc.key">
                      <span v-if="p[svc.key]" class="rounded px-2 py-0.5 font-medium" :class="svc.badgeClass">
                        {{ svc.name }}
                      </span>
                    </template>
                    <span class="font-mono text-slate-400">
                      {{
                        t('platformAdmin.siteDetail.subSites.summaryCounts', {
                          endpoints: p.endpointCount,
                          members: p.memberCount,
                        })
                      }}
                    </span>
                  </div>
                  <RouterLink
                    :to="`/admin/sites/${site.id}/sub-sites/${p.id}`"
                    class="inline-flex h-10 shrink-0 items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3.5 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-8 sm:text-[11px]"
                  >
                    {{ t('platformAdmin.sites.manage') }}
                    <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                  </RouterLink>
                </div>
              </div>
            </div>

            <!-- Desktop Table (xl+) -->
            <div class="hidden overflow-x-auto xl:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.siteDetail.subSites.colSubSite') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.sites.table.status') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.siteDetail.tabs.services') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.subSiteDetail.tabs.endpoints') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.siteDetail.tabs.members') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.sites.table.actions') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="p in subSitesPag.paginatedItems.value" :key="p.id" class="hover:bg-slate-800/30">
                    <td class="max-w-[240px] px-4 py-2.5 sm:px-5">
                      <RouterLink
                        :to="`/admin/sites/${site.id}/sub-sites/${p.id}`"
                        class="block truncate font-medium text-white transition hover:text-indigo-300"
                        :title="p.name"
                      >
                        {{ p.name }}
                      </RouterLink>
                      <p class="truncate font-mono text-[11px] text-slate-500">{{ p.slug }}</p>
                    </td>
                    <td class="space-y-0.5 whitespace-nowrap px-4 py-2.5">
                      <StatusBadge :status="p.status" size="sm" />
                      <p class="font-mono text-[10px] text-slate-500">
                        {{ p.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
                      </p>
                    </td>
                    <td class="px-4 py-2.5 text-[11px]">
                      <div class="flex flex-wrap gap-1.5">
                        <template v-for="svc in platformServices" :key="svc.key">
                          <span v-if="p[svc.key]" class="rounded px-1.5 py-0.5 font-medium" :class="svc.badgeClass">
                            {{ svc.name }}
                          </span>
                        </template>
                        <span v-if="!platformServices.some((svc) => p[svc.key])" class="text-slate-500">
                          {{ t('platformAdmin.sites.none') }}
                        </span>
                      </div>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                      {{ p.endpointCount }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-200">
                      {{ p.memberCount }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right sm:px-5">
                      <RouterLink
                        :to="`/admin/sites/${site.id}/sub-sites/${p.id}`"
                        class="inline-flex h-8 items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
                      >
                        {{ t('platformAdmin.sites.manage') }}
                        <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                      </RouterLink>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>

          <TablePagination
            v-model:page="subSitesPag.page.value"
            v-model:page-size="subSitesPag.pageSize.value"
            :total-items="subSitesPag.totalItems.value"
          />
        </section>
      </div>

      <!-- Members tab -->
      <div v-else-if="activeTab === 'members'" class="space-y-5">
        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('platformAdmin.siteDetail.members.assignDesc') }}
          </p>
          <form class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center" @submit.prevent="addOrUpdateMember">
            <CustomSelect
              v-model="assignUserId"
              :options="userSelectOptions"
              :placeholder="t('platformAdmin.subSiteDetail.members.selectUserPlaceholder')"
              :aria-label="t('platformAdmin.subSiteDetail.members.selectUserAria')"
              class="w-full min-w-0 sm:flex-1"
              trigger-class="h-10"
            />
            <div class="flex items-center gap-2">
              <CustomSelect
                v-model="assignRole"
                :options="SITE_ROLE_OPTIONS"
                :aria-label="t('platformAdmin.siteDetail.members.siteRoleAria')"
                class="flex-1 sm:w-44 sm:flex-initial"
                trigger-class="h-10"
              />
              <button
                type="submit"
                :disabled="savingMember"
                class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
              >
                {{ t('platformAdmin.subSiteDetail.members.assignBtn') }}
              </button>
            </div>
          </form>
        </section>

        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignedTitle') }}</h2>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">
              {{ t('platformAdmin.sites.totalCount', { count: siteMembers.length }) }}
            </span>
          </div>

          <div v-if="loadingMembers && !membersLoaded" aria-busy="true" class="divide-y divide-slate-800/70">
            <div v-for="idx in 2" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
              <div class="space-y-2">
                <div class="h-4 w-44 rounded bg-slate-800" />
                <div class="h-3 w-24 rounded bg-slate-800/70" />
              </div>
              <div class="h-7 w-16 rounded-lg bg-slate-800/70" />
            </div>
          </div>

          <div v-else-if="siteMembers.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
            {{ t('platformAdmin.siteDetail.members.empty') }}
          </div>

          <div v-else>
            <!-- Mobile & Tablet Cards (< lg) -->
            <div class="divide-y divide-slate-800/70 lg:hidden">
              <div v-for="m in siteMembersPag.paginatedItems.value" :key="m.userId" class="flex items-center justify-between gap-3 p-3.5 text-xs">
                <div class="min-w-0">
                  <p class="truncate font-mono text-slate-100">{{ m.email }}</p>
                  <div class="mt-1 flex items-center gap-1.5">
                    <span
                      class="inline-flex rounded px-1.5 py-0.5 font-mono text-[10px] font-medium"
                      :class="
                        m.role === 'SITE_OPERATOR'
                          ? 'bg-indigo-500/15 text-indigo-300'
                          : 'bg-slate-800 text-slate-300'
                      "
                    >
                      {{ m.role }}
                    </span>
                  </div>
                </div>
                <button
                  type="button"
                  class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 sm:h-8 sm:text-[11px]"
                  @click="removeMember(m.userId)"
                >
                  {{ t('platformAdmin.sites.createSiteModal.remove') }}
                </button>
              </div>
            </div>

            <!-- Desktop Table (lg+) -->
            <div class="hidden overflow-x-auto lg:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.subSiteDetail.members.colEmail') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.subSiteDetail.members.colRole') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.subSiteDetail.members.colAccountStatus') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.subSiteDetail.members.colAssigned') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.sites.table.actions') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="m in siteMembersPag.paginatedItems.value" :key="m.userId" class="hover:bg-slate-800/30">
                    <td class="max-w-[260px] px-4 py-2.5 font-mono text-slate-100 sm:px-5">
                      <span class="block truncate" :title="m.email">{{ m.email }}</span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5">
                      <span
                        class="inline-flex rounded px-1.5 py-0.5 font-mono text-[10px] font-medium"
                        :class="
                          m.role === 'SITE_OPERATOR'
                            ? 'bg-indigo-500/15 text-indigo-300'
                            : 'bg-slate-800 text-slate-300'
                        "
                      >
                        {{ m.role }}
                      </span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 font-mono text-[11px] text-slate-400">{{ formatAccountStatus(m.status) }}</td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                      {{ formatDateTime(m.createdAt) }}
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right sm:px-5">
                      <button
                        type="button"
                        class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline"
                        @click="removeMember(m.userId)"
                      >
                        {{ t('platformAdmin.sites.createSiteModal.remove') }}
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
          <TablePagination
            v-model:page="siteMembersPag.page.value"
            v-model:page-size="siteMembersPag.pageSize.value"
            :total-items="siteMembersPag.totalItems.value"
          />
        </section>
      </div>

      <!-- Settings and lifecycle tab -->
      <div v-else-if="activeTab === 'settings'" class="space-y-5">
        <!-- General Info & Rename -->
        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 space-y-4">
          <div>
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.settings.generalTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.generalDesc') }}</p>
          </div>

          <form novalidate class="flex flex-col gap-2.5 sm:flex-row sm:items-end" @submit.prevent="saveSiteName">
            <div class="w-full sm:max-w-md sm:flex-1">
              <label for="site-edit-name" class="mb-1 block text-xs text-slate-400">
                {{ t('platformAdmin.sites.createSiteModal.siteName') }}
              </label>
              <input
                id="site-edit-name"
                v-model="editName"
                class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                :class="editNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                @blur="editNameTouched = true"
              />
              <p v-if="editNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editNameErr }}</p>
            </div>
            <button
              type="submit"
              :disabled="savingSettings"
              class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
            >
              {{ t('platformAdmin.siteDetail.settings.saveName') }}
            </button>
          </form>

          <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-3">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.siteDetail.settings.siteId') }}</dt>
              <dd class="mt-1 break-all font-mono text-slate-200">{{ site.id }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.slug') }}</dt>
              <dd class="mt-1 font-mono text-slate-200">{{ site.slug }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.createdAt') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(site.createdAt) }}</dd>
            </div>
          </dl>
        </section>

        <!-- Resource Limits -->
        <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div>
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.siteDetail.settings.limitsTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.limitsDesc') }}</p>
          </div>

          <form novalidate class="space-y-4" @submit.prevent="saveSiteLimits">
            <div class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
              <div>
                <label for="site-limit-routers" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.siteDetail.settings.limitsMaxRouters') }}
                </label>
                <input
                  id="site-limit-routers"
                  v-model="limitMaxRouters"
                  type="text"
                  inputmode="numeric"
                  :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultRoutersPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
                />
              </div>
              <div>
                <label for="site-limit-child-peers" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.siteDetail.settings.limitsMaxChildPeers') }}
                </label>
                <input
                  id="site-limit-child-peers"
                  v-model="limitMaxChildPeers"
                  type="text"
                  inputmode="numeric"
                  :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultChildPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
                />
              </div>
              <div>
                <label for="site-limit-vpn-users" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.siteDetail.settings.limitsMaxVpnUsers') }}
                </label>
                <input
                  id="site-limit-vpn-users"
                  v-model="limitMaxVpnUsers"
                  type="text"
                  inputmode="numeric"
                  :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultVpnUsersPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
                />
              </div>
              <div>
                <label for="site-limit-sub-sites" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.siteDetail.settings.limitsMaxSubSites') }}
                </label>
                <input
                  id="site-limit-sub-sites"
                  v-model="limitMaxSubSites"
                  type="text"
                  inputmode="numeric"
                  :placeholder="t('platformAdmin.siteDetail.settings.limitsUnlimitedPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
                />
              </div>
              <div>
                <label for="site-limit-devices" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.siteDetail.settings.limitsMaxDevices') }}
                </label>
                <input
                  id="site-limit-devices"
                  v-model="limitMaxDevices"
                  type="text"
                  inputmode="numeric"
                  :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultDevicesPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
                />
              </div>
              <div>
                <label for="site-limit-registers" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.siteDetail.settings.limitsMaxRegisters') }}
                </label>
                <input
                  id="site-limit-registers"
                  v-model="limitMaxRegisters"
                  type="text"
                  inputmode="numeric"
                  :placeholder="t('platformAdmin.siteDetail.settings.limitsDefaultRegistersPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
                />
              </div>
              <div>
                <p class="mb-1 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.limitsMinPollSec') }}</p>
                <CustomSelect
                  v-model="limitMinPollSec"
                  :options="limitPollOptions"
                  :aria-label="t('platformAdmin.siteDetail.settings.limitsMinPollSec')"
                  trigger-class="h-10"
                />
              </div>
              <div>
                <p class="mb-1 text-xs text-slate-400">{{ t('platformAdmin.siteDetail.settings.limitsMaxRetentionDays') }}</p>
                <CustomSelect
                  v-model="limitMaxRetentionDays"
                  :options="limitRetentionOptions"
                  :aria-label="t('platformAdmin.siteDetail.settings.limitsMaxRetentionDays')"
                  trigger-class="h-10"
                />
              </div>
              <div>
                <label for="site-limit-storage-mb" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.siteDetail.settings.limitsMaxStorageMb') }}
                </label>
                <input
                  id="site-limit-storage-mb"
                  v-model="limitMaxStorageMb"
                  type="text"
                  inputmode="numeric"
                  :placeholder="t('platformAdmin.siteDetail.settings.limitsUnlimitedPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-sm text-white placeholder:font-sans placeholder:text-slate-600 focus:border-indigo-500"
                />
              </div>
            </div>
            <div class="flex justify-end">
              <button
                type="submit"
                :disabled="savingLimits"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
              >
                {{ savingLimits ? t('platformAdmin.siteDetail.settings.limitsSaving') : t('platformAdmin.siteDetail.settings.limitsSave') }}
              </button>
            </div>
          </form>
        </section>

        <!-- Runner Activation / Deactivation -->
        <section class="flex flex-col gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-white">
              {{ site.isActive ? t('platformAdmin.siteDetail.settings.deactivateRunnerTitle') : t('platformAdmin.siteDetail.settings.activateRunnerTitle') }}
            </h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{
                site.isActive
                  ? t('platformAdmin.siteDetail.settings.deactivateRunnerCardDesc')
                  : t('platformAdmin.siteDetail.settings.activateRunnerCardDesc')
              }}
            </p>
          </div>
          <button
            type="button"
            :disabled="togglingActive"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:h-9 sm:self-auto"
            :class="
              site.isActive
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25'
                : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
            "
            @click="requestToggleSiteActive"
          >
            <Power class="h-3.5 w-3.5" aria-hidden="true" />
            {{ site.isActive ? t('platformAdmin.siteDetail.settings.deactivateSiteBtn') : t('platformAdmin.siteDetail.settings.activateSiteBtn') }}
          </button>
        </section>

        <!-- Danger Zone: Delete Site -->
        <section class="flex flex-col gap-3 rounded-xl border border-rose-500/30 bg-rose-500/5 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-rose-200">{{ t('platformAdmin.siteDetail.settings.deleteTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('platformAdmin.siteDetail.settings.deleteCardDesc') }}
            </p>
          </div>
          <button
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-rose-500/40 bg-rose-500/15 px-3.5 text-xs font-semibold text-rose-200 transition hover:bg-rose-500/25 sm:h-9 sm:self-auto"
            @click="showDeleteModal = true"
          >
            <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
            {{ t('platformAdmin.siteDetail.settings.deleteTitle') }}
          </button>
        </section>
      </div>
    </template>

    <ConfirmActionModal
      :open="pendingConfirm !== null"
      :title="pendingConfirm?.title || ''"
      :item-name="pendingConfirm?.itemName"
      :description="pendingConfirm?.description || ''"
      :confirm-label="pendingConfirm?.confirmLabel"
      :tone="pendingConfirm?.tone"
      :busy="confirmingAction"
      @close="pendingConfirm = null"
      @confirm="executePendingConfirm"
    />

    <DeleteConfirmModal
      :open="showDeleteModal"
      :title="t('platformAdmin.siteDetail.settings.deleteTitle')"
      :item-name="site?.name || ''"
      :description="t('platformAdmin.siteDetail.settings.deleteModalDesc')"
      :confirm-label="t('platformAdmin.siteDetail.settings.deleteTitle')"
      :require-confirm-text="site?.slug || ''"
      :confirm-input-label="t('platformAdmin.siteDetail.settings.deleteConfirmInputLabel')"
      @close="showDeleteModal = false"
      @confirm="confirmDeleteSite"
    />

    <!-- Create Sub-Site Modal -->
    <Teleport to="body">
      <div
        v-if="showCreateSubSite && site"
        class="safe-top safe-bottom safe-x fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-xs"
        @click.self="showCreateSubSite = false"
      >
        <div class="w-full max-w-lg px-4 py-4">
          <div
            ref="createSubSiteModalRef"
            role="dialog"
            aria-modal="true"
            aria-labelledby="site-create-subsite-title"
            class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          >
            <div class="flex shrink-0 items-start justify-between gap-2 border-b border-slate-800 px-5 py-4 sm:px-6">
              <div class="min-w-0">
                <h2 id="site-create-subsite-title" class="text-base font-semibold text-white">
                  {{ t('platformAdmin.sites.createSubSiteModal.title') }}
                </h2>
                <p class="mt-0.5 text-xs text-slate-400">
                  <i18n-t keypath="platformAdmin.siteDetail.subSites.parentSiteLabel" tag="span">
                    <template #name>
                      <span class="font-medium text-slate-200">{{ site.name }}</span>
                    </template>
                  </i18n-t>
                </p>
              </div>
              <button
                type="button"
                :aria-label="t('common.actions.closeModal')"
                class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
                @click="showCreateSubSite = false"
              >
                <X class="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="createSubSite">
              <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6">
                <div>
                  <label for="site-subsite-name" class="mb-1 block text-xs text-slate-400">
                    {{ t('platformAdmin.sites.createSubSiteModal.subSiteName') }}
                  </label>
                  <input
                    id="site-subsite-name"
                    ref="createSubSiteNameInput"
                    v-model="newSubSiteName"
                    :placeholder="t('platformAdmin.sites.createSubSiteModal.subSiteNamePlaceholder')"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white sm:h-9"
                    :class="newSubSiteNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  />
                  <p v-if="newSubSiteNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ newSubSiteNameErr }}</p>
                </div>

                <div>
                  <label for="site-subsite-desc" class="mb-1 block text-xs text-slate-400">
                    {{ t('platformAdmin.sites.createSubSiteModal.descriptionOptional') }}
                  </label>
                  <input
                    id="site-subsite-desc"
                    v-model="newSubSiteDesc"
                    :placeholder="t('platformAdmin.sites.createSubSiteModal.descriptionPlaceholder')"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white sm:h-9"
                    :class="newSubSiteDescErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  />
                  <p v-if="newSubSiteDescErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ newSubSiteDescErr }}</p>
                </div>

                <div class="space-y-2 border-t border-slate-800/80 pt-3.5">
                  <p class="text-xs font-medium uppercase tracking-wider text-slate-400">
                    {{ t('platformAdmin.sites.createSubSiteModal.subSiteServices') }}
                  </p>
                  <div class="divide-y divide-slate-800/80">
                    <div
                      v-for="svc in platformServices"
                      :key="svc.key"
                      class="flex items-center justify-between gap-3 py-2.5"
                    >
                      <div class="min-w-0">
                        <div class="flex flex-wrap items-center gap-1.5">
                          <p class="text-xs font-medium text-white">{{ svc.name }}</p>
                          <span
                            v-if="!site[svc.key]"
                            class="rounded bg-amber-500/15 px-1.5 py-0.5 font-mono text-[10px] text-amber-300"
                          >
                            {{ t('platformAdmin.sites.createSubSiteModal.disabledOnParent') }}
                          </span>
                        </div>
                        <p class="text-[11px] text-slate-400">{{ svc.description }}</p>
                      </div>
                      <button
                        type="button"
                        :disabled="!site[svc.key]"
                        class="inline-flex h-9 shrink-0 items-center gap-1 rounded-md border px-3 text-[11px] font-medium transition disabled:cursor-not-allowed disabled:opacity-40 sm:h-8"
                        :class="
                          site[svc.key] && newSubSiteServices[svc.key]
                            ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                            : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                        "
                        @click="toggleNewSubSiteService(svc.key)"
                      >
                        <Minus v-if="site[svc.key] && newSubSiteServices[svc.key]" class="h-3 w-3" aria-hidden="true" />
                        <Plus v-else class="h-3 w-3" aria-hidden="true" />
                        {{ site[svc.key] && newSubSiteServices[svc.key] ? t('platformAdmin.sites.createSiteModal.remove') : t('platformAdmin.sites.createSiteModal.add') }}
                      </button>
                    </div>
                  </div>
                </div>

                <label class="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-200">
                  <input v-model="newSubSiteActive" type="checkbox" class="h-4 w-4 rounded border-slate-600 bg-slate-950 accent-indigo-500" />
                  {{ t('platformAdmin.sites.createSubSiteModal.activateImmediately') }}
                </label>
              </div>

              <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5 sm:px-6">
                <button
                  type="button"
                  class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 transition hover:bg-slate-800 sm:h-9"
                  @click="showCreateSubSite = false"
                >
                  {{ t('common.actions.cancel') }}
                </button>
                <button
                  type="submit"
                  :disabled="creatingSubSite"
                  class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
                >
                  {{ creatingSubSite ? t('platformAdmin.sites.createSubSiteModal.creating') : t('platformAdmin.sites.createSubSite') }}
                </button>
              </div>
            </form>
          </div>
        </div>
      </div>
    </Teleport>
  </div>
</template>
