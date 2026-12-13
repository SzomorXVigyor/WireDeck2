<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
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

const { t, te } = useI18n()

type SubSiteTab = 'services' | 'endpoints' | 'members' | 'settings'
type ServiceKey = 'vncEnabled' | 'webviewEnabled'

interface PlatformServiceDef {
  key: ServiceKey
  parentKey: 'parentVncEnabled' | 'parentWebviewEnabled'
  name: string
  description: string
  badgeClass: string
}

const platformServices = computed<PlatformServiceDef[]>(() => [
  {
    key: 'vncEnabled',
    parentKey: 'parentVncEnabled',
    name: 'WebVNC',
    description: t('platformAdmin.subSiteDetail.services.vncDesc'),
    badgeClass: 'bg-emerald-500/15 text-emerald-300',
  },
  {
    key: 'webviewEnabled',
    parentKey: 'parentWebviewEnabled',
    name: 'WebView',
    description: t('platformAdmin.subSiteDetail.services.webviewDesc'),
    badgeClass: 'bg-sky-500/15 text-sky-300',
  },
])

const tabs = computed<{ id: SubSiteTab; label: string; icon: typeof Layers }[]>(() => [
  { id: 'services', label: t('platformAdmin.subSiteDetail.tabs.services'), icon: Layers },
  { id: 'endpoints', label: t('platformAdmin.subSiteDetail.tabs.endpoints'), icon: ShieldCheck },
  { id: 'members', label: t('platformAdmin.subSiteDetail.tabs.members'), icon: Users },
  { id: 'settings', label: t('platformAdmin.subSiteDetail.tabs.settings'), icon: Settings },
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
  if (!portal.value) return t('platformAdmin.subSiteDetail.defaultTitle')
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
    ? validateRequiredText(editName.value, t('platformAdmin.sites.validation.subSiteNameField'), { min: 1, max: 120 })
    : null,
)

const editDescErr = computed(() =>
  editSubmitted.value || editTouched.value
    ? validateOptionalText(editDescription.value, t('platformAdmin.sites.validation.descriptionField'), 500)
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
    if (prefix === 31) return t('platformAdmin.subSiteDetail.endpoints.orJoiner', { a: intToIpv4(net), b: normalizedCidr })
    return t('platformAdmin.subSiteDetail.endpoints.orJoiner', { a: intToIpv4((net + 1) >>> 0), b: normalizedCidr })
  }
  return t('platformAdmin.subSiteDetail.endpoints.orJoiner', { a: '192.168.10.1', b: '192.168.10.0/24' })
})

function validateSingleIpv4OrCidr(val: string): string | null {
  const raw = val.trim()
  if (!raw) return t('platformAdmin.subSiteDetail.endpoints.validation.required', { example: cidrPlaceholder.value })
  if (raw.includes('/')) {
    const [ip, prefixStr, extra] = raw.split('/')
    if (!ip || !prefixStr || extra !== undefined || !isValidIPv4(ip)) {
      return t('platformAdmin.subSiteDetail.endpoints.validation.invalidCidr', { value: raw })
    }
    if (!/^\d{1,2}$/.test(prefixStr)) {
      return t('platformAdmin.subSiteDetail.endpoints.validation.invalidPrefix', { value: raw })
    }
    const prefix = Number(prefixStr)
    if (prefix < 0 || prefix > 32) return t('platformAdmin.subSiteDetail.endpoints.validation.prefixRange')
    return null
  }
  if (!isValidIPv4(raw)) {
    return t('platformAdmin.subSiteDetail.endpoints.validation.invalidIpv4OrCidr', { value: raw })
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
    loadError.value = err instanceof Error ? err.message : t('platformAdmin.subSiteDetail.toast.loadFailed')
    toast.error(err, t('platformAdmin.subSiteDetail.toast.loadFailed'))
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
    vpnLoadError.value = err instanceof Error ? err.message : t('platformAdmin.subSiteDetail.toast.loadVpnFailed')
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
    toast.error(err, t('platformAdmin.subSiteDetail.toast.loadUsersFailed'))
  }
}

function requestToggleService(svc: PlatformServiceDef) {
  if (!portal.value || savingSettings.value) return
  if (!portal.value[svc.parentKey] && !portal.value[svc.key]) return
  const enabling = !portal.value[svc.key]
  pendingConfirm.value = {
    title: enabling
      ? t('platformAdmin.subSiteDetail.services.confirmEnableTitle', { service: svc.name })
      : t('platformAdmin.subSiteDetail.services.confirmDisableTitle', { service: svc.name }),
    itemName: `${headerTitle.value} (${svc.name})`,
    description: enabling
      ? t('platformAdmin.subSiteDetail.services.confirmEnableDesc', { service: svc.name })
      : t('platformAdmin.subSiteDetail.services.confirmDisableDesc', { service: svc.name }),
    confirmLabel: enabling
      ? t('platformAdmin.subSiteDetail.services.confirmEnableTitle', { service: svc.name })
      : t('platformAdmin.subSiteDetail.services.confirmDisableTitle', { service: svc.name }),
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
    toast.success(t('platformAdmin.subSiteDetail.toast.servicesUpdated', { name: updated.name }))
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.servicesUpdateFailed'))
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
    toast.error(err, t('platformAdmin.subSiteDetail.toast.endpointsUpdateFailed'))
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
  await persistEndpoints(next, t('platformAdmin.subSiteDetail.toast.peerAttached', { name: peer.name }))
}

async function removeManagedPeer(endpointId: string, label: string) {
  if (!portal.value || savingEndpoints.value) return
  const next = portal.value.endpoints
    .filter((ep) => ep.id !== endpointId && Boolean(ep.vpnPeerId))
    .map((ep) => ({ vpnPeerId: ep.vpnPeerId, label: ep.label }))
  await persistEndpoints(next, t('platformAdmin.subSiteDetail.toast.peerDetached', { name: label }))
}

async function addManualCidr() {
  if (!portal.value || savingEndpoints.value) return
  cidrSubmitted.value = true
  const err = validateSingleIpv4OrCidr(newCidr.value)
  if (err) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const cidrVal = newCidr.value.trim()
  const labelVal = newCidrLabel.value.trim()
  const next = [
    ...portal.value.endpoints.map((ep) => ({ cidr: ep.cidr, label: ep.label })),
    { cidr: cidrVal, label: labelVal || cidrVal },
  ]
  await persistEndpoints(next, t('platformAdmin.subSiteDetail.toast.cidrAdded', { cidr: cidrVal }))
  newCidr.value = ''
  newCidrLabel.value = ''
  cidrSubmitted.value = false
}

async function removeManualCidr(endpointId: string, cidr: string) {
  if (!portal.value || savingEndpoints.value) return
  const next = portal.value.endpoints
    .filter((ep) => ep.id !== endpointId)
    .map((ep) => ({ cidr: ep.cidr, label: ep.label }))
  await persistEndpoints(next, t('platformAdmin.subSiteDetail.toast.cidrRemoved', { cidr }))
}

async function assignExistingUser() {
  if (!portal.value || savingMember.value) return
  if (!assignUserEmail.value) {
    toast.error(t('platformAdmin.subSiteDetail.toast.selectUserRequired'), t('siteAdmin.members.validationErrorTitle'))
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
    toast.success(t('platformAdmin.subSiteDetail.toast.memberAssigned'))
    await loadPortal()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberAssignFailed'))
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
    toast.success(t('platformAdmin.subSiteDetail.toast.memberRemoved'))
    await loadPortal()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.memberRemoveFailed'))
  }
}

async function saveGeneralSettings() {
  if (!portal.value || savingSettings.value) return
  editSubmitted.value = true
  const nErr = validateRequiredText(editName.value, t('platformAdmin.sites.validation.subSiteNameField'), { min: 1, max: 120 })
  const dErr = validateOptionalText(editDescription.value, t('platformAdmin.sites.validation.descriptionField'), 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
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
    toast.success(t('platformAdmin.subSiteDetail.toast.settingsSaved', { name: updated.name }))
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.settingsSaveFailed'))
  } finally {
    savingSettings.value = false
  }
}

function requestToggleActive() {
  if (!portal.value || togglingActive.value) return
  const activating = !portal.value.isActive
  pendingConfirm.value = {
    title: activating
      ? t('platformAdmin.subSiteDetail.settings.activateTitle')
      : t('platformAdmin.subSiteDetail.settings.deactivateTitle'),
    itemName: headerTitle.value,
    description: activating
      ? t('platformAdmin.subSiteDetail.settings.activateConfirmDesc')
      : t('platformAdmin.subSiteDetail.settings.deactivateConfirmDesc'),
    confirmLabel: activating
      ? t('platformAdmin.subSiteDetail.settings.activateTitle')
      : t('platformAdmin.subSiteDetail.settings.deactivateTitle'),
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
    toast.success(
      cur.isActive
        ? t('platformAdmin.subSiteDetail.toast.deactivated', { name: cur.name })
        : t('platformAdmin.subSiteDetail.toast.activated', { name: cur.name }),
    )
    void siteStore.fetchSites()
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.stateUpdateFailed'))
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
    toast.success(t('platformAdmin.subSiteDetail.toast.deleted', { name: cur.name }))
    if (res?.warnings?.length) {
      toast.warning(res.warnings.join(' '))
    }
    void siteStore.fetchSites()
    await router.push(`/admin/sites/${siteId.value}?tab=sub-sites`)
  } catch (err) {
    toast.error(err, t('platformAdmin.subSiteDetail.toast.deleteFailed'))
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
            {{ t('platformAdmin.sites.title') }}
          </RouterLink>
          <span class="text-slate-600">/</span>
          <RouterLink
            :to="`/admin/sites/${siteId}?tab=sub-sites`"
            class="truncate text-slate-300 transition hover:text-white"
          >
            {{ portal?.parentSiteName || t('platformAdmin.subSiteDetail.parentSiteFallback') }}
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
            {{ portal.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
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
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-9"
        >
          <SlidersHorizontal class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('platformAdmin.subSiteDetail.manageSite') }}
        </RouterLink>
        <RouterLink
          :to="`/sites/${portal.id}/overview`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
        >
          <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('platformAdmin.subSiteDetail.operatorView') }}
        </RouterLink>
      </div>
    </div>

    <!-- Common Site Sub-Page Tabs -->
    <div class="no-scrollbar overflow-x-auto border-b border-slate-800">
      <div role="tablist" :aria-label="t('platformAdmin.subSiteDetail.tabsAria')" class="flex min-w-max items-center gap-1">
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
    <div v-if="loading && !portal" aria-busy="true" class="space-y-4">
      <div class="h-24 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    </div>

    <!-- Load error -->
    <div
      v-else-if="loadError && !portal"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-start gap-2.5">
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
        <div>
          <p class="font-semibold text-rose-100">{{ t('platformAdmin.subSiteDetail.unableToLoad') }}</p>
          <p class="mt-0.5 text-rose-300">{{ loadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadPortal"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <template v-else-if="portal">
      <!-- Services tab -->
      <div v-if="activeTab === 'services'" class="space-y-4">
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.services.title') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('platformAdmin.subSiteDetail.services.subtitle') }}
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
                    :class="portal[svc.key] ? 'bg-emerald-500/15 text-emerald-300' : 'bg-slate-800 text-slate-400'"
                  >
                    {{ portal[svc.key] ? t('platformAdmin.subSiteDetail.services.enabled') : t('platformAdmin.subSiteDetail.services.disabled') }}
                  </span>
                  <span
                    v-if="!portal[svc.parentKey]"
                    class="rounded-full bg-amber-500/15 px-2 py-0.5 font-mono text-[10px] font-medium text-amber-300"
                  >
                    {{ t('platformAdmin.subSiteDetail.services.disabledOnParent') }}
                  </span>
                </div>
                <p class="mt-1 text-xs text-slate-400">{{ svc.description }}</p>
              </div>
              <button
                type="button"
                :disabled="savingSettings || (!portal[svc.parentKey] && !portal[svc.key])"
                class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:cursor-not-allowed disabled:opacity-50 sm:h-9 sm:self-auto"
                :class="
                  portal[svc.key]
                    ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                    : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                "
                @click="requestToggleService(svc)"
              >
                <Minus v-if="portal[svc.key]" class="h-3.5 w-3.5" aria-hidden="true" />
                <Plus v-else class="h-3.5 w-3.5" aria-hidden="true" />
                {{ portal[svc.key] ? t('platformAdmin.subSiteDetail.services.disableService') : t('platformAdmin.subSiteDetail.services.enableService') }}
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
              <p class="text-[11px] text-slate-400">{{ t('platformAdmin.subSiteDetail.endpoints.activeStreams') }}</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
                {{ portal.tokenStats.activeStreams }}
              </p>
            </div>
            <div class="border-l border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0">
              <p class="text-[11px] text-slate-400">{{ t('platformAdmin.subSiteDetail.endpoints.trafficReceived') }}</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-emerald-300">
                {{ formatBytes(portal.tokenStats.rxBytes) }}
              </p>
            </div>
            <div class="border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-t-0">
              <p class="text-[11px] text-slate-400">{{ t('platformAdmin.subSiteDetail.endpoints.trafficSent') }}</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-sky-300">
                {{ formatBytes(portal.tokenStats.txBytes) }}
              </p>
            </div>
            <div class="border-l border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0 lg:border-t-0">
              <p class="text-[11px] text-slate-400">{{ t('platformAdmin.subSiteDetail.endpoints.blockedDials') }}</p>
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
                <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.endpoints.attachTitle') }}</h2>
                <p class="mt-0.5 text-xs text-slate-400">
                  {{ t('platformAdmin.subSiteDetail.endpoints.attachDesc') }}
                </p>
              </div>
              <button
                type="button"
                class="inline-flex h-10 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-8"
                :disabled="loadingVpn"
                @click="loadParentVpnPeers"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingVpn }" aria-hidden="true" />
                {{ t('platformAdmin.subSiteDetail.endpoints.refreshPeers') }}
              </button>
            </div>

            <div
              v-if="vpnLoadError"
              role="alert"
              class="mt-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
            >
              {{ vpnLoadError }}
            </div>

            <div
              v-else-if="vpnLoaded && eligiblePeers.length === 0"
              class="mt-4 rounded-lg border border-slate-800 bg-slate-950/60 p-4 text-xs text-slate-400"
            >
              <p>{{ t('platformAdmin.subSiteDetail.endpoints.noEligiblePeers') }}</p>
              <RouterLink
                :to="`/admin/sites/${siteId}?tab=wireguard`"
                class="mt-2 inline-flex items-center gap-1 font-medium text-indigo-300 hover:text-indigo-200 hover:underline"
              >
                {{ t('platformAdmin.subSiteDetail.endpoints.createOnParent') }}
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
                    ? t('platformAdmin.subSiteDetail.endpoints.loadingPeers')
                    : unattachedPeerOptions.length === 0
                      ? t('platformAdmin.subSiteDetail.endpoints.allAttached')
                      : t('platformAdmin.subSiteDetail.endpoints.selectPeerPlaceholder')
                "
                :aria-label="t('platformAdmin.subSiteDetail.endpoints.selectPeerAria')"
                class="w-full min-w-0 sm:flex-1"
                trigger-class="h-10"
              />
              <button
                type="submit"
                :disabled="savingEndpoints || !selectedPeerId"
                class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:opacity-50"
              >
                <Plus class="h-3.5 w-3.5" />
                {{ t('platformAdmin.subSiteDetail.endpoints.attachBtn') }}
              </button>
            </form>
          </section>

          <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
            <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
              <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.endpoints.attachedListTitle') }}</h2>
              <span class="font-mono text-[11px] tabular-nums text-slate-500">
                {{ t('platformAdmin.subSiteDetail.endpoints.attachedCount', { count: portal.endpoints.length }) }}
              </span>
            </div>

            <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
              {{ t('platformAdmin.subSiteDetail.endpoints.noAttachedManaged') }}
            </div>

            <div v-else>
              <div class="divide-y divide-slate-800/70 lg:hidden">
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
                    class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50 sm:h-8 sm:text-[11px]"
                    @click="removeManagedPeer(ep.id, ep.label)"
                  >
                    {{ t('platformAdmin.subSiteDetail.endpoints.detach') }}
                  </button>
                </div>
              </div>

              <div class="hidden overflow-x-auto lg:block">
                <table class="w-full text-left text-xs">
                  <thead class="border-b border-slate-800 text-slate-400">
                    <tr>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.subSiteDetail.endpoints.colEndpoint') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.subSiteDetail.endpoints.colAllowedIp') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.subSiteDetail.endpoints.colAttached') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.sites.table.actions') }}</th>
                    </tr>
                  </thead>
                  <tbody class="divide-y divide-slate-800/70">
                    <tr v-for="ep in portal.endpoints" :key="ep.id" class="hover:bg-slate-800/30">
                      <td class="px-4 py-2.5 font-medium text-white sm:px-5">
                        {{ ep.label }}
                      </td>
                      <td class="whitespace-nowrap px-4 py-2.5 font-mono text-slate-200">{{ ep.cidr }}</td>
                      <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                        {{ formatDateTime(ep.createdAt) }}
                      </td>
                      <td class="whitespace-nowrap px-4 py-2.5 text-right sm:px-5">
                        <button
                          type="button"
                          :disabled="savingEndpoints"
                          class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline disabled:opacity-50"
                          @click="removeManagedPeer(ep.id, ep.label)"
                        >
                          {{ t('platformAdmin.subSiteDetail.endpoints.detach') }}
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
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.endpoints.addCidrTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('platformAdmin.subSiteDetail.endpoints.addCidrDesc') }}
            </p>
            <p
              v-if="portal.parentLanSubnets?.length"
              class="mt-2 font-mono text-[11px] text-slate-300"
            >
              {{ t('platformAdmin.subSiteDetail.endpoints.parentLanSubnets', { subnets: portal.parentLanSubnets.join(', ') }) }}
            </p>

            <form
              novalidate
              class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-start"
              @submit.prevent="addManualCidr"
            >
              <div class="w-full sm:flex-1">
                <label for="subsite-new-cidr" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.subSiteDetail.endpoints.ipv4OrCidrLabel') }}
                </label>
                <input
                  id="subsite-new-cidr"
                  v-model="newCidr"
                  :placeholder="cidrPlaceholder"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 font-mono text-xs text-white"
                  :class="newCidrErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                />
                <p v-if="newCidrErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ newCidrErr }}</p>
              </div>
              <div class="w-full sm:w-56">
                <label for="subsite-new-cidr-label" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.subSiteDetail.endpoints.labelOptional') }}
                </label>
                <input
                  id="subsite-new-cidr-label"
                  v-model="newCidrLabel"
                  :placeholder="t('platformAdmin.subSiteDetail.endpoints.labelPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white focus:border-indigo-500"
                />
              </div>
              <div class="sm:pt-5">
                <button
                  type="submit"
                  :disabled="savingEndpoints"
                  class="inline-flex h-10 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-4 text-xs font-semibold text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:w-auto"
                >
                  <Plus class="h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('platformAdmin.subSiteDetail.endpoints.addEndpointBtn') }}
                </button>
              </div>
            </form>
          </section>

          <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
            <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
              <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.endpoints.configuredListTitle') }}</h2>
              <span class="font-mono text-[11px] tabular-nums text-slate-500">
                {{ t('platformAdmin.subSiteDetail.endpoints.configuredCount', { count: portal.endpoints.length }) }}
              </span>
            </div>

            <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
              {{ t('platformAdmin.subSiteDetail.endpoints.noConfiguredManual') }}
            </div>

            <div v-else>
              <div class="divide-y divide-slate-800/70 lg:hidden">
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
                    class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:opacity-50 sm:h-8 sm:text-[11px]"
                    @click="removeManualCidr(ep.id, ep.cidr)"
                  >
                    {{ t('platformAdmin.sites.createSiteModal.remove') }}
                  </button>
                </div>
              </div>

              <div class="hidden overflow-x-auto lg:block">
                <table class="w-full text-left text-xs">
                  <thead class="border-b border-slate-800 text-slate-400">
                    <tr>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('platformAdmin.subSiteDetail.endpoints.colLabel') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('platformAdmin.subSiteDetail.endpoints.colAllowedIp') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('platformAdmin.subSiteDetail.endpoints.colAdded') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('platformAdmin.sites.table.actions') }}</th>
                    </tr>
                  </thead>
                  <tbody class="divide-y divide-slate-800/70">
                    <tr v-for="ep in portal.endpoints" :key="ep.id" class="hover:bg-slate-800/30">
                      <td class="px-4 py-2.5 font-medium text-white sm:px-5">{{ ep.label }}</td>
                      <td class="whitespace-nowrap px-4 py-2.5 font-mono text-slate-200">{{ ep.cidr }}</td>
                      <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">
                        {{ formatDateTime(ep.createdAt) }}
                      </td>
                      <td class="whitespace-nowrap px-4 py-2.5 text-right sm:px-5">
                        <button
                          type="button"
                          :disabled="savingEndpoints"
                          class="text-xs font-medium text-rose-400 transition hover:text-rose-300 hover:underline disabled:opacity-50"
                          @click="removeManualCidr(ep.id, ep.cidr)"
                        >
                          {{ t('platformAdmin.sites.createSiteModal.remove') }}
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
          <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignTitle') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">
            {{ t('platformAdmin.subSiteDetail.members.assignDesc') }}
          </p>
          <form class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center" @submit.prevent="assignExistingUser">
            <CustomSelect
              v-model="assignUserEmail"
              :options="userSelectOptions"
              :placeholder="t('platformAdmin.subSiteDetail.members.selectUserPlaceholder')"
              :aria-label="t('platformAdmin.subSiteDetail.members.selectUserAria')"
              class="w-full min-w-0 sm:flex-1"
              trigger-class="h-10"
            />
            <button
              type="submit"
              :disabled="savingMember"
              class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50"
            >
              {{ t('platformAdmin.subSiteDetail.members.assignBtn') }}
            </button>
          </form>
        </section>

        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.members.assignedTitle') }}</h2>
            <span class="font-mono text-[11px] tabular-nums text-slate-500">
              {{ t('platformAdmin.sites.totalCount', { count: membersList.length }) }}
            </span>
          </div>

          <div v-if="membersList.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
            {{ t('platformAdmin.subSiteDetail.members.noMembers') }}
          </div>

          <div v-else>
            <!-- Mobile & Tablet Cards (< lg) -->
            <div class="divide-y divide-slate-800/70 lg:hidden">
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
                  <tr v-for="m in membersPag.paginatedItems.value" :key="m.userId" class="hover:bg-slate-800/30">
                    <td class="max-w-[260px] px-4 py-2.5 font-mono text-slate-100 sm:px-5">
                      <span class="block truncate" :title="m.email">{{ m.email }}</span>
                    </td>
                    <td class="whitespace-nowrap px-4 py-2.5">
                      <span class="inline-flex rounded bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] font-medium text-slate-300">
                        SITE_MEMBER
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
            <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.subSiteDetail.settings.generalTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('platformAdmin.subSiteDetail.settings.generalDesc') }}
            </p>
          </div>

          <form novalidate class="space-y-3" @submit.prevent="saveGeneralSettings">
            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label for="subsite-edit-name" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.sites.createSubSiteModal.subSiteName') }}
                </label>
                <input
                  id="subsite-edit-name"
                  v-model="editName"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="editNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="editTouched = true"
                />
                <p v-if="editNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editNameErr }}</p>
              </div>
              <div>
                <label for="subsite-edit-desc" class="mb-1 block text-xs text-slate-400">
                  {{ t('platformAdmin.sites.createSubSiteModal.descriptionOptional') }}
                </label>
                <input
                  id="subsite-edit-desc"
                  v-model="editDescription"
                  :placeholder="t('platformAdmin.subSiteDetail.settings.descPlaceholder')"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="editDescErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="editTouched = true"
                />
                <p v-if="editDescErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ editDescErr }}</p>
              </div>
            </div>
            <div>
              <button
                type="submit"
                :disabled="savingSettings"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
              >
                {{ t('platformAdmin.subSiteDetail.settings.saveSettings') }}
              </button>
            </div>
          </form>

          <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-2 xl:grid-cols-4">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.subSiteId') }}</dt>
              <dd class="mt-1 break-all font-mono text-slate-200">{{ portal.id }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.slug') }}</dt>
              <dd class="mt-1 font-mono text-slate-200">{{ portal.slug }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.parentSite') }}</dt>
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
              <dt class="text-slate-500">{{ t('platformAdmin.subSiteDetail.settings.createdAt') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(portal.createdAt) }}</dd>
            </div>
          </dl>
        </section>

        <!-- Activation / Deactivation -->
        <section class="flex flex-col gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-white">
              {{ portal.isActive ? t('platformAdmin.subSiteDetail.settings.deactivateTitle') : t('platformAdmin.subSiteDetail.settings.activateTitle') }}
            </h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{
                portal.isActive
                  ? t('platformAdmin.subSiteDetail.settings.deactivateCardDesc')
                  : t('platformAdmin.subSiteDetail.settings.activateCardDesc')
              }}
            </p>
          </div>
          <button
            type="button"
            :disabled="togglingActive"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:h-9 sm:self-auto"
            :class="
              portal.isActive
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25'
                : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
            "
            @click="requestToggleActive"
          >
            <Power class="h-3.5 w-3.5" aria-hidden="true" />
            {{ portal.isActive ? t('platformAdmin.subSiteDetail.settings.deactivateTitle') : t('platformAdmin.subSiteDetail.settings.activateTitle') }}
          </button>
        </section>

        <!-- Danger Zone: Delete Sub-Site -->
        <section class="flex flex-col gap-3 rounded-xl border border-rose-500/30 bg-rose-500/5 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-rose-200">{{ t('platformAdmin.subSiteDetail.settings.deleteTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('platformAdmin.subSiteDetail.settings.deleteCardDesc') }}
            </p>
          </div>
          <button
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-rose-500/40 bg-rose-500/15 px-3.5 text-xs font-semibold text-rose-200 transition hover:bg-rose-500/25 sm:h-9 sm:self-auto"
            @click="showDeleteModal = true"
          >
            <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
            {{ t('platformAdmin.subSiteDetail.settings.deleteTitle') }}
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
      :title="t('platformAdmin.subSiteDetail.settings.deleteTitle')"
      :item-name="portal?.name || ''"
      :description="t('platformAdmin.subSiteDetail.settings.deleteModalDesc')"
      :confirm-label="t('platformAdmin.subSiteDetail.settings.deleteTitle')"
      :require-confirm-text="portal?.slug || ''"
      :confirm-input-label="t('platformAdmin.subSiteDetail.settings.deleteConfirmInputLabel')"
      @close="showDeleteModal = false"
      @confirm="confirmDeletePortal"
    />
  </div>
</template>
