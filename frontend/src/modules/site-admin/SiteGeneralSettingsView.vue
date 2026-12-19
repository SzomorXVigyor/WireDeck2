<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  Activity,
  AlertTriangle,
  ArrowLeft,
  Layers,
  Minus,
  Plus,
  Power,
  RefreshCw,
  Settings,
  ShieldCheck,
  Trash2,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useLocaleStore } from '../../stores/locale'
import { useToastStore } from '../../stores/toast'
import type { PortalDetail, Site, SiteVpnDetails, VpnPeer } from '../../types/iam'
import { formatBytes, formatDateTime } from '../../utils/format'
import { isValidIPv4, validateOptionalText, validateRequiredText } from '../../utils/validation'
import StatusBadge from '../../components/StatusBadge.vue'
import ConfirmActionModal from '../../components/ConfirmActionModal.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'

type SubSiteTab = 'general' | 'services' | 'endpoints'
type ServiceKey = 'vncEnabled' | 'webviewEnabled'

interface ServiceDef {
  key: ServiceKey
  parentKey: 'parentVncEnabled' | 'parentWebviewEnabled'
  name: string
  description: string
}

const route = useRoute()
const router = useRouter()
const siteStore = useSiteStore()
const localeStore = useLocaleStore()
const toast = useToastStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const isSubSite = computed(() => site.value?.scopeType === 'PORTAL')
const parentSiteId = computed(() => site.value?.parentSiteId || '')
const showSkeleton = computed(() => !site.value && (!siteStore.loaded || siteStore.loading))

// Physical site rename state
const siteNameDraft = ref('')
const siteNameTouched = ref(false)
const siteNameSubmitted = ref(false)
const savingSiteName = ref(false)

const siteNameErr = computed(() =>
  siteNameSubmitted.value || siteNameTouched.value
    ? validateRequiredText(siteNameDraft.value, t('siteAdmin.settings.siteNameField'), { min: 2, max: 100 })
    : null,
)

// Sub-site tab & detail state
function parseTab(val: unknown): SubSiteTab {
  const s = typeof val === 'string' ? val : ''
  if (s === 'services' || s === 'endpoints') return s
  return 'general'
}

const activeTab = ref<SubSiteTab>(parseTab(route.query.tab))

const subSiteTabs = computed<{ id: SubSiteTab; label: string; icon: typeof Settings }[]>(() => [
  { id: 'general', label: t('siteAdmin.settings.subSite.tabs.general'), icon: Settings },
  { id: 'services', label: t('siteAdmin.settings.subSite.tabs.services'), icon: Layers },
  { id: 'endpoints', label: t('siteAdmin.settings.subSite.tabs.endpoints'), icon: ShieldCheck },
])

const subSiteServices = computed<ServiceDef[]>(() => [
  {
    key: 'vncEnabled',
    parentKey: 'parentVncEnabled',
    name: 'WebVNC',
    description: t('siteAdmin.settings.subSite.services.vncDesc'),
  },
  {
    key: 'webviewEnabled',
    parentKey: 'parentWebviewEnabled',
    name: 'WebView',
    description: t('siteAdmin.settings.subSite.services.webviewDesc'),
  },
])

const portal = ref<PortalDetail | null>(null)
const loadingPortal = ref(false)
const portalLoadError = ref<string | null>(null)

const portalNameDraft = ref('')
const portalDescDraft = ref('')
const portalFormTouched = ref(false)
const portalFormSubmitted = ref(false)
const savingPortal = ref(false)
const togglingPortalActive = ref(false)
const showDeletePortalModal = ref(false)

// Sub-site VPN endpoints state
const parentVpnPeers = ref<VpnPeer[]>([])
const parentVpnLoaded = ref(false)
const loadingParentVpn = ref(false)
const parentVpnError = ref<string | null>(null)
const selectedPeerId = ref('')
const newCidr = ref('')
const newCidrLabel = ref('')
const cidrSubmitted = ref(false)
const savingEndpoints = ref(false)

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

const portalNameErr = computed(() =>
  portalFormSubmitted.value || portalFormTouched.value
    ? validateRequiredText(portalNameDraft.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
    : null,
)
const portalDescErr = computed(() =>
  portalFormSubmitted.value || portalFormTouched.value
    ? validateOptionalText(portalDescDraft.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
    : null,
)

const eligiblePeers = computed(() =>
  parentVpnPeers.value.filter((p) => p.peerType === 'SITE' || p.peerType === 'MANAGEMENT'),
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
  for (const p of parentVpnPeers.value) map.set(p.id, p)
  return map
})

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
    if (prefix === 31) return t('siteAdmin.settings.subSite.endpoints.orJoiner', { a: intToIpv4(net), b: normalizedCidr })
    return t('siteAdmin.settings.subSite.endpoints.orJoiner', { a: intToIpv4((net + 1) >>> 0), b: normalizedCidr })
  }
  return t('siteAdmin.settings.subSite.endpoints.orJoiner', { a: '192.168.10.1', b: '192.168.10.0/24' })
})

function validateSingleIpv4OrCidr(val: string): string | null {
  const raw = val.trim()
  if (!raw) return t('siteAdmin.settings.subSite.endpoints.validation.required', { example: cidrPlaceholder.value })
  if (raw.includes('/')) {
    const [ip, prefixStr, extra] = raw.split('/')
    if (!ip || !prefixStr || extra !== undefined || !isValidIPv4(ip)) {
      return t('siteAdmin.settings.subSite.endpoints.validation.invalidCidr', { value: raw })
    }
    if (!/^\d{1,2}$/.test(prefixStr)) {
      return t('siteAdmin.settings.subSite.endpoints.validation.invalidPrefix', { value: raw })
    }
    const prefix = Number(prefixStr)
    if (prefix < 0 || prefix > 32) return t('siteAdmin.settings.subSite.endpoints.validation.prefixRange')
    return null
  }
  if (!isValidIPv4(raw)) {
    return t('siteAdmin.settings.subSite.endpoints.validation.invalidIpv4OrCidr', { value: raw })
  }
  return null
}

const newCidrErr = computed(() =>
  cidrSubmitted.value ? validateSingleIpv4OrCidr(newCidr.value) : null,
)

function setTab(tab: SubSiteTab) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
  if (tab === 'endpoints' && portal.value?.parentVpnMode === 'MANAGED' && !parentVpnLoaded.value) {
    void loadParentVpnPeers()
  }
}

watch(
  () => route.query.tab,
  (q) => {
    const next = parseTab(q)
    if (next !== activeTab.value) {
      activeTab.value = next
      if (next === 'endpoints' && portal.value?.parentVpnMode === 'MANAGED' && !parentVpnLoaded.value) {
        void loadParentVpnPeers()
      }
    }
  },
)

watch(
  site,
  (s) => {
    if (s && s.scopeType !== 'PORTAL' && !siteNameTouched.value) {
      siteNameDraft.value = s.name
    }
  },
  { immediate: true },
)

async function saveSiteName() {
  if (!site.value || isSubSite.value || savingSiteName.value) return
  siteNameSubmitted.value = true
  const err = validateRequiredText(siteNameDraft.value, t('siteAdmin.settings.siteNameField'), { min: 2, max: 100 })
  if (err) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingSiteName.value = true
  try {
    const updated = await apiRequest<Site>(`/api/v1/iam/sites/${siteId.value}/operator/settings`, {
      method: 'PATCH',
      body: JSON.stringify({ name: siteNameDraft.value.trim() }),
    })
    siteNameDraft.value = updated.name
    siteNameTouched.value = false
    siteNameSubmitted.value = false
    toast.success(t('siteAdmin.settings.toasts.renamedSite', { name: updated.name }))
    await siteStore.fetchSites()
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.toasts.renameSiteFailed'))
  } finally {
    savingSiteName.value = false
  }
}

async function loadPortalDetail() {
  if (!isSubSite.value || !parentSiteId.value || !siteId.value) return
  loadingPortal.value = true
  portalLoadError.value = null
  try {
    const res = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/portals/${siteId.value}`,
    )
    portal.value = res
    if (!portalFormTouched.value) {
      portalNameDraft.value = res.name
      portalDescDraft.value = res.description || ''
    }
    if (activeTab.value === 'endpoints' && res.parentVpnMode === 'MANAGED' && !parentVpnLoaded.value) {
      void loadParentVpnPeers()
    }
  } catch (e) {
    portalLoadError.value = e instanceof Error ? e.message : t('siteAdmin.settings.subSite.toasts.loadFailed')
    toast.error(e, t('siteAdmin.settings.subSite.toasts.loadFailed'))
  } finally {
    loadingPortal.value = false
  }
}

async function loadParentVpnPeers() {
  if (!parentSiteId.value) return
  loadingParentVpn.value = true
  parentVpnError.value = null
  try {
    const res = await apiRequest<SiteVpnDetails>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/vpn/peers`,
    )
    parentVpnPeers.value = res.peers || []
    parentVpnLoaded.value = true
  } catch (e) {
    parentVpnError.value = e instanceof Error ? e.message : t('siteAdmin.settings.subSite.toasts.loadPeersFailed')
  } finally {
    loadingParentVpn.value = false
  }
}

async function savePortalGeneral() {
  if (!portal.value || !parentSiteId.value || savingPortal.value) return
  portalFormSubmitted.value = true
  const nErr = validateRequiredText(portalNameDraft.value, t('siteAdmin.settings.subSite.nameField'), { min: 1, max: 120 })
  const dErr = validateOptionalText(portalDescDraft.value, t('siteAdmin.settings.subSite.descriptionField'), 500)
  if (nErr || dErr) {
    toast.error(nErr || dErr || t('siteAdmin.members.validationErrorTitle'), t('siteAdmin.members.validationErrorTitle'))
    return
  }
  savingPortal.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/portals/${portal.value.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          name: portalNameDraft.value.trim(),
          description: portalDescDraft.value.trim(),
        }),
      },
    )
    portal.value = updated
    portalNameDraft.value = updated.name
    portalDescDraft.value = updated.description || ''
    portalFormTouched.value = false
    portalFormSubmitted.value = false
    toast.success(t('siteAdmin.settings.subSite.toasts.saved', { name: updated.name }))
    await siteStore.fetchSites()
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.subSite.toasts.saveFailed'))
  } finally {
    savingPortal.value = false
  }
}

function requestToggleService(svc: ServiceDef) {
  if (!portal.value || savingPortal.value) return
  if (!portal.value[svc.parentKey] && !portal.value[svc.key]) return
  const enabling = !portal.value[svc.key]
  pendingConfirm.value = {
    title: enabling
      ? t('siteAdmin.settings.subSite.services.confirmEnableTitle', { service: svc.name })
      : t('siteAdmin.settings.subSite.services.confirmDisableTitle', { service: svc.name }),
    itemName: `${portal.value.name} (${svc.name})`,
    description: enabling
      ? t('siteAdmin.settings.subSite.services.confirmEnableDesc', { service: svc.name })
      : t('siteAdmin.settings.subSite.services.confirmDisableDesc', { service: svc.name }),
    confirmLabel: enabling
      ? t('siteAdmin.settings.subSite.services.confirmEnableTitle', { service: svc.name })
      : t('siteAdmin.settings.subSite.services.confirmDisableTitle', { service: svc.name }),
    tone: enabling ? 'success' : 'warning',
    run: () => toggleService(svc.key),
  }
}

async function toggleService(key: ServiceKey) {
  if (!portal.value || !parentSiteId.value || savingPortal.value) return
  savingPortal.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/portals/${portal.value.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({
          [key]: !portal.value[key],
        }),
      },
    )
    portal.value = updated
    toast.success(t('siteAdmin.settings.subSite.toasts.servicesUpdated', { name: updated.name }))
    await siteStore.fetchSites()
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.subSite.toasts.servicesUpdateFailed'))
  } finally {
    savingPortal.value = false
  }
}

async function persistEndpoints(
  endpointsPayload: Array<{ vpnPeerId?: string; cidr?: string; label?: string }>,
  successMsg: string,
) {
  if (!portal.value || !parentSiteId.value || savingEndpoints.value) return
  savingEndpoints.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/portals/${portal.value.id}/endpoints`,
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
    await siteStore.fetchSites()
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.subSite.toasts.endpointsUpdateFailed'))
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
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.peerAttached', { name: peer.name }))
}

async function removeManagedPeer(endpointId: string, label: string) {
  if (!portal.value || savingEndpoints.value) return
  const next = portal.value.endpoints
    .filter((ep) => ep.id !== endpointId && Boolean(ep.vpnPeerId))
    .map((ep) => ({ vpnPeerId: ep.vpnPeerId, label: ep.label }))
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.peerDetached', { name: label }))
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
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.cidrAdded', { cidr: cidrVal }))
  newCidr.value = ''
  newCidrLabel.value = ''
  cidrSubmitted.value = false
}

async function removeManualCidr(endpointId: string, cidr: string) {
  if (!portal.value || savingEndpoints.value) return
  const next = portal.value.endpoints
    .filter((ep) => ep.id !== endpointId)
    .map((ep) => ({ cidr: ep.cidr, label: ep.label }))
  await persistEndpoints(next, t('siteAdmin.settings.subSite.toasts.cidrRemoved', { cidr }))
}

function requestTogglePortalActive() {
  if (!portal.value || togglingPortalActive.value) return
  const activating = !portal.value.isActive
  pendingConfirm.value = {
    title: activating
      ? t('siteAdmin.settings.subSite.lifecycle.activateTitle')
      : t('siteAdmin.settings.subSite.lifecycle.deactivateTitle'),
    itemName: portal.value.name,
    description: activating
      ? t('siteAdmin.settings.subSite.lifecycle.activateConfirmDesc')
      : t('siteAdmin.settings.subSite.lifecycle.deactivateConfirmDesc'),
    confirmLabel: activating
      ? t('siteAdmin.settings.subSite.lifecycle.activateTitle')
      : t('siteAdmin.settings.subSite.lifecycle.deactivateTitle'),
    tone: activating ? 'success' : 'warning',
    run: togglePortalActive,
  }
}

async function togglePortalActive() {
  if (!portal.value || !parentSiteId.value || togglingPortalActive.value) return
  const cur = portal.value
  togglingPortalActive.value = true
  try {
    const updated = await apiRequest<PortalDetail>(
      `/api/v1/iam/sites/${parentSiteId.value}/operator/portals/${cur.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({ isActive: !cur.isActive }),
      },
    )
    portal.value = updated
    toast.success(
      cur.isActive
        ? t('siteAdmin.settings.subSite.toasts.deactivated', { name: cur.name })
        : t('siteAdmin.settings.subSite.toasts.activated', { name: cur.name }),
    )
    await siteStore.fetchSites()
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.subSite.toasts.stateUpdateFailed'))
  } finally {
    togglingPortalActive.value = false
  }
}

async function confirmDeletePortal() {
  const cur = portal.value
  const parentId = parentSiteId.value
  showDeletePortalModal.value = false
  if (!cur || !parentId) return
  try {
    const res = await apiRequest<{ warnings?: string[] }>(
      `/api/v1/iam/sites/${parentId}/operator/portals/${cur.id}`,
      { method: 'DELETE' },
    )
    toast.success(t('siteAdmin.settings.subSite.toasts.deleted', { name: cur.name }))
    if (res?.warnings?.length) {
      toast.warning(res.warnings.join(' '))
    }
    await siteStore.fetchSites()
    await router.push(`/sites/${parentId}/manage/sub-sites`)
  } catch (e) {
    toast.error(e, t('siteAdmin.settings.subSite.toasts.deleteFailed'))
  }
}

watch([siteId, parentSiteId, isSubSite], () => {
  siteNameTouched.value = false
  siteNameSubmitted.value = false
  portal.value = null
  portalLoadError.value = null
  portalFormTouched.value = false
  portalFormSubmitted.value = false
  parentVpnPeers.value = []
  parentVpnLoaded.value = false
  parentVpnError.value = null
  selectedPeerId.value = ''
  newCidr.value = ''
  newCidrLabel.value = ''
  cidrSubmitted.value = false
  if (isSubSite.value && parentSiteId.value) {
    void loadPortalDetail()
  } else if (site.value) {
    siteNameDraft.value = site.value.name
  }
})

onMounted(async () => {
  if (siteStore.sites.length === 0) {
    await siteStore.fetchSites()
  }
  if (isSubSite.value && parentSiteId.value) {
    await loadPortalDetail()
  }
})
</script>

<template>
  <div v-if="showSkeleton" aria-busy="true" class="w-full space-y-5 sm:space-y-6">
    <div class="space-y-2">
      <div class="h-6 w-48 animate-pulse rounded bg-slate-800" />
      <div class="h-3.5 w-72 max-w-full animate-pulse rounded bg-slate-800/70" />
    </div>
    <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    <div class="h-40 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
  </div>

  <!-- Physical Site Settings & Tunnel Details -->
  <div v-else-if="site && !isSubSite" class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.settings.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.settings.subtitle') }}
        </p>
      </div>
      <div class="flex items-center gap-2">
        <StatusBadge :status="site.status" size="sm" />
        <span
          class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300"
        >
          {{ site.isActive ? t('common.status.ACTIVE') : t('common.status.INACTIVE') }}
        </span>
      </div>
    </div>

    <!-- General Settings & Site Rename -->
    <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div>
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.generalTitle') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('siteAdmin.settings.generalDesc') }}</p>
      </div>

      <form novalidate class="flex flex-col gap-2.5 sm:flex-row sm:items-end" @submit.prevent="saveSiteName">
        <div class="w-full sm:max-w-md sm:flex-1">
          <label for="operator-site-name" class="mb-1 block text-xs text-slate-400">
            {{ t('siteAdmin.settings.siteNameLabel') }}
          </label>
          <input
            id="operator-site-name"
            v-model="siteNameDraft"
            type="text"
            maxlength="100"
            class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
            :class="siteNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
            @blur="siteNameTouched = true"
          />
          <p v-if="siteNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ siteNameErr }}</p>
        </div>
        <button
          type="submit"
          :disabled="savingSiteName || siteNameDraft.trim() === site.name"
          class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold leading-none text-slate-950 transition hover:bg-amber-400 disabled:opacity-50"
        >
          {{ savingSiteName ? t('siteAdmin.settings.saving') : t('siteAdmin.settings.saveName') }}
        </button>
      </form>

      <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-3">
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.siteSlug') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200" :title="site.slug || '-'">{{ site.slug || '-' }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.siteRole') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.role }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.settings.createdAt') }}</dt>
          <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(site.createdAt) }}</dd>
        </div>
      </dl>
    </section>

    <!-- Tunnel Status & Handshake Telemetry -->
    <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
      <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div class="flex items-center gap-2 text-sm font-semibold text-white">
          <Activity class="h-4 w-4 text-amber-400" aria-hidden="true" />
          {{ t('siteAdmin.tunnel.statusTitle') }}
        </div>
        <div class="flex items-center gap-2">
          <StatusBadge :status="site.status" size="sm" />
          <span
            class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300"
          >
            {{ site.isActive ? t('common.status.ACTIVE') : t('common.status.INACTIVE') }}
          </span>
        </div>
      </div>

      <dl class="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2 sm:gap-4 lg:grid-cols-4">
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.settings.vpnMode') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.vpnMode || '-' }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.handshakeState') }}</dt>
          <dd class="mt-1 truncate font-mono text-slate-200">{{ site.handshakeState }}</dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.lastHandshake') }}</dt>
          <dd class="mt-1 font-mono tabular-nums text-slate-200">
            {{ site.lastHandshakeAt ? new Date(site.lastHandshakeAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.tunnel.never') }}
          </dd>
        </div>
        <div class="min-w-0">
          <dt class="text-slate-500">{{ t('siteAdmin.tunnel.allowedLanSubnets') }}</dt>
          <dd class="mt-1 break-words font-mono text-slate-200">
            {{ site.lanSubnets?.length ? site.lanSubnets.join(', ') : '-' }}
          </dd>
        </div>
      </dl>
    </section>
  </div>

  <!-- Sub-Site Settings, Services, Endpoints & Lifecycle -->
  <div v-else-if="site && isSubSite" class="w-full space-y-5 sm:space-y-6">
    <!-- Top Header & Parent Breadcrumb -->
    <div class="space-y-1.5">
      <div v-if="parentSiteId" class="flex flex-wrap items-center gap-2 text-xs text-slate-400">
        <RouterLink
          :to="`/sites/${parentSiteId}/manage/sub-sites`"
          class="inline-flex items-center gap-1 text-slate-400 transition hover:text-amber-300"
        >
          <ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
          {{ site.parentSiteName || t('siteAdmin.tunnel.parentSite') }}
        </RouterLink>
        <span class="text-slate-600">/</span>
        <span class="text-slate-300">{{ t('siteAdmin.subSites.title') }}</span>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
          {{ portal?.name || site.name }}
        </h1>
        <StatusBadge :status="(portal?.status || site.status)" size="sm" />
        <span
          class="rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300"
        >
          {{ (portal ? portal.isActive : site.isActive) ? t('common.status.ACTIVE') : t('common.status.INACTIVE') }}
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

    <!-- Sub-Site Tabs -->
    <div class="no-scrollbar overflow-x-auto border-b border-slate-800">
      <div role="tablist" :aria-label="t('siteAdmin.settings.subSite.tabsAria')" class="flex min-w-max items-center gap-1">
        <button
          v-for="tab in subSiteTabs"
          :key="tab.id"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          class="inline-flex min-h-11 items-center gap-1.5 border-b-2 px-3.5 py-2.5 text-xs font-medium transition sm:min-h-10"
          :class="
            activeTab === tab.id
              ? 'border-amber-400 text-white'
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
    <div v-if="loadingPortal && !portal" aria-busy="true" class="space-y-4">
      <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="h-36 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    </div>

    <!-- Load error -->
    <div
      v-else-if="portalLoadError && !portal"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-start gap-2.5">
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
        <div>
          <p class="font-semibold text-rose-100">{{ t('siteAdmin.settings.subSite.unableToLoad') }}</p>
          <p class="mt-0.5 text-rose-300">{{ portalLoadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadPortalDetail"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <template v-else-if="portal">
      <!-- General & Tunnel Tab -->
      <div v-if="activeTab === 'general'" class="space-y-5">
        <!-- General Info Form -->
        <section class="space-y-4 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div>
            <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.generalTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">{{ t('siteAdmin.settings.subSite.generalDesc') }}</p>
          </div>

          <form novalidate class="space-y-3" @submit.prevent="savePortalGeneral">
            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label for="operator-subsite-name" class="mb-1 block text-xs text-slate-400">
                  {{ t('siteAdmin.settings.subSite.nameLabel') }}
                </label>
                <input
                  id="operator-subsite-name"
                  v-model="portalNameDraft"
                  type="text"
                  maxlength="120"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="portalNameErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  @blur="portalFormTouched = true"
                />
                <p v-if="portalNameErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ portalNameErr }}</p>
              </div>
              <div>
                <label for="operator-subsite-desc" class="mb-1 block text-xs text-slate-400">
                  {{ t('siteAdmin.settings.subSite.descriptionLabel') }}
                </label>
                <input
                  id="operator-subsite-desc"
                  v-model="portalDescDraft"
                  type="text"
                  maxlength="500"
                  :placeholder="t('siteAdmin.settings.subSite.descriptionPlaceholder')"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white"
                  :class="portalDescErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                  @blur="portalFormTouched = true"
                />
                <p v-if="portalDescErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ portalDescErr }}</p>
              </div>
            </div>
            <div>
              <button
                type="submit"
                :disabled="savingPortal"
                class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold leading-none text-slate-950 transition hover:bg-amber-400 disabled:opacity-50 sm:h-9"
              >
                {{ savingPortal ? t('siteAdmin.settings.saving') : t('siteAdmin.settings.subSite.saveSettings') }}
              </button>
            </div>
          </form>

          <dl class="grid grid-cols-1 gap-4 border-t border-slate-800 pt-4 text-xs sm:grid-cols-3">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.parentSite') }}</dt>
              <dd class="mt-1 truncate">
                <RouterLink
                  :to="`/sites/${portal.siteId}/manage/sub-sites`"
                  class="font-medium text-amber-300 hover:text-amber-200 hover:underline"
                >
                  {{ portal.parentSiteName || portal.siteId }}
                </RouterLink>
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.settings.subSite.slug') }}</dt>
              <dd class="mt-1 truncate font-mono text-slate-200">{{ portal.slug }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.settings.createdAt') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(portal.createdAt) }}</dd>
            </div>
          </dl>
        </section>

        <!-- Tunnel Status -->
        <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
          <div class="mb-4 flex flex-wrap items-center justify-between gap-2">
            <div class="flex items-center gap-2 text-sm font-semibold text-white">
              <Activity class="h-4 w-4 text-amber-400" aria-hidden="true" />
              {{ t('siteAdmin.tunnel.statusTitle') }}
            </div>
            <StatusBadge :status="site.status" size="sm" />
          </div>

          <dl class="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2 sm:gap-4 lg:grid-cols-4">
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.siteRole') }}</dt>
              <dd class="mt-1 truncate font-mono text-slate-200">{{ site.role }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.handshakeState') }}</dt>
              <dd class="mt-1 truncate font-mono text-slate-200">{{ site.handshakeState }}</dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.lastHandshake') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">
                {{ site.lastHandshakeAt ? new Date(site.lastHandshakeAt).toLocaleString(localeStore.intlLocale) : t('siteAdmin.tunnel.never') }}
              </dd>
            </div>
            <div class="min-w-0">
              <dt class="text-slate-500">{{ t('siteAdmin.tunnel.attachedVpnEndpoints') }}</dt>
              <dd class="mt-1 font-mono tabular-nums text-slate-200">
                {{ portal.endpoints.length }}
              </dd>
            </div>
          </dl>
        </section>

        <!-- Activation / Deactivation -->
        <section class="flex flex-col gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-white">
              {{ portal.isActive ? t('siteAdmin.settings.subSite.lifecycle.deactivateTitle') : t('siteAdmin.settings.subSite.lifecycle.activateTitle') }}
            </h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{
                portal.isActive
                  ? t('siteAdmin.settings.subSite.lifecycle.deactivateCardDesc')
                  : t('siteAdmin.settings.subSite.lifecycle.activateCardDesc')
              }}
            </p>
          </div>
          <button
            type="button"
            :disabled="togglingPortalActive"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border px-3.5 text-xs font-medium transition disabled:opacity-50 sm:h-9 sm:self-auto"
            :class="
              portal.isActive
                ? 'border-amber-500/40 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25'
                : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
            "
            @click="requestTogglePortalActive"
          >
            <Power class="h-3.5 w-3.5" aria-hidden="true" />
            {{ portal.isActive ? t('siteAdmin.settings.subSite.lifecycle.deactivateTitle') : t('siteAdmin.settings.subSite.lifecycle.activateTitle') }}
          </button>
        </section>

        <!-- Danger Zone: Delete Sub-Site -->
        <section class="flex flex-col gap-3 rounded-xl border border-rose-500/30 bg-rose-500/5 p-4 sm:flex-row sm:items-center sm:justify-between sm:p-5">
          <div class="min-w-0">
            <h2 class="text-sm font-semibold text-rose-200">{{ t('siteAdmin.settings.subSite.lifecycle.deleteTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('siteAdmin.settings.subSite.lifecycle.deleteCardDesc') }}
            </p>
          </div>
          <button
            type="button"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-rose-500/40 bg-rose-500/15 px-3.5 text-xs font-semibold text-rose-200 transition hover:bg-rose-500/25 sm:h-9 sm:self-auto"
            @click="showDeletePortalModal = true"
          >
            <Trash2 class="h-3.5 w-3.5" aria-hidden="true" />
            {{ t('siteAdmin.settings.subSite.lifecycle.deleteTitle') }}
          </button>
        </section>
      </div>

      <!-- Services Tab (Dynamic List-Based View) -->
      <div v-else-if="activeTab === 'services'" class="space-y-4">
        <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="border-b border-slate-800 px-4 py-3.5 sm:px-5">
            <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.services.title') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('siteAdmin.settings.subSite.services.subtitle') }}
            </p>
          </div>
          <div class="divide-y divide-slate-800/70">
            <div
              v-for="svc in subSiteServices"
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
                    {{ portal[svc.key] ? t('siteAdmin.settings.subSite.services.enabled') : t('siteAdmin.settings.subSite.services.disabled') }}
                  </span>
                  <span
                    v-if="!portal[svc.parentKey]"
                    class="rounded-full bg-amber-500/15 px-2 py-0.5 font-mono text-[10px] font-medium text-amber-300"
                  >
                    {{ t('siteAdmin.settings.subSite.services.disabledOnParent') }}
                  </span>
                </div>
                <p class="mt-1 text-xs text-slate-400">{{ svc.description }}</p>
              </div>
              <button
                type="button"
                :disabled="savingPortal || (!portal[svc.parentKey] && !portal[svc.key])"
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
                {{ portal[svc.key] ? t('siteAdmin.settings.subSite.services.disableService') : t('siteAdmin.settings.subSite.services.enableService') }}
              </button>
            </div>
          </div>
        </section>
      </div>

      <!-- VPN Endpoints Tab -->
      <div v-else-if="activeTab === 'endpoints'" class="space-y-5">
        <!-- Live Traffic Summary -->
        <section v-if="portal.tokenStats" class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
          <div class="grid grid-cols-2 lg:grid-cols-4 lg:divide-x lg:divide-slate-800/80">
            <div class="p-3.5 sm:p-4">
              <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.activeStreams') }}</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-white">
                {{ portal.tokenStats.activeStreams }}
              </p>
            </div>
            <div class="border-l border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0">
              <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.trafficReceived') }}</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-emerald-300">
                {{ formatBytes(portal.tokenStats.rxBytes) }}
              </p>
            </div>
            <div class="border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-t-0">
              <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.trafficSent') }}</p>
              <p class="mt-1 font-mono text-base font-semibold tabular-nums text-sky-300">
                {{ formatBytes(portal.tokenStats.txBytes) }}
              </p>
            </div>
            <div class="border-l border-t border-slate-800/80 p-3.5 sm:p-4 lg:border-l-0 lg:border-t-0">
              <p class="text-[11px] text-slate-400">{{ t('siteAdmin.settings.subSite.endpoints.blockedConnections') }}</p>
              <p
                class="mt-1 font-mono text-base font-semibold tabular-nums"
                :class="portal.tokenStats.deniedDialsTotal > 0 ? 'text-amber-300' : 'text-slate-300'"
              >
                {{ portal.tokenStats.deniedDialsTotal }}
              </p>
            </div>
          </div>
        </section>

        <!-- MANAGED parent site: select eligible VPN peers -->
        <template v-if="portal.parentVpnMode === 'MANAGED'">
          <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
            <div class="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.attachTitle') }}</h2>
                <p class="mt-0.5 text-xs text-slate-400">
                  {{ t('siteAdmin.settings.subSite.endpoints.attachDesc') }}
                </p>
              </div>
              <button
                type="button"
                class="hidden h-8 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:inline-flex"
                :disabled="loadingParentVpn"
                @click="loadParentVpnPeers"
              >
                <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingParentVpn }" aria-hidden="true" />
                {{ t('siteAdmin.settings.subSite.endpoints.refreshPeers') }}
              </button>
            </div>

            <div
              v-if="parentVpnError"
              role="alert"
              class="mt-3 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
            >
              {{ parentVpnError }}
            </div>

            <div
              v-else-if="parentVpnLoaded && eligiblePeers.length === 0"
              class="mt-4 rounded-lg border border-slate-800 bg-slate-950/60 p-4 text-xs text-slate-400"
            >
              <p>{{ t('siteAdmin.settings.subSite.endpoints.noEligiblePeers') }}</p>
            </div>

            <form
              v-else
              class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-center"
              @submit.prevent="attachManagedPeer"
            >
              <CustomSelect
                v-model="selectedPeerId"
                :options="unattachedPeerOptions"
                :disabled="loadingParentVpn || unattachedPeerOptions.length === 0"
                :placeholder="
                  loadingParentVpn
                    ? t('siteAdmin.settings.subSite.endpoints.loadingPeers')
                    : unattachedPeerOptions.length === 0
                      ? t('siteAdmin.settings.subSite.endpoints.allAttached')
                      : t('siteAdmin.settings.subSite.endpoints.selectPeerPlaceholder')
                "
                :aria-label="t('siteAdmin.settings.subSite.endpoints.selectPeerAria')"
                class="w-full min-w-0 sm:flex-1"
                trigger-class="h-10"
              />
              <button
                type="submit"
                :disabled="savingEndpoints || !selectedPeerId"
                class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-50"
              >
                <Plus class="h-3.5 w-3.5" aria-hidden="true" />
                {{ t('siteAdmin.settings.subSite.endpoints.attachBtn') }}
              </button>
            </form>
          </section>

          <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
            <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
              <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.attachedListTitle') }}</h2>
              <span class="font-mono text-[11px] tabular-nums text-slate-500">
                {{ t('siteAdmin.settings.subSite.endpoints.attachedCount', { count: portal.endpoints.length }) }}
              </span>
            </div>

            <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
              {{ t('siteAdmin.settings.subSite.endpoints.noAttachedManaged') }}
            </div>

            <div v-else>
              <div class="divide-y divide-slate-800/70 lg:hidden">
                <div
                  v-for="ep in portal.endpoints"
                  :key="ep.id"
                  class="flex items-center justify-between gap-3 p-4 text-xs"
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
                    {{ t('siteAdmin.settings.subSite.endpoints.detach') }}
                  </button>
                </div>
              </div>

              <div class="hidden overflow-x-auto lg:block">
                <table class="w-full text-left text-xs">
                  <thead class="border-b border-slate-800 text-slate-400">
                    <tr>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('siteAdmin.settings.subSite.endpoints.colEndpoint') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAllowedIp') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAttached') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('siteAdmin.members.table.actions') }}</th>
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
                          @click="removeManagedPeer(ep.id, ep.label)"
                        >
                          {{ t('siteAdmin.settings.subSite.endpoints.detach') }}
                        </button>
                      </td>
                    </tr>
                  </tbody>
                </table>
              </div>
            </div>
          </section>
        </template>

        <!-- EXTERNAL parent site: manual IPv4/CIDR allowlist -->
        <template v-else>
          <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
            <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.addCidrTitle') }}</h2>
            <p class="mt-0.5 text-xs text-slate-400">
              {{ t('siteAdmin.settings.subSite.endpoints.addCidrDesc') }}
            </p>
            <p v-if="portal.parentLanSubnets?.length" class="mt-2 font-mono text-[11px] text-slate-300">
              {{ t('siteAdmin.settings.subSite.endpoints.parentLanSubnets', { subnets: portal.parentLanSubnets.join(', ') }) }}
            </p>

            <form
              novalidate
              class="mt-4 flex flex-col gap-2.5 sm:flex-row sm:items-start"
              @submit.prevent="addManualCidr"
            >
              <div class="w-full sm:flex-1">
                <label for="operator-subsite-new-cidr" class="mb-1 block text-xs text-slate-400">
                  {{ t('siteAdmin.settings.subSite.endpoints.ipv4OrCidrLabel') }}
                </label>
                <input
                  id="operator-subsite-new-cidr"
                  v-model="newCidr"
                  :placeholder="cidrPlaceholder"
                  class="h-10 w-full rounded-lg border bg-slate-950 px-3 font-mono text-xs text-white"
                  :class="newCidrErr ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-amber-400'"
                />
                <p v-if="newCidrErr" role="alert" class="mt-1 text-[11px] text-rose-400">{{ newCidrErr }}</p>
              </div>
              <div class="w-full sm:w-56">
                <label for="operator-subsite-new-cidr-label" class="mb-1 block text-xs text-slate-400">
                  {{ t('siteAdmin.settings.subSite.endpoints.labelOptional') }}
                </label>
                <input
                  id="operator-subsite-new-cidr-label"
                  v-model="newCidrLabel"
                  :placeholder="t('siteAdmin.settings.subSite.endpoints.labelPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 text-xs text-white focus:border-amber-400"
                />
              </div>
              <div class="sm:pt-5">
                <button
                  type="submit"
                  :disabled="savingEndpoints"
                  class="inline-flex h-10 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-50 sm:w-auto"
                >
                  <Plus class="h-3.5 w-3.5" aria-hidden="true" />
                  {{ t('siteAdmin.settings.subSite.endpoints.addEndpointBtn') }}
                </button>
              </div>
            </form>
          </section>

          <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
            <div class="flex items-center justify-between border-b border-slate-800 px-4 py-3 sm:px-5">
              <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.settings.subSite.endpoints.configuredListTitle') }}</h2>
              <span class="font-mono text-[11px] tabular-nums text-slate-500">
                {{ t('siteAdmin.settings.subSite.endpoints.configuredCount', { count: portal.endpoints.length }) }}
              </span>
            </div>

            <div v-if="portal.endpoints.length === 0" class="px-4 py-6 text-center text-xs text-slate-500">
              {{ t('siteAdmin.settings.subSite.endpoints.noConfiguredManual') }}
            </div>

            <div v-else>
              <div class="divide-y divide-slate-800/70 lg:hidden">
                <div
                  v-for="ep in portal.endpoints"
                  :key="ep.id"
                  class="flex items-center justify-between gap-3 p-4 text-xs"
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
                    {{ t('siteAdmin.members.remove') }}
                  </button>
                </div>
              </div>

              <div class="hidden overflow-x-auto lg:block">
                <table class="w-full text-left text-xs">
                  <thead class="border-b border-slate-800 text-slate-400">
                    <tr>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium sm:px-5">{{ t('siteAdmin.settings.subSite.endpoints.colLabel') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAllowedIp') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('siteAdmin.settings.subSite.endpoints.colAdded') }}</th>
                      <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium sm:px-5">{{ t('siteAdmin.members.table.actions') }}</th>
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
                          {{ t('siteAdmin.members.remove') }}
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
      :open="showDeletePortalModal"
      :title="t('siteAdmin.settings.subSite.lifecycle.deleteTitle')"
      :item-name="portal?.name || ''"
      :description="t('siteAdmin.settings.subSite.lifecycle.deleteModalDesc')"
      :confirm-label="t('siteAdmin.settings.subSite.lifecycle.deleteTitle')"
      :require-confirm-text="portal?.slug || ''"
      :confirm-input-label="t('siteAdmin.settings.subSite.lifecycle.deleteConfirmInputLabel')"
      @close="showDeletePortalModal = false"
      @confirm="confirmDeletePortal"
    />
  </div>
</template>
