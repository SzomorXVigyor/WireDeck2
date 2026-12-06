<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import {
  AlertTriangle,
  ArrowLeft,
  ExternalLink,
  Layers,
  Minus,
  Plus,
  Power,
  RefreshCw,
  Settings,
  ShieldCheck,
  SlidersHorizontal,
  Trash2,
  Users,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import { useSiteStore } from '../../stores/sites'
import { formatBytes, formatDateTime } from '../../utils/format'
import { isValidIPv4, validateOptionalText, validateRequiredText } from '../../utils/validation'
import type { PortalDetail, SiteVpnDetails, User, VpnPeer } from '../../types/iam'
import StatusBadge from '../../components/StatusBadge.vue'
import ConfirmActionModal from '../../components/ConfirmActionModal.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

type SubSiteTab = 'services' | 'endpoints' | 'members' | 'settings'
type ServiceKey = 'vncEnabled' | 'webviewEnabled'

interface PlatformServiceDef {
  key: ServiceKey
  parentKey: 'parentVncEnabled' | 'parentWebviewEnabled'
  name: string
  description: string
  badgeClass: string
}

const PLATFORM_SERVICES: PlatformServiceDef[] = [
  {
    key: 'vncEnabled',
    parentKey: 'parentVncEnabled',
    name: 'WebVNC',
    description: 'Browser remote VNC access scoped strictly to attached endpoints',
    badgeClass: 'bg-emerald-500/15 text-emerald-300',
  },
  {
    key: 'webviewEnabled',
    parentKey: 'parentWebviewEnabled',
    name: 'WebView',
    description: 'Modbus dashboards, controls, TimescaleDB history, and alarms for attached endpoints',
    badgeClass: 'bg-sky-500/15 text-sky-300',
  },
]

const TABS: { id: SubSiteTab; label: string; icon: typeof Layers }[] = [
  { id: 'services', label: 'Services', icon: Layers },
  { id: 'endpoints', label: 'VPN Endpoints', icon: ShieldCheck },
  { id: 'members', label: 'Members', icon: Users },
  { id: 'settings', label: 'Settings', icon: Settings },
]

const route = useRoute()
const router = useRouter()
const toast = useToastStore()
const siteStore = useSiteStore()

const siteId = computed(() => String(route.params.siteId || ''))
const portalId = computed(() => String(route.params.portalId || ''))

function parseTab(val: unknown): SubSiteTab {
  const s = typeof val === 'string' ? val : ''
  if (s === 'endpoints' || s === 'members' || s === 'settings') return s
  return 'services'
}

const activeTab = ref<SubSiteTab>(parseTab(route.query.tab))

function setTab(tab: SubSiteTab) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
  if (tab === 'endpoints' && portal.value?.parentVpnMode === 'MANAGED' && !vpnLoaded.value) {
    void loadParentVpnPeers()
  }
  if (tab === 'members' && !usersLoaded.value) {
    void loadUsers()
  }
}

watch(
  () => route.query.tab,
  (q) => {
    const next = parseTab(q)
    if (next !== activeTab.value) {
      activeTab.value = next
      if (next === 'endpoints' && portal.value?.parentVpnMode === 'MANAGED' && !vpnLoaded.value) {
        void loadParentVpnPeers()
      }
      if (next === 'members' && !usersLoaded.value) {
        void loadUsers()
      }
    }
  },
)

// Core portal state
const portal = ref<PortalDetail | null>(null)
const loading = ref(true)
const loadError = ref<string | null>(null)

// Managed VPN peers state (only used when parentVpnMode === 'MANAGED')
const vpnPeers = ref<VpnPeer[]>([])
const vpnLoaded = ref(false)
const loadingVpn = ref(false)
const vpnLoadError = ref<string | null>(null)
const selectedPeerId = ref('')

// External manual IP/CIDR state (only used when parentVpnMode !== 'MANAGED')
const newCidr = ref('')
const newCidrLabel = ref('')
const cidrSubmitted = ref(false)
const savingEndpoints = ref(false)

// Members state
const users = ref<User[]>([])
const usersLoaded = ref(false)
const assignUserEmail = ref('')
const savingMember = ref(false)

// Settings state
const editName = ref('')
const editDescription = ref('')
const editSubmitted = ref(false)
const editTouched = ref(false)
const savingSettings = ref(false)
const togglingActive = ref(false)
const showDeleteModal = ref(false)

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

const membersList = computed(() => portal.value?.members ?? [])
const membersPag = usePagination(membersList)

const headerTitle = computed(() => {
  if (!portal.value) return 'Sub-Site'
  return portal.value.parentSiteName
    ? `${portal.value.parentSiteName} / ${portal.value.name}`
    : portal.value.name
})

const eligiblePeers = computed(() =>
  vpnPeers.value.filter((p) => p.peerType === 'SITE' || p.peerType === 'MANAGEMENT'),
)

const attachedPeerIds = computed(() => {
  const set = new Set<string>()
  for (const ep of portal.value?.endpoints ?? []) {
    if (ep.vpnPeerId) set.add(ep.vpnPeerId)
  }
  return set
})

const unattachedPeerOptions = computed<SelectOption<string>[]>(() =>
  eligiblePeers.value
    .filter((p) => !attachedPeerIds.value.has(p.id))
    .map((p) => ({
      value: p.id,
      label: `${p.name} (${p.assignedIp}) - ${p.peerType}`,
    })),
)

const peerById = computed(() => {
  const map = new Map<string, VpnPeer>()
  for (const p of vpnPeers.value) map.set(p.id, p)
  return map
})

const assignedEmailsSet = computed(() => {
  const set = new Set<string>()
  for (const m of membersList.value) set.add(m.email.toLowerCase())
  return set
})

const userSelectOptions = computed<SelectOption<string>[]>(() =>
  users.value
    .filter((u) => !u.isPlatformAdmin && !assignedEmailsSet.value.has(u.email.toLowerCase()))
    .map((u) => ({ value: u.email, label: u.email })),
)

const editNameErr = computed(() =>
  editSubmitted.value || editTouched.value
    ? validateRequiredText(editName.value, 'Sub-site name', { min: 1, max: 120 })
    : null,
)

const editDescErr = computed(() =>
  editSubmitted.value || editTouched.value
    ? validateOptionalText(editDescription.value, 'Description', 500)
    : null,
)

function ipv4ToInt(ip: string): number {
  const parts = ip.split('.').map(Number)
  return (((parts[0]! << 24) | (parts[1]! << 16) | (parts[2]! << 8) | parts[3]!) >>> 0)
}

function intToIpv4(n: number): string {
  return [(n >>> 24) & 255, (n >>> 16) & 255, (n >>> 8) & 255, n & 255].join('.')
}

const cidrPlaceholder = computed(() => {
  const subnets = portal.value?.parentLanSubnets ?? []
  for (const raw of subnets) {
    const trimmed = raw.trim()
    const [ip, prefixStr, extra] = trimmed.split('/')
    if (!ip || extra !== undefined || !isValidIPv4(ip)) continue
    if (prefixStr === undefined) return ip
    if (!/^\d{1,2}$/.test(prefixStr)) continue
    const prefix = Number(prefixStr)
    if (prefix < 0 || prefix > 32) continue
    const mask = prefix === 0 ? 0 : (~0 << (32 - prefix)) >>> 0
    const net = (ipv4ToInt(ip) & mask) >>> 0
    const normalizedCidr = `${intToIpv4(net)}/${prefix}`
    if (prefix === 32) return intToIpv4(net)
    if (prefix === 31) return `${intToIpv4(net)} or ${normalizedCidr}`
    return `${intToIpv4((net + 1) >>> 0)} or ${normalizedCidr}`
  }
  return '192.168.10.1 or 192.168.10.0/24'
})

function validateSingleIpv4OrCidr(val: string): string | null {
  const raw = val.trim()
  if (!raw) return `Enter an IPv4 address or CIDR (e.g. ${cidrPlaceholder.value}).`
  if (raw.includes('/')) {
    const [ip, prefixStr, extra] = raw.split('/')
    if (!ip || !prefixStr || extra !== undefined || !isValidIPv4(ip)) {
      return `"${raw}" is not a valid IPv4 CIDR.`
    }
    if (!/^\d{1,2}$/.test(prefixStr)) {
      return `Invalid prefix length in "${raw}".`
    }
    const prefix = Number(prefixStr)
    if (prefix < 0 || prefix > 32) return `IPv4 prefix must be between 0 and 32.`
    return null
  }
  if (!isValidIPv4(raw)) {
    return `"${raw}" must be a valid IPv4 address or CIDR.`
  }
  return null
}

const newCidrErr = computed(() =>
  cidrSubmitted.value ? validateSingleIpv4OrCidr(newCidr.value) : null,
)

async function loadPortal() {
  if (!siteId.value || !portalId.value) return
  loading.value = true
  loadError.value = null
  try {
    const res = await apiRequest<PortalDetail>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}`,
    )
    portal.value = res
    if (!editTouched.value) {
      editName.value = res.name
      editDescription.value = res.description || ''
    }
    if (activeTab.value === 'endpoints' && res.parentVpnMode === 'MANAGED' && !vpnLoaded.value) {
      void loadParentVpnPeers()
    }
    if (activeTab.value === 'members' && !usersLoaded.value) {
      void loadUsers()
    }
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : 'Failed to load sub-site'
    toast.error(err, 'Failed to load sub-site')
  } finally {
    loading.value = false
  }
}

async function loadParentVpnPeers() {
  if (!siteId.value) return
  loadingVpn.value = true
  vpnLoadError.value = null
  try {
    const res = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${siteId.value}/vpn`)
    vpnPeers.value = res.peers || []
    vpnLoaded.value = true
  } catch (err) {
    vpnLoadError.value = err instanceof Error ? err.message : 'Failed to load parent VPN endpoints'
  } finally {
    loadingVpn.value = false
  }
}

async function loadUsers() {
  try {
    const res = await apiRequest<{ users: User[] }>('/api/v1/iam/admin/users')
    users.value = res.users || []
    usersLoaded.value = true
  } catch (err) {
    toast.error(err, 'Failed to load platform users')
  }
}

function requestToggleService(svc: PlatformServiceDef) {
  if (!portal.value || savingSettings.value) return
  if (!portal.value[svc.parentKey] && !portal.value[svc.key]) return
  const enabling = !portal.value[svc.key]
  pendingConfirm.value = {
    title: enabling ? `Enable ${svc.name}` : `Disable ${svc.name}`,
    itemName: `${headerTitle.value} (${svc.name})`,
    description: enabling
      ? `Enable ${svc.name} on this sub-site so authorized users can access it.`
      : `Disable ${svc.name} on this sub-site. Active ${svc.name} sessions for this sub-site will be disconnected.`,
    confirmLabel: enabling ? `Enable ${svc.name}` : `Disable ${svc.name}`,
    tone: enabling ? 'success' : 'warning',
    run: () => toggleService(svc.key),
  }
}

async function toggleService(key: ServiceKey) {
  if (!portal.value || savingSettings.value) return
  savingSettings.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          [key]: !portal.value[key],
        }),
      },
    )
    portal.value = updated
    toast.success(`Updated services for "${updated.name}".`)
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, 'Failed to update sub-site services')
  } finally {
    savingSettings.value = false
  }
}

async function persistEndpoints(
  endpointsPayload: Array<{ vpnPeerId?: string; cidr?: string; label?: string }>,
  successMsg: string,
) {
  if (!portal.value || savingEndpoints.value) return
  savingEndpoints.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}/endpoints`,
      {
        method: 'PUT',
        body: JSON.stringify({ endpoints: endpointsPayload }),
      },
    )
    portal.value = updated
    toast.success(successMsg)
    if (updated.warnings?.length) {
      toast.warning(updated.warnings.join(' '))
    }
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, 'Failed to update attached endpoints')
  } finally {
    savingEndpoints.value = false
  }
}

async function attachManagedPeer() {
  if (!portal.value || !selectedPeerId.value || savingEndpoints.value) return
  const peer = peerById.value.get(selectedPeerId.value)
  if (!peer) return
  const next = [
    ...portal.value.endpoints
      .filter((ep) => Boolean(ep.vpnPeerId))
      .map((ep) => ({ vpnPeerId: ep.vpnPeerId, label: ep.label })),
    { vpnPeerId: peer.id, label: peer.name },
  ]
  selectedPeerId.value = ''
  await persistEndpoints(next, `Attached VPN endpoint "${peer.name}".`)
}

async function removeManagedPeer(endpointId: string, label: string) {
  if (!portal.value || savingEndpoints.value) return
  const next = portal.value.endpoints
    .filter((ep) => ep.id !== endpointId && Boolean(ep.vpnPeerId))
    .map((ep) => ({ vpnPeerId: ep.vpnPeerId, label: ep.label }))
  await persistEndpoints(next, `Detached VPN endpoint "${label}".`)
}

async function addManualCidr() {
  if (!portal.value || savingEndpoints.value) return
  cidrSubmitted.value = true
  const err = validateSingleIpv4OrCidr(newCidr.value)
  if (err) {
    toast.error(err, 'Validation Error')
    return
  }
  const cidrVal = newCidr.value.trim()
  const labelVal = newCidrLabel.value.trim()
  const next = [
    ...portal.value.endpoints.map((ep) => ({ cidr: ep.cidr, label: ep.label })),
    { cidr: cidrVal, label: labelVal || cidrVal },
  ]
  await persistEndpoints(next, `Added endpoint "${cidrVal}".`)
  newCidr.value = ''
  newCidrLabel.value = ''
  cidrSubmitted.value = false
}

async function removeManualCidr(endpointId: string, cidr: string) {
  if (!portal.value || savingEndpoints.value) return
  const next = portal.value.endpoints
    .filter((ep) => ep.id !== endpointId)
    .map((ep) => ({ cidr: ep.cidr, label: ep.label }))
  await persistEndpoints(next, `Removed endpoint "${cidr}".`)
}

async function assignExistingUser() {
  if (!portal.value || savingMember.value) return
  if (!assignUserEmail.value) {
    toast.error('Please select a user to assign.', 'Validation Error')
    return
  }
  savingMember.value = true
  try {
    await apiRequest(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}/members/invite`,
      {
        method: 'POST',
        body: JSON.stringify({ email: assignUserEmail.value }),
      },
    )
    assignUserEmail.value = ''
    toast.success('Assigned site member.')
    await loadPortal()
  } catch (err) {
    toast.error(err, 'Failed to assign member')
  } finally {
    savingMember.value = false
  }
}

async function removeMember(userId: string) {
  try {
    await apiRequest(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}/members/${userId}`,
      { method: 'DELETE' },
    )
    toast.success('Removed site member.')
    await loadPortal()
  } catch (err) {
    toast.error(err, 'Failed to remove member')
  }
}

async function saveGeneralSettings() {
  if (!portal.value || savingSettings.value) return
  editSubmitted.value = true
  const nErr = validateRequiredText(editName.value, 'Sub-site name', { min: 1, max: 120 })
  const dErr = validateOptionalText(editDescription.value, 'Description', 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || 'Validation Error', 'Validation Error')
    return
  }
  savingSettings.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          name: editName.value.trim(),
          description: editDescription.value.trim(),
        }),
      },
    )
    portal.value = updated
    editName.value = updated.name
    editDescription.value = updated.description || ''
    editTouched.value = false
    toast.success(`Saved settings for "${updated.name}".`)
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, 'Failed to save sub-site settings')
  } finally {
    savingSettings.value = false
  }
}

function requestToggleActive() {
  if (!portal.value || togglingActive.value) return
  const activating = !portal.value.isActive
  pendingConfirm.value = {
    title: activating ? 'Activate Sub-Site' : 'Deactivate Sub-Site',
    itemName: headerTitle.value,
    description: activating
      ? 'Restores access for assigned sub-site members and re-enables its WireRelay token.'
      : 'Immediately revokes active sessions and blocks member access while preserving sub-site configuration.',
    confirmLabel: activating ? 'Activate Sub-Site' : 'Deactivate Sub-Site',
    tone: activating ? 'success' : 'warning',
    run: toggleActive,
  }
}

async function toggleActive() {
  if (!portal.value || togglingActive.value) return
  const cur = portal.value
  togglingActive.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${portalId.value}`,
      {
        method: 'PATCH',
        body: JSON.stringify({ isActive: !cur.isActive }),
      },
    )
    portal.value = updated
    toast.success(`${cur.isActive ? 'Deactivated' : 'Activated'} sub-site "${cur.name}".`)
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, 'Failed to update sub-site state')
  } finally {
    togglingActive.value = false
  }
}

async function confirmDeletePortal() {
  const cur = portal.value
  showDeleteModal.value = false
  if (!cur) return
  try {
    const res = await apiRequest<{ warnings?: string[] }>(
      `/api/v1/iam/admin/sites/${siteId.value}/portals/${cur.id}`,
      { method: 'DELETE' },
    )
    toast.success(`Deleted sub-site "${cur.name}".`)
    if (res?.warnings?.length) {
      toast.warning(res.warnings.join(' '))
    }
    void siteStore.fetchSites()
    await router.push(`/admin/sites/${siteId.value}?tab=sub-sites`)
  } catch (err) {
    toast.error(err, 'Failed to delete sub-site')
  }
}

watch([siteId, portalId], () => {
  portal.value = null
  vpnLoaded.value = false
  vpnPeers.value = []
  editTouched.value = false
  editSubmitted.value = false
  void loadPortal()
})

onMounted(() => {
  void loadPortal()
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
            Sites & Onboarding
          </RouterLink>
          <span class="text-slate-600">/</span>
          <RouterLink
            :to="`/admin/sites/${siteId}?tab=sub-sites`"
            class="truncate text-slate-300 transition hover:text-white"
          >
            {{ portal?.parentSiteName || 'Parent Site' }}
          </RouterLink>
          <span class="text-slate-600">/</span>
          <span class="truncate font-mono text-slate-300">{{ portal?.slug || portalId }}</span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
            {{ headerTitle }}
          </h1>
          <StatusBadge v-if="portal" :status="portal.status" size="sm" />
          <span
            v-if="portal"
            class="hidden rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300 sm:inline-flex"
          >
            {{ portal.isActive ? 'ACTIVE' : 'STOPPED' }}
          </span>
          <span
            v-if="portal?.webviewEnabled"
            class="hidden rounded bg-sky-500/15 px-1.5 py-0.5 text-[11px] font-medium text-sky-300 sm:inline-flex"
          >
            WebView
          </span>
          <span
            v-if="portal?.vncEnabled"
            class="hidden rounded bg-emerald-500/15 px-1.5 py-0.5 text-[11px] font-medium text-emerald-300 sm:inline-flex"
          >
            WebVNC
          </span>
        </div>
      </div>

      <div v-if="portal" class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <RouterLink
          :to="`/sites/${portal.id}/manage/members`"
          class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25"
        >
          <SlidersHorizontal class="h-3.5 w-3.5" />
          Manage Site
        </RouterLink>
        <RouterLink
          :to="`/sites/${portal.id}/overview`"
          class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
        >
          <ExternalLink class="h-3.5 w-3.5" />
          Operator View
        </RouterLink>
      </div>
    </div>

    <!-- Common Site Sub-Page Tabs -->
    <div class="no-scrollbar overflow-x-auto border-b border-slate-800">
      <div role="tablist" aria-label="Sub-site management sections" class="flex min-w-max items-center gap-1">
        <button
          v-for="tab in TABS"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          class="inline-flex items-center gap-1.5 border-b-2 px-3.5 py-2.5 text-xs font-medium transition"
          :class="
            activeTab === tab.id
              ? 'border-indigo-400 text-white'
              : 'border-transparent text-slate-400 hover:border-slate-700 hover:text-slate-200'
          "
          @click="setTab(tab.id)"
        >
          <component :is="tab.icon" class="h-3.5 w-3.5" />
          {{ tab.label }}
        </button>
      </div>
    </div>

    <!-- Loading skeleton -->
    <div v-if="loading && !portal" class="space-y-4">
      <div class="h-24 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    </div>

    <!-- Load error -->
    <div
      v-else-if="loadError && !portal"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-start gap-2.5">
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
        <div>
          <p class="font-semibold text-rose-100">Unable to load sub-site</p>
          <p class="mt-0.5 text-rose-300">{{ loadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/20 px-3 text-xs font-medium text-rose-100 hover:bg-rose-500/30"
        @click="loadPortal"
      >
        Retry
      </button>
    </div>

    <template v-else-if="portal">
      <!-- Services tab -->
      <div v-if="activeTab === 'services'" class="space-y-4">
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="text-sm font-semibold text-white">Attached Sub-Site Services</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              Enable or disable platform services for this sub-site. Services cannot exceed what is enabled on the parent site.
            </p>
          </div>
          <div class="divide-y divide-slate-800/70">
            <div
              v-for="svc in PLATFORM_SERVICES"
              :key="svc.key"
              class="flex flex-col gap-3 px-4 py-4 sm:flex-row sm:items-center sm:justify-between sm:px-5"
            >
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <p class="text-sm font-medium text-white">{{ svc.name }}</p>
                  <span
                    class="rounded-full px-2 py-0.5 font-mono text-[10px] font-medium uppercase"
                    :class="portal[svc.key] ? 'bg-emerald-500/15 text-emerald-300' : 'bg-slate-800 text-slate-400'"
                  >
                    {{ portal[svc.key] ? 'Enabled' : 'Disabled' }}
                  </span>
                  <span
                    v-if="!portal[svc.parentKey]"
                    class="rounded-full bg-amber-500/15 px-2 py-0.5 font-mono text-[10px] font-medium text-amber-300"
                  >
                    Disabled on parent site
                  </span>
                </div>
                <p class="mt-1 text-xs text-slate-400">{{ svc.description }}</p>
              </div>
              <button
                type="button"
                :disabled="savingSettings || (!portal[svc.parentKey] && !portal[svc.key])"
                class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:cursor-not-allowed disabled:opacity-50 sm:self-auto"
                :class="
                  portal[svc.key]
                    ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                    : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                "
                @click="requestToggleService(svc)"
              >
                <Minus v-if="portal[svc.key]" class="h-3.5 w-3.5" />
                <Plus v-else class="h-3.5 w-3.5" />
                {{ portal[svc.key] ? 'Disable Service' : 'Enable Service' }}
              </button>
            </div>
          </div>
        </section>
      </div>

      <!-- VPN Endpoints tab -->
      <div v-else-if="activeTab === 'endpoints'" class="space-y-5">
        <!-- Live WireRelay token enforcement summary -->
        <section v-if="portal.tokenStats" class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="grid grid-cols-2 lg:grid-cols-4 lg:divide-x lg:divide-slate-800/80">
            <div class="p-3.5 sm:p-4">
              <p class="text-[11px] text-slate-400">Active Streams</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
                {{ portal.tokenStats.activeStreams }}
              </p>
            </div>
            <div class="border-l border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0">
              <p class="text-[11px] text-slate-400">Traffic Received</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-emerald-300">
                {{ formatBytes(portal.tokenStats.rxBytes) }}
              </p>
            </div>
            <div class="border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-t-0">
              <p class="text-[11px] text-slate-400">Traffic Sent</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-sky-300">
                {{ formatBytes(portal.tokenStats.txBytes) }}
              </p>
            </div>
            <div class="border-l border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0 lg:border-t-0">
              <p class="text-[11px] text-slate-400">Blocked Out-of-Scope Dials</p>
              <p
                class="mt-1 font-mono text-base font-semibold tabular-nums"
                :class="portal.tokenStats.deniedDialsTotal > 0 ? 'text-amber-300' : 'text-slate-300'"
              >
                {{ portal.tokenStats.deniedDialsTotal }}
              </p>
            </div>
          </div>
        </section>

        <!-- MANAGED VPN parent site: ONLY show VPN endpoint attach list (NO manual IP/CIDR field) -->
        <template v-if="portal.parentVpnMode === 'MANAGED'">
          <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 class="text-sm font-semibold text-white">Attach VPN Endpoint</h2>
                <p class="mt-0.5 text-xs text-slate-400">
                  Select SITE or MANAGEMENT VPN endpoints from the parent site's managed WireGuard server. WireRelay enforces this exact IP allowlist on every dial.
                </p>
              </div>
              <button
                type="button"
                class="inline-flex h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
                :disabled="loadingVpn"
                @click="loadParentVpnPeers"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingVpn }" />
                Refresh Peers
              </button>
            </div>

            <div
              v-if="vpnLoadError"
              class="mt-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
            >
              {{ vpnLoadError }}
            </div>

            <div
              v-else-if="vpnLoaded && eligiblePeers.length === 0"
              class="mt-4 rounded-lg border border-slate-800 bg-slate-950/60 p-4 text-xs text-slate-400"
            >
              <p>No SITE or MANAGEMENT VPN endpoints exist on the parent site yet.</p>
              <RouterLink
                :to="`/admin/sites/${siteId}?tab=wireguard`"
                class="mt-2 inline-flex items-center gap-1 font-medium text-indigo-300 hover:text-indigo-200 hover:underline"
              >
                Create VPN endpoints on parent site
              </RouterLink>
            </div>

            <form
              v-else
              class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center"
              @submit.prevent="attachManagedPeer"
            >
              <CustomSelect
                v-model="selectedPeerId"
                :options="unattachedPeerOptions"
                :disabled="loadingVpn || unattachedPeerOptions.length === 0"
                :placeholder="
                  loadingVpn
                    ? 'Loading VPN endpoints...'
                    : unattachedPeerOptions.length === 0
                      ? 'All eligible VPN endpoints are already attached'
                      : 'Select VPN endpoint to attach...'
                "
                aria-label="Select VPN endpoint"
                class="w-full min-w-0 sm:flex-1"
                trigger-class="h-10"
              />
              <button
                type="submit"
                :disabled="savingEndpoints || !selectedPeerId"
                class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:opacity-50"
              >
                <Plus class="h-3.5 w-3.5" />
                Attach Endpoint
              </button>
            </form>
          </section>

          <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
            <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
              <h2 class="text-sm font-semibold text-white">Attached VPN Endpoints</h2>
              <span class="font-mono text-[11px] tabular-nums text-slate-500">
                {{ portal.endpoints.length }} attached
              </span>
            </div>

            <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
              No VPN endpoints attached. Attach at least one endpoint so Site Operators can configure VNC targets and WebView devices.
            </div>

            <div v-else>
              <div class="divide-y divide-slate-800/70 md:hidden">
                <div
                  v-for="ep in portal.endpoints"
                  :key="ep.id"
                  class="flex items-center justify-between gap-3 p-3.5 text-xs"
                >
                  <div class="min-w-0">
                    <p class="truncate font-medium text-white">{{ ep.label }}</p>
                    <p class="mt-0.5 font-mono text-[11px] text-slate-400">{{ ep.cidr }}</p>
                  </div>
                  <button
                    type="button"
                    :disabled="savingEndpoints"
                    class="inline-flex h-8 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 text-[11px] font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50"
                    @click="removeManagedPeer(ep.id, ep.label)"
                  >
                    Detach
                  </button>
                </div>
              </div>

              <div class="hidden overflow-x-auto md:block">
                <table class="w-full text-left text-xs">
                  <thead class="border-b border-slate-800 text-slate-400">
                    <tr>
                      <th class="px-4 py-2.5 sm:px-5">Endpoint</th>
                      <th class="px-4 py-2.5">Allowed IP / CIDR</th>
                      <th class="px-4 py-2.5 text-right">Attached</th>
                      <th class="px-4 py-2.5 text-right sm:px-5">Actions</th>
                    </tr>
                  </thead>
                  <tbody class="divide-y divide-slate-800/70">
                    <tr v-for="ep in portal.endpoints" :key="ep.id" class="hover:bg-slate-800/30">
                      <td class="px-4 py-2.5 font-medium text-white sm:px-5">
                        {{ ep.label }}
                      </td>
                      <td class="px-4 py-2.5 font-mono text-slate-200">{{ ep.cidr }}</td>
                      <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                        {{ formatDateTime(ep.createdAt) }}
                      </td>
                      <td class="px-4 py-2.5 text-right sm:px-5">
                        <button
                          type="button"
                          :disabled="savingEndpoints"
                          class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline disabled:opacity-50"
                          @click="removeManagedPeer(ep.id, ep.label)"
                        >
                          Detach
                        </button>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </section>
        </template>

        <!-- EXTERNAL WireGuard parent site: ONLY show manual IP/CIDR field -->
        <template v-else>
          <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
            <h2 class="text-sm font-semibold text-white">Add Allowed IP / CIDR</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              Specify IPv4 hosts or subnets reachable through this sub-site's WireRelay token. Must be within the parent site's LAN subnets.
            </p>
            <p
              v-if="portal.parentLanSubnets?.length"
              class="mt-2 font-mono text-[11px] text-slate-300"
            >
              Parent LAN subnets: {{ portal.parentLanSubnets.join(', ') }}
            </p>

            <form
              novalidate
              class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-start"
              @submit.prevent="addManualCidr"
            >
              <div class="w-full sm:flex-1">
                <label class="mb-1 block text-xs text-slate-400">IPv4 Address or CIDR</label>
                <input
                  v-model="newCidr"
                  :placeholder="cidrPlaceholder"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 font-mono text-xs text-white focus:outline-none"
                  :class="newCidrErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                />
                <p v-if="newCidrErr" class="mt-1 text-[11px] text-rose-400">{{ newCidrErr }}</p>
              </div>
              <div class="w-full sm:w-56">
                <label class="mb-1 block text-xs text-slate-400">Label (optional)</label>
                <input
                  v-model="newCidrLabel"
                  placeholder="PLC Line 1"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white focus:border-indigo-500 focus:outline-none"
                />
              </div>
              <div class="sm:pt-5">
                <button
                  type="submit"
                  :disabled="savingEndpoints"
                  class="inline-flex h-10 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:w-auto"
                >
                  <Plus class="h-3.5 w-3.5" />
                  Add Endpoint
                </button>
              </div>
            </form>
          </section>

          <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
            <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
              <h2 class="text-sm font-semibold text-white">Allowed IP / CIDR Endpoints</h2>
              <span class="font-mono text-[11px] tabular-nums text-slate-500">
                {{ portal.endpoints.length }} configured
              </span>
            </div>

            <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
              No IP or CIDR endpoints added yet. Add at least one endpoint so Site Operators can configure VNC targets and WebView devices.
            </div>

            <div v-else>
              <div class="divide-y divide-slate-800/70 md:hidden">
                <div
                  v-for="ep in portal.endpoints"
                  :key="ep.id"
                  class="flex items-center justify-between gap-3 p-3.5 text-xs"
                >
                  <div class="min-w-0">
                    <p class="truncate font-medium text-white">{{ ep.label }}</p>
                    <p class="mt-0.5 font-mono text-[11px] text-slate-400">{{ ep.cidr }}</p>
                  </div>
                  <button
                    type="button"
                    :disabled="savingEndpoints"
                    class="inline-flex h-8 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 text-[11px] font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50"
                    @click="removeManualCidr(ep.id, ep.cidr)"
                  >
                    Remove
                  </button>
                </div>
              </div>

              <div class="hidden overflow-x-auto md:block">
                <table class="w-full text-left text-xs">
                  <thead class="border-b border-slate-800 text-slate-400">
                    <tr>
                      <th class="px-4 py-2.5 sm:px-5">Label</th>
                      <th class="px-4 py-2.5">Allowed IP / CIDR</th>
                      <th class="px-4 py-2.5 text-right">Added</th>
                      <th class="px-4 py-2.5 text-right sm:px-5">Actions</th>
                    </tr>
                  </thead>
                  <tbody class="divide-y divide-slate-800/70">
                    <tr v-for="ep in portal.endpoints" :key="ep.id" class="hover:bg-slate-800/30">
                      <td class="px-4 py-2.5 font-medium text-white sm:px-5">{{ ep.label }}</td>
                      <td class="px-4 py-2.5 font-mono text-slate-200">{{ ep.cidr }}</td>
                      <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                        {{ formatDateTime(ep.createdAt) }}
                      </td>
                      <td class="px-4 py-2.5 text-right sm:px-5">
                        <button
                          type="button"
                          :disabled="savingEndpoints"
                          class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline disabled:opacity-50"
                          @click="removeManualCidr(ep.id, ep.cidr)"
                        >
                          Remove
                        </button>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </section>
        </template>
      </div>

      <!-- Members tab -->
      <div v-else-if="activeTab === 'members'" class="space-y-5">
        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <h2 class="text-sm font-semibold text-white">Assign Site Member</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            Grant an existing non-admin user access to this sub-site as a Site Member. Parent Site Operators and Platform Administrators already have operator access and are not listed here.
          </p>
          <form class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center" @submit.prevent="assignExistingUser">
            <CustomSelect
              v-model="assignUserEmail"
              :options="userSelectOptions"
              placeholder="Select user..."
              aria-label="Select user"
              class="w-full min-w-0 sm:flex-1"
              trigger-class="h-10"
            />
            <button
              type="submit"
              :disabled="savingMember"
              class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
            >
              Assign
            </button>
          </form>
        </section>

        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="text-sm font-semibold text-white">Assigned Members</h2>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">{{ membersList.length }} total</span>
          </div>

          <div v-if="membersList.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
            No members explicitly assigned to this sub-site. Parent Site Operators and Platform Admins still retain operator access.
          </div>

          <div v-else>
            <!-- Mobile Cards -->
            <div class="divide-y divide-slate-800/70 md:hidden">
              <div
                v-for="m in membersPag.paginatedItems.value"
                :key="m.userId"
                class="flex items-center justify-between gap-3 p-3.5 text-xs"
              >
                <div class="min-w-0">
                  <p class="truncate font-mono text-slate-100">{{ m.email }}</p>
                  <div class="mt-1 flex items-center gap-1.5">
                    <span class="inline-flex rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-300">
                      SITE_MEMBER
                    </span>
                  </div>
                </div>
                <button
                  type="button"
                  class="inline-flex h-8 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 text-[11px] font-medium text-rose-300 transition hover:bg-rose-500/20"
                  @click="removeMember(m.userId)"
                >
                  Remove
                </button>
              </div>
            </div>

            <!-- Desktop Table -->
            <div class="hidden overflow-x-auto md:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="px-4 py-2.5 sm:px-5">Email</th>
                    <th class="px-4 py-2.5">Role</th>
                    <th class="px-4 py-2.5">Account Status</th>
                    <th class="px-4 py-2.5 text-right">Assigned</th>
                    <th class="px-4 py-2.5 text-right sm:px-5">Actions</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="m in membersPag.paginatedItems.value" :key="m.userId" class="hover:bg-slate-800/30">
                    <td class="px-4 py-2.5 font-mono text-slate-100 sm:px-5">{{ m.email }}</td>
                    <td class="px-4 py-2.5">
                      <span class="inline-flex rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-300">
                        SITE_MEMBER
                      </span>
                    </td>
                    <td class="px-4 py-2.5 font-mono text-[11px] text-slate-400">{{ m.status }}</td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                      {{ formatDateTime(m.createdAt) }}
                    </td>
                    <td class="px-4 py-2.5 text-right sm:px-5">
                      <button
                        type="button"
                        class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline"
                        @click="removeMember(m.userId)"
                      >
                        Remove
                      </button>
                    </td>
                  </tr>
                </tbody>
              </table>
            </div>
          </div>
          <TablePagination
            v-model:page="membersPag.page.value"
            v-model:page-size="membersPag.pageSize.value"
            :total-items="membersPag.totalItems.value"
          />
        </section>
      </div>

      <!-- Settings and lifecycle tab -->
      <div v-else-if="activeTab === 'settings'" class="space-y-5">
        <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div>
            <h2 class="text-sm font-semibold text-white">General Sub-Site Settings</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              Update the sub-site display name and description or inspect immutable identifiers.
            </p>
          </div>

          <form novalidate class="space-y-3" @submit.prevent="saveGeneralSettings">
            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-slate-400">Sub-Site Name</label>
                <input
                  v-model="editName"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white focus:outline-none"
                  :class="editNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="editTouched = true"
                />
                <p v-if="editNameErr" class="mt-1 text-[11px] text-rose-400">{{ editNameErr }}</p>
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">Description (optional)</label>
                <input
                  v-model="editDescription"
                  placeholder="Shared partner view"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white focus:outline-none"
                  :class="editDescErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="editTouched = true"
                />
                <p v-if="editDescErr" class="mt-1 text-[11px] text-rose-400">{{ editDescErr }}</p>
              </div>
            </div>
            <div>
              <button
                type="submit"
                :disabled="savingSettings"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
              >
                Save Settings
              </button>
            </div>
          </form>

          <dl class="grid gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-4">
            <div class="min-w-0">
              <dt class="text-slate-500">Sub-Site ID</dt>
              <dd class="mt-1 break-all font-mono text-slate-200">{{ portal.id }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">Slug</dt>
              <dd class="mt-1 font-mono text-slate-200">{{ portal.slug }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">Parent Site</dt>
              <dd class="mt-1">
                <RouterLink
                  :to="`/admin/sites/${portal.siteId}`"
                  class="font-medium text-indigo-300 hover:text-indigo-200 hover:underline"
                >
                  {{ portal.parentSiteName || portal.siteId }}
                </RouterLink>
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">Created At</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(portal.createdAt) }}</dd>
            </div>
          </dl>
        </section>

        <!-- Activation / Deactivation -->
        <section class="flex flex-col gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-white">
              {{ portal.isActive ? 'Deactivate Sub-Site' : 'Activate Sub-Site' }}
            </h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{
                portal.isActive
                  ? 'Blocks member access and drains active sessions for this sub-site while keeping all configuration intact.'
                  : 'Re-enables member access and restores this sub-site token on the parent runner.'
              }}
            </p>
          </div>
          <button
            type="button"
            :disabled="togglingActive"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:self-auto"
            :class="
              portal.isActive
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25'
                : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
            "
            @click="requestToggleActive"
          >
            <Power class="h-3.5 w-3.5" />
            {{ portal.isActive ? 'Deactivate Sub-Site' : 'Activate Sub-Site' }}
          </button>
        </section>

        <!-- Danger Zone: Delete Sub-Site -->
        <section class="flex flex-col gap-3 rounded-xl border border-rose-500/30 bg-rose-500/5 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-rose-200">Delete Sub-Site</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              Permanently deletes this sub-site, revokes its WireRelay token, and removes its VNC targets, dashboards, and member assignments.
            </p>
          </div>
          <button
            type="button"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-rose-500/40 bg-rose-500/15 px-3.5 text-xs font-semibold text-rose-200 transition hover:bg-rose-500/25 sm:self-auto"
            @click="showDeleteModal = true"
          >
            <Trash2 class="h-3.5 w-3.5" />
            Delete Sub-Site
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
      title="Delete Sub-Site"
      :item-name="portal?.name || ''"
      description="This permanently deletes the sub-site, revokes its WireRelay token, and removes its VNC targets, dashboards, and members."
      confirm-label="Delete Sub-Site"
      :require-confirm-text="portal?.slug || ''"
      confirm-input-label="Type sub-site slug to confirm"
      @close="showDeleteModal = false"
      @confirm="confirmDeletePortal"
    />
  </div>
</template>
