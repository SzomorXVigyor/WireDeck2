<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ChevronRight, Minus, Plus, Server, Share2, ShieldCheck, X } from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import { useSiteStore } from '../../stores/sites'
import { formatHandshakeState } from '../../utils/format'
import { firstError, validateCidrList, validateOptionalText, validateRequiredText, validateSlug } from '../../utils/validation'
import type { PortalDetail, PortalSummary, Site, VpnMode, VpnNode } from '../../types/iam'
import StatusBadge from '../../components/StatusBadge.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import WireguardConfEditor from '../../components/WireguardConfEditor.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const { t } = useI18n()

type ServiceKey = 'webviewEnabled' | 'vncEnabled'

interface PlatformServiceDef {
  key: ServiceKey
  name: string
  description: string
  badgeClass: string
}

// Dynamic registry of attachable site services - add future platform services here.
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

const router = useRouter()
const toast = useToastStore()
const siteStore = useSiteStore()
const sites = ref<Site[]>([])
const portals = ref<PortalSummary[]>([])
const vpnNodes = ref<VpnNode[]>([])
const sitesPag = usePagination(sites)
const portalsPag = usePagination(portals)
const loading = ref(true)
const loadError = ref<string | null>(null)

const createSiteModalRef = ref<HTMLElement | null>(null)
const createSiteNameInput = ref<HTMLInputElement | null>(null)
const createSubSiteModalRef = ref<HTMLElement | null>(null)
const createSubSiteNameInput = ref<HTMLInputElement | null>(null)
let previouslyFocused: HTMLElement | null = null

// Create Sub-Site modal state
const showCreateSubSite = ref(false)
const creatingSubSite = ref(false)
const newSubSiteParentId = ref('')
const newSubSiteName = ref('')
const newSubSiteDesc = ref('')
const newSubSiteServices = ref<Record<ServiceKey, boolean>>({
  vncEnabled: true,
  webviewEnabled: true,
})
const newSubSiteActive = ref(true)
const createSubSiteSubmitted = ref(false)

const parentSiteOptions = computed<SelectOption<string>[]>(() =>
  sites.value.map((s) => ({
    value: s.id,
    label: `${s.name} (${s.vpnMode === 'MANAGED' ? t('platformAdmin.sites.mode.managed') : t('platformAdmin.sites.mode.external')})`,
  })),
)

const selectedParentSite = computed(() =>
  sites.value.find((s) => s.id === newSubSiteParentId.value) ?? null,
)

watch(selectedParentSite, (parent) => {
  if (!parent) return
  newSubSiteServices.value = {
    vncEnabled: Boolean(parent.vncEnabled),
    webviewEnabled: Boolean(parent.webviewEnabled),
  }
})

const createSubSiteErrors = computed(() => ({
  parent: !newSubSiteParentId.value ? t('platformAdmin.sites.validation.selectParentSite') : null,
  name: validateRequiredText(newSubSiteName.value, t('platformAdmin.sites.validation.subSiteNameField'), { min: 1, max: 120 }),
  desc: validateOptionalText(newSubSiteDesc.value, t('platformAdmin.sites.validation.descriptionField'), 500),
}))

function openCreateSubSiteModal() {
  createSubSiteSubmitted.value = false
  newSubSiteName.value = ''
  newSubSiteDesc.value = ''
  newSubSiteActive.value = true
  if (!newSubSiteParentId.value && sites.value.length > 0) {
    newSubSiteParentId.value = sites.value[0]!.id
  }
  const parent = selectedParentSite.value
  newSubSiteServices.value = {
    vncEnabled: Boolean(parent?.vncEnabled),
    webviewEnabled: Boolean(parent?.webviewEnabled),
  }
  showCreateSubSite.value = true
}

function toggleNewSubSiteService(key: ServiceKey) {
  if (!selectedParentSite.value?.[key]) return
  newSubSiteServices.value = {
    ...newSubSiteServices.value,
    [key]: !newSubSiteServices.value[key],
  }
}

async function createSubSite() {
  if (creatingSubSite.value) return
  createSubSiteSubmitted.value = true
  const err = firstError(createSubSiteErrors.value)
  if (err) {
    toast.error(err, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  const parent = selectedParentSite.value
  if (!parent) return
  creatingSubSite.value = true
  try {
    const created = await apiRequest<PortalDetail>(`/api/v1/iam/admin/sites/${parent.id}/portals`, {
      method: 'POST',
      body: JSON.stringify({
        name: newSubSiteName.value.trim(),
        description: newSubSiteDesc.value.trim(),
        vncEnabled: Boolean(parent.vncEnabled && newSubSiteServices.value.vncEnabled),
        webviewEnabled: Boolean(parent.webviewEnabled && newSubSiteServices.value.webviewEnabled),
        isActive: newSubSiteActive.value,
      }),
    })
    showCreateSubSite.value = false
    toast.success(t('platformAdmin.sites.toast.createdSubSite', { name: created.name }))
    void siteStore.fetchSites()
    await router.push(`/admin/sites/${parent.id}/sub-sites/${created.id}?tab=endpoints`)
  } catch (e) {
    toast.error(e, t('platformAdmin.sites.toast.createSubSiteFailed'))
  } finally {
    creatingSubSite.value = false
  }
}

// Create Site modal state
const showCreate = ref(false)
const newName = ref('')
const newSlug = ref('')
const newVpnMode = ref<VpnMode>('MANAGED')
const newVpnNodeId = ref('')
const newTunnelNodeId = ref('')
const newVpnSubnet = ref('172.22.0.0/16')
const newVpnPort = ref('')
const newVpnMtu = ref('1420')
const newConf = ref('')
const newOverrideSubnets = ref('')
const needsNarrowing = ref(false)

const vpnCapableNodes = computed(() => vpnNodes.value.filter((n) => n.enableVpnServers))
const tunnelCapableNodes = computed(() => vpnNodes.value.filter((n) => n.enableTunnels))

const VPN_SUBNET_OPTIONS: readonly SelectOption[] = Array.from({ length: 10 }, (_, idx) => {
  const octet = 20 + idx
  const cidr = `172.${octet}.0.0/16`
  return { value: cidr, label: cidr }
})

const vpnNodeOptions = computed<SelectOption[]>(() =>
  vpnCapableNodes.value.map((n) => ({
    value: n.id,
    label: `${n.name} (${n.label || n.accessHost})`,
    disabled: !n.isActive,
  })),
)

const tunnelNodeOptions = computed<SelectOption[]>(() =>
  tunnelCapableNodes.value.map((n) => ({
    value: n.id,
    label: `${n.name} (${n.label || n.accessHost})`,
    disabled: !n.isActive,
  })),
)
const newServices = ref<Record<ServiceKey, boolean>>({
  webviewEnabled: true,
  vncEnabled: true,
})
const newActivate = ref(true)
const createWarnings = ref<string[]>([])
const creating = ref(false)
const createSubmitted = ref(false)
const createTouched = ref<Record<string, boolean>>({})

const createErrors = computed(() => {
  const isManaged = newVpnMode.value === 'MANAGED'
  return {
    name: validateRequiredText(newName.value, t('platformAdmin.sites.validation.siteNameField'), { min: 2, max: 100 }),
    slug: newSlug.value.trim() ? validateSlug(newSlug.value, t('platformAdmin.sites.validation.slugField')) : null,
    subnet: isManaged
      ? /^\d{1,3}\.\d{1,3}\.0\.0\/16$/.test(newVpnSubnet.value.trim())
        ? null
        : t('platformAdmin.sites.validation.invalidSubnet16')
      : null,
    conf: !isManaged && !newConf.value.trim() ? t('platformAdmin.sites.validation.confRequired') : null,
    subnets: !isManaged
      ? needsNarrowing.value && !newOverrideSubnets.value.trim()
        ? t('platformAdmin.sites.validation.narrowingRequired')
        : validateCidrList(newOverrideSubnets.value, t('platformAdmin.sites.validation.lanSubnetsField'))
      : null,
  }
})

function showCreateErr(field: 'name' | 'slug' | 'subnet' | 'conf' | 'subnets'): string | null {
  return createSubmitted.value || createTouched.value[field] ? createErrors.value[field] : null
}

async function loadVpnNodes() {
  try {
    const res = await apiRequest<{ nodes: VpnNode[] }>('/api/v1/iam/admin/vpn-nodes')
    vpnNodes.value = res.nodes || []
    if (!newVpnNodeId.value && vpnCapableNodes.value.length > 0) {
      const preferred =
        vpnCapableNodes.value.find((n) => n.isActive && n.online) ||
        vpnCapableNodes.value.find((n) => n.isActive) ||
        vpnCapableNodes.value[0]
      if (preferred) newVpnNodeId.value = preferred.id
    }
    if (!newTunnelNodeId.value && tunnelCapableNodes.value.length > 0) {
      const preferred =
        tunnelCapableNodes.value.find((n) => n.isActive && n.online) ||
        tunnelCapableNodes.value.find((n) => n.isActive) ||
        tunnelCapableNodes.value[0]
      if (preferred) newTunnelNodeId.value = preferred.id
    }
  } catch {
    // non-fatal
  }
}

function openCreateModal() {
  createSubmitted.value = false
  createTouched.value = {}
  createWarnings.value = []
  needsNarrowing.value = false
  newVpnMode.value = 'MANAGED'
  newVpnSubnet.value = '172.22.0.0/16'
  newVpnPort.value = ''
  newVpnMtu.value = '1420'
  showCreate.value = true
  void loadVpnNodes()
}

async function loadSites() {
  loading.value = true
  loadError.value = null
  try {
    const [sRes, pRes] = await Promise.all([
      apiRequest<{ sites: Site[] }>('/api/v1/iam/admin/sites'),
      apiRequest<{ portals: PortalSummary[] }>('/api/v1/iam/admin/portals'),
    ])
    sites.value = sRes.sites || []
    portals.value = pRes.portals || []
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : t('platformAdmin.sites.toast.loadFailed')
    toast.error(err, t('platformAdmin.sites.toast.loadFailed'))
  } finally {
    loading.value = false
  }
}

function trapFocusIn(container: HTMLElement | null, e: KeyboardEvent) {
  if (!container) return
  const focusables = Array.from(
    container.querySelectorAll<HTMLElement>(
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

watch(showCreate, async (isOpen) => {
  if (isOpen) {
    previouslyFocused = document.activeElement as HTMLElement | null
    await nextTick()
    createSiteNameInput.value?.focus()
  } else if (!showCreateSubSite.value && previouslyFocused) {
    previouslyFocused.focus()
    previouslyFocused = null
  }
})

watch(showCreateSubSite, async (isOpen) => {
  if (isOpen) {
    previouslyFocused = document.activeElement as HTMLElement | null
    await nextTick()
    createSubSiteNameInput.value?.focus()
  } else if (!showCreate.value && previouslyFocused) {
    previouslyFocused.focus()
    previouslyFocused = null
  }
})

function onKeydown(e: KeyboardEvent) {
  if (!showCreate.value && !showCreateSubSite.value) return
  if (e.key === 'Escape') {
    if (document.querySelector('[role="listbox"]')) return
    if (showCreate.value) showCreate.value = false
    if (showCreateSubSite.value) showCreateSubSite.value = false
    return
  }
  if (e.key === 'Tab') {
    if (showCreate.value) trapFocusIn(createSiteModalRef.value, e)
    else if (showCreateSubSite.value) trapFocusIn(createSubSiteModalRef.value, e)
  }
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  void loadSites()
  void loadVpnNodes()
})
onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})

function toggleNewService(key: ServiceKey) {
  newServices.value = {
    ...newServices.value,
    [key]: !newServices.value[key],
  }
}

async function createSite() {
  createSubmitted.value = true
  const vErr = firstError(createErrors.value)
  if (vErr) {
    toast.error(vErr, t('siteAdmin.members.validationErrorTitle'))
    return
  }
  createWarnings.value = []
  creating.value = true
  try {
    const body: Record<string, unknown> = {
      name: newName.value.trim(),
      slug: newSlug.value.trim() || undefined,
      vpnMode: newVpnMode.value,
      vncEnabled: newServices.value.vncEnabled,
      webviewEnabled: newServices.value.webviewEnabled,
      activate: newActivate.value,
    }
    if (newTunnelNodeId.value) body.tunnelNodeId = newTunnelNodeId.value
    if (newVpnMode.value === 'MANAGED') {
      body.vpnSubnetCidr = newVpnSubnet.value.trim()
      if (newVpnNodeId.value) body.vpnNodeId = newVpnNodeId.value
      const parsedPort = Number.parseInt(newVpnPort.value.trim(), 10)
      if (!Number.isNaN(parsedPort) && parsedPort > 0) body.vpnListenPort = parsedPort
      const parsedMtu = Number.parseInt(newVpnMtu.value.trim(), 10)
      if (!Number.isNaN(parsedMtu) && parsedMtu >= 1280 && parsedMtu <= 1420) body.vpnMtu = parsedMtu
    } else {
      const overrides = newOverrideSubnets.value
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
      body.wireguardConf = newConf.value
      if (overrides.length) body.overrideAllowedIPs = overrides
    }

    const res = await apiRequest<{ site: Site; warnings?: string[] }>('/api/v1/iam/admin/sites', {
      method: 'POST',
      body: JSON.stringify(body),
    })
    createWarnings.value = res.warnings || []
    showCreate.value = false
    newName.value = ''
    newSlug.value = ''
    newConf.value = ''
    newOverrideSubnets.value = ''
    needsNarrowing.value = false
    toast.success(t('platformAdmin.sites.toast.createdSite', { name: res.site.name }))
    if (res.warnings?.length) {
      toast.warning(res.warnings.join(' '))
    }
    await loadSites()
  } catch (err) {
    if (err instanceof ApiError && err.isCatchAllAllowedIPs()) {
      needsNarrowing.value = true
      toast.warning(
        t('platformAdmin.sites.toast.narrowingMsg'),
        t('platformAdmin.sites.toast.narrowingTitle'),
      )
    } else {
      toast.error(err, t('platformAdmin.sites.toast.createSiteFailed'))
    }
  } finally {
    creating.value = false
  }
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('platformAdmin.sites.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('platformAdmin.sites.subtitle') }}
        </p>
      </div>
      <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
        <button
          v-if="sites.length > 0"
          type="button"
          class="inline-flex h-10 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3.5 text-xs font-semibold text-indigo-200 transition hover:bg-indigo-500/25 sm:h-9 sm:w-auto"
          @click="openCreateSubSiteModal"
        >
          <Share2 class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('platformAdmin.sites.createSubSite') }}
        </button>
        <button
          type="button"
          class="inline-flex h-10 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:h-9 sm:w-auto"
          @click="openCreateModal"
        >
          <Plus class="h-4 w-4" aria-hidden="true" />
          {{ t('platformAdmin.sites.onboardSite') }}
        </button>
      </div>
    </div>

    <div
      v-if="loadError && sites.length === 0"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <span>{{ loadError }}</span>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadSites"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Loading Skeleton -->
      <div v-if="loading && sites.length === 0" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 3" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
          <div class="space-y-2">
            <div class="h-4 w-44 rounded bg-slate-800" />
            <div class="h-3 w-52 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-24 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <template v-else>
        <!-- Mobile & Tablet Cards (< lg) -->
        <div class="divide-y divide-slate-800/70 lg:hidden">
          <div v-for="s in sitesPag.paginatedItems.value" :key="s.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-1.5">
                  <RouterLink
                    :to="`/admin/sites/${s.id}`"
                    class="truncate text-sm font-semibold text-white transition hover:text-indigo-300"
                  >
                    {{ s.name }}
                  </RouterLink>
                  <span
                    class="rounded px-1.5 py-0.5 font-mono text-[10px]"
                    :class="s.vpnMode === 'MANAGED' ? 'bg-indigo-500/20 text-indigo-300' : 'bg-slate-800 text-slate-400'"
                  >
                    {{ s.vpnMode === 'MANAGED' ? t('platformAdmin.sites.mode.managed') : t('platformAdmin.sites.mode.external') }}
                  </span>
                </div>
                <p v-if="s.wireguard" class="mt-0.5 truncate font-mono text-[11px] text-slate-400">
                  {{ s.wireguard.endpointHost }}:{{ s.wireguard.endpointPort }}
                </p>
              </div>
              <StatusBadge :status="s.status" size="sm" class="shrink-0" />
            </div>

            <div class="flex flex-wrap items-center justify-between gap-2 pt-0.5">
              <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
                <template v-for="svc in platformServices" :key="svc.key">
                  <span v-if="s[svc.key]" class="rounded px-2 py-0.5 font-medium" :class="svc.badgeClass">
                    {{ svc.name }}
                  </span>
                </template>
                <span v-if="!platformServices.some((svc) => s[svc.key])" class="text-slate-500">
                  {{ t('platformAdmin.sites.noServices') }}
                </span>
              </div>
              <RouterLink
                :to="`/admin/sites/${s.id}`"
                class="inline-flex h-10 shrink-0 items-center justify-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3.5 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-8 sm:text-[11px]"
              >
                {{ t('platformAdmin.sites.manage') }}
                <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
              </RouterLink>
            </div>
          </div>
          <div v-if="sites.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.sites.emptySites') }}
          </div>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.site') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.vpnModeEndpoint') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.attachedServices') }}</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium">{{ t('platformAdmin.sites.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="s in sitesPag.paginatedItems.value" :key="s.id" class="hover:bg-slate-800/30">
                <td class="max-w-[240px] px-4 py-3">
                  <RouterLink
                    :to="`/admin/sites/${s.id}`"
                    class="block truncate font-medium text-white transition hover:text-indigo-300"
                    :title="s.name"
                  >
                    {{ s.name }}
                  </RouterLink>
                  <p class="truncate font-mono text-[11px] text-slate-500">{{ s.slug }}</p>
                </td>
                <td class="max-w-[240px] px-4 py-3 font-mono text-[11px] text-slate-300">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span
                      class="shrink-0 rounded px-1.5 py-0.5 text-[10px]"
                      :class="s.vpnMode === 'MANAGED' ? 'bg-indigo-500/20 text-indigo-300' : 'bg-slate-800 text-slate-400'"
                    >
                      {{ s.vpnMode === 'MANAGED' ? t('platformAdmin.sites.mode.managed') : t('platformAdmin.sites.mode.external') }}
                    </span>
                    <span v-if="s.wireguard" class="truncate">{{ s.wireguard.endpointHost }}:{{ s.wireguard.endpointPort }}</span>
                  </div>
                </td>
                <td class="space-y-1 whitespace-nowrap px-4 py-3">
                  <StatusBadge :status="s.status" size="sm" />
                  <p class="font-mono text-[10px] text-slate-500">
                    {{ s.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }} | {{ formatHandshakeState(s.handshakeState) }}
                  </p>
                </td>
                <td class="px-4 py-3 text-[11px]">
                  <div class="flex flex-wrap gap-1.5">
                    <template v-for="svc in platformServices" :key="svc.key">
                      <span v-if="s[svc.key]" class="rounded px-1.5 py-0.5 font-medium" :class="svc.badgeClass">
                        {{ svc.name }}
                      </span>
                    </template>
                    <span v-if="!platformServices.some((svc) => s[svc.key])" class="text-slate-500">
                      {{ t('platformAdmin.sites.none') }}
                    </span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <RouterLink
                    :to="`/admin/sites/${s.id}`"
                    class="inline-flex h-8 items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
                  >
                    {{ t('platformAdmin.sites.manage') }}
                    <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                  </RouterLink>
                </td>
              </tr>
              <tr v-if="sites.length === 0">
                <td colspan="5" class="px-4 py-8 text-center text-slate-500">{{ t('platformAdmin.sites.emptySites') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="sitesPag.page.value"
          v-model:page-size="sitesPag.pageSize.value"
          :total-items="sitesPag.totalItems.value"
        />
      </template>
    </div>

    <!-- Sub-Sites Section -->
    <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-3 sm:px-5">
        <div class="flex items-center gap-2">
          <Share2 class="h-4 w-4 text-indigo-400" aria-hidden="true" />
          <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.sites.subSitesTitle') }}</h2>
        </div>
        <span class="font-mono text-[11px] tabular-nums text-slate-500">
          {{ t('platformAdmin.sites.totalCount', { count: portals.length }) }}
        </span>
      </div>

      <!-- Loading Skeleton -->
      <div v-if="loading && portals.length === 0" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 2" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
          <div class="space-y-2">
            <div class="h-4 w-40 rounded bg-slate-800" />
            <div class="h-3 w-48 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-24 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <template v-else>
        <!-- Mobile & Tablet Cards (< lg) -->
        <div class="divide-y divide-slate-800/70 lg:hidden">
          <div v-for="p in portalsPag.paginatedItems.value" :key="p.id" class="space-y-2.5 p-4 text-xs">
            <div class="flex items-start justify-between gap-2">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-1.5">
                  <RouterLink
                    :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
                    class="truncate text-sm font-semibold text-white transition hover:text-indigo-300"
                  >
                    {{ p.name }}
                  </RouterLink>
                </div>
                <p class="mt-0.5 truncate text-[11px] text-slate-400">
                  {{ t('platformAdmin.sites.parentLabel') }}
                  <RouterLink
                    :to="`/admin/sites/${p.siteId}`"
                    class="text-slate-300 transition hover:text-indigo-300 hover:underline"
                  >
                    {{ p.parentSiteName || p.siteId }}
                  </RouterLink>
                </p>
              </div>
              <StatusBadge :status="p.status" size="sm" class="shrink-0" />
            </div>

            <div class="flex flex-wrap items-center justify-between gap-2 pt-0.5">
              <div class="flex flex-wrap items-center gap-1.5 text-[11px]">
                <template v-for="svc in platformServices" :key="svc.key">
                  <span v-if="p[svc.key]" class="rounded px-2 py-0.5 font-medium" :class="svc.badgeClass">
                    {{ svc.name }}
                  </span>
                </template>
                <span v-if="!platformServices.some((svc) => p[svc.key])" class="text-slate-500">
                  {{ t('platformAdmin.sites.noServices') }}
                </span>
              </div>
              <RouterLink
                :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
                class="inline-flex h-10 shrink-0 items-center justify-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3.5 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-8 sm:text-[11px]"
              >
                {{ t('platformAdmin.sites.manage') }}
                <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
              </RouterLink>
            </div>
          </div>
          <div v-if="portals.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.sites.emptySubSites') }}
          </div>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="border-b border-slate-800 text-slate-400">
              <tr>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.site') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.parentSite') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('platformAdmin.sites.table.attachedServices') }}</th>
                <th class="whitespace-nowrap px-4 py-3 text-right font-medium">{{ t('platformAdmin.sites.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-slate-800/70">
              <tr v-for="p in portalsPag.paginatedItems.value" :key="p.id" class="hover:bg-slate-800/30">
                <td class="max-w-[240px] px-4 py-3">
                  <RouterLink
                    :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
                    class="block truncate font-medium text-white transition hover:text-indigo-300"
                    :title="p.name"
                  >
                    {{ p.name }}
                  </RouterLink>
                  <p class="truncate font-mono text-[11px] text-slate-500">{{ p.slug }}</p>
                </td>
                <td class="max-w-[200px] px-4 py-3 text-xs text-slate-300">
                  <RouterLink
                    :to="`/admin/sites/${p.siteId}`"
                    class="block truncate transition hover:text-indigo-300 hover:underline"
                    :title="p.parentSiteName || p.siteId"
                  >
                    {{ p.parentSiteName || p.siteId }}
                  </RouterLink>
                </td>
                <td class="space-y-1 whitespace-nowrap px-4 py-3">
                  <StatusBadge :status="p.status" size="sm" />
                  <p class="font-mono text-[10px] text-slate-500">
                    {{ p.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
                  </p>
                </td>
                <td class="px-4 py-3 text-[11px]">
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
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <RouterLink
                    :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
                    class="inline-flex h-8 items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
                  >
                    {{ t('platformAdmin.sites.manage') }}
                    <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                  </RouterLink>
                </td>
              </tr>
              <tr v-if="portals.length === 0">
                <td colspan="5" class="px-4 py-8 text-center text-slate-500">{{ t('platformAdmin.sites.emptySubSites') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="portalsPag.page.value"
          v-model:page-size="portalsPag.pageSize.value"
          :total-items="portalsPag.totalItems.value"
        />
      </template>
    </section>

    <!-- Create Site Modal -->
    <Teleport to="body">
      <div
        v-if="showCreate"
        class="safe-top safe-bottom safe-x fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-xs"
        @click.self="showCreate = false"
      >
        <div class="w-full max-w-xl px-4 py-4">
          <div
            ref="createSiteModalRef"
            role="dialog"
            aria-modal="true"
            aria-labelledby="create-site-modal-title"
            class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          >
            <div class="flex shrink-0 items-center justify-between gap-2 border-b border-slate-800 px-5 py-4 sm:px-6">
              <h2 id="create-site-modal-title" class="text-base font-semibold text-white">
                {{ t('platformAdmin.sites.createSiteModal.title') }}
              </h2>
              <button
                type="button"
                :aria-label="t('common.actions.closeModal')"
                class="flex h-9 w-9 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
                @click="showCreate = false"
              >
                <X class="h-4 w-4" aria-hidden="true" />
              </button>
            </div>
            <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="createSite">
              <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6">
                <div class="grid gap-3 sm:grid-cols-2">
                  <div>
                    <label for="create-site-name" class="mb-1 block text-xs text-slate-400">
                      {{ t('platformAdmin.sites.createSiteModal.siteName') }}
                    </label>
                    <input
                      id="create-site-name"
                      ref="createSiteNameInput"
                      v-model="newName"
                      :placeholder="t('platformAdmin.sites.createSiteModal.siteNamePlaceholder')"
                      class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white sm:h-9"
                      :class="showCreateErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                      @blur="createTouched.name = true"
                    />
                    <p v-if="showCreateErr('name')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showCreateErr('name') }}</p>
                  </div>
                  <div>
                    <label for="create-site-slug" class="mb-1 block text-xs text-slate-400">
                      {{ t('platformAdmin.sites.createSiteModal.slugOptional') }}
                    </label>
                    <input
                      id="create-site-slug"
                      v-model="newSlug"
                      :placeholder="t('platformAdmin.sites.createSiteModal.slugPlaceholder')"
                      class="h-10 w-full rounded-lg border bg-slate-950 px-3 font-mono text-xs text-white sm:h-9"
                      :class="showCreateErr('slug') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                      @blur="createTouched.slug = true"
                    />
                    <p v-if="showCreateErr('slug')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showCreateErr('slug') }}</p>
                  </div>
                </div>

                <!-- VPN Provisioning Mode Switcher -->
                <div>
                  <p class="mb-1.5 text-xs text-slate-400">{{ t('platformAdmin.sites.createSiteModal.provisioningMode') }}</p>
                  <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                    <button
                      type="button"
                      :aria-pressed="newVpnMode === 'MANAGED'"
                      class="flex items-start gap-2.5 rounded-xl border p-3 text-left transition"
                      :class="
                        newVpnMode === 'MANAGED'
                          ? 'border-indigo-500 bg-indigo-500/15 text-white'
                          : 'border-slate-800 bg-slate-950/70 text-slate-400 hover:text-slate-200'
                      "
                      @click="newVpnMode = 'MANAGED'"
                    >
                      <Server class="mt-0.5 h-4 w-4 shrink-0 text-indigo-400" aria-hidden="true" />
                      <div>
                        <p class="text-xs font-semibold">{{ t('platformAdmin.sites.createSiteModal.managedTitle') }}</p>
                        <p class="mt-0.5 text-[11px] text-slate-400">{{ t('platformAdmin.sites.createSiteModal.managedDesc') }}</p>
                      </div>
                    </button>
                    <button
                      type="button"
                      :aria-pressed="newVpnMode === 'EXTERNAL'"
                      class="flex items-start gap-2.5 rounded-xl border p-3 text-left transition"
                      :class="
                        newVpnMode === 'EXTERNAL'
                          ? 'border-indigo-500 bg-indigo-500/15 text-white'
                          : 'border-slate-800 bg-slate-950/70 text-slate-400 hover:text-slate-200'
                      "
                      @click="newVpnMode = 'EXTERNAL'"
                    >
                      <ShieldCheck class="mt-0.5 h-4 w-4 shrink-0 text-sky-400" aria-hidden="true" />
                      <div>
                        <p class="text-xs font-semibold">{{ t('platformAdmin.sites.createSiteModal.externalTitle') }}</p>
                        <p class="mt-0.5 text-[11px] text-slate-400">{{ t('platformAdmin.sites.createSiteModal.externalDesc') }}</p>
                      </div>
                    </button>
                  </div>
                </div>

                <!-- Orchestrator Placement (separate VPN server & tunnel selection) -->
                <div class="grid gap-3" :class="newVpnMode === 'MANAGED' ? 'sm:grid-cols-2' : 'grid-cols-1'">
                  <div v-if="newVpnMode === 'MANAGED'">
                    <p class="mb-1 text-xs text-slate-300">{{ t('platformAdmin.sites.createSiteModal.vpnOrchestrator') }}</p>
                    <CustomSelect
                      v-model="newVpnNodeId"
                      :options="vpnNodeOptions"
                      :placeholder="t('platformAdmin.sites.createSiteModal.vpnOrchestratorPlaceholder')"
                      :aria-label="t('platformAdmin.sites.createSiteModal.vpnOrchestrator')"
                    />
                  </div>
                  <div>
                    <p class="mb-1 text-xs text-slate-300">{{ t('platformAdmin.sites.createSiteModal.tunnelOrchestrator') }}</p>
                    <CustomSelect
                      v-model="newTunnelNodeId"
                      :options="tunnelNodeOptions"
                      :placeholder="t('platformAdmin.sites.createSiteModal.tunnelOrchestratorPlaceholder')"
                      :aria-label="t('platformAdmin.sites.createSiteModal.tunnelOrchestrator')"
                    />
                  </div>
                </div>

                <!-- Managed VPN Options -->
                <div v-if="newVpnMode === 'MANAGED'" class="border-t border-slate-800/80 pt-3.5">
                  <div class="grid gap-3 sm:grid-cols-3">
                    <div class="sm:col-span-2">
                      <p class="mb-1 text-xs text-slate-300">{{ t('platformAdmin.sites.createSiteModal.vpnSubnet') }}</p>
                      <CustomSelect
                        v-model="newVpnSubnet"
                        :options="VPN_SUBNET_OPTIONS"
                        :invalid="Boolean(showCreateErr('subnet'))"
                        :placeholder="t('platformAdmin.sites.createSiteModal.vpnSubnetPlaceholder')"
                        :aria-label="t('platformAdmin.sites.createSiteModal.vpnSubnetAria')"
                      />
                      <p v-if="showCreateErr('subnet')" role="alert" class="mt-1 text-[11px] text-rose-400">{{ showCreateErr('subnet') }}</p>
                    </div>
                    <div>
                      <label for="create-site-udp-port" class="mb-1 block text-xs text-slate-300">
                        {{ t('platformAdmin.sites.createSiteModal.udpPortAuto') }}
                      </label>
                      <input
                        id="create-site-udp-port"
                        v-model="newVpnPort"
                        type="number"
                        :placeholder="t('platformAdmin.sites.createSiteModal.autoPlaceholder')"
                        class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-3 font-mono text-xs text-white focus:border-indigo-500 sm:h-9"
                      />
                    </div>
                  </div>
                </div>

                <!-- External WireGuard Upload -->
                <template v-else>
                  <WireguardConfEditor
                    v-model="newConf"
                    v-model:override-subnets="newOverrideSubnets"
                    :needs-narrowing="needsNarrowing"
                    :warnings="createWarnings"
                  />
                  <p v-if="showCreateErr('conf')" role="alert" class="text-[11px] text-rose-400">{{ showCreateErr('conf') }}</p>
                  <p v-if="showCreateErr('subnets')" role="alert" class="text-[11px] text-rose-400">{{ showCreateErr('subnets') }}</p>
                </template>

                <!-- Dynamic Service List -->
                <div class="space-y-2 border-t border-slate-800/80 pt-3.5">
                  <p class="text-xs font-medium uppercase tracking-wider text-slate-400">
                    {{ t('platformAdmin.sites.createSiteModal.siteServices') }}
                  </p>
                  <div class="divide-y divide-slate-800/80">
                    <div
                      v-for="svc in platformServices"
                      :key="svc.key"
                      class="flex items-center justify-between gap-3 py-2.5"
                    >
                      <div class="min-w-0">
                        <p class="text-xs font-medium text-white">{{ svc.name }}</p>
                        <p class="text-[11px] text-slate-400">{{ svc.description }}</p>
                      </div>
                      <button
                        type="button"
                        class="inline-flex h-9 shrink-0 items-center gap-1 rounded-md border px-3 text-[11px] font-medium transition sm:h-8"
                        :class="
                          newServices[svc.key]
                            ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                            : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                        "
                        @click="toggleNewService(svc.key)"
                      >
                        <Minus v-if="newServices[svc.key]" class="h-3 w-3" aria-hidden="true" />
                        <Plus v-else class="h-3 w-3" aria-hidden="true" />
                        {{ newServices[svc.key] ? t('platformAdmin.sites.createSiteModal.remove') : t('platformAdmin.sites.createSiteModal.add') }}
                      </button>
                    </div>
                  </div>
                </div>

                <label class="inline-flex cursor-pointer items-center gap-2 text-xs text-slate-200">
                  <input v-model="newActivate" type="checkbox" class="h-4 w-4 rounded border-slate-600 bg-slate-950 accent-indigo-500" />
                  {{ t('platformAdmin.sites.createSiteModal.activateRunner') }}
                </label>
              </div>

              <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5 sm:px-6">
                <button
                  type="button"
                  class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 transition hover:bg-slate-800 sm:h-9"
                  @click="showCreate = false"
                >
                  {{ t('common.actions.cancel') }}
                </button>
                <button
                  type="submit"
                  :disabled="creating"
                  class="inline-flex h-10 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white transition hover:bg-indigo-400 disabled:opacity-50 sm:h-9"
                >
                  {{ creating ? t('platformAdmin.sites.createSiteModal.provisioning') : t('platformAdmin.sites.createSiteModal.createSite') }}
                </button>
              </div>
            </form>
          </div>
        </div>
      </div>
    </Teleport>

    <!-- Create Sub-Site Modal -->
    <Teleport to="body">
      <div
        v-if="showCreateSubSite"
        class="safe-top safe-bottom safe-x fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-xs"
        @click.self="showCreateSubSite = false"
      >
        <div class="w-full max-w-lg px-4 py-4">
          <div
            ref="createSubSiteModalRef"
            role="dialog"
            aria-modal="true"
            aria-labelledby="create-subsite-modal-title"
            class="flex max-h-[90dvh] w-full flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl"
          >
            <div class="flex shrink-0 items-center justify-between gap-2 border-b border-slate-800 px-5 py-4 sm:px-6">
              <h2 id="create-subsite-modal-title" class="text-base font-semibold text-white">
                {{ t('platformAdmin.sites.createSubSiteModal.title') }}
              </h2>
              <button
                type="button"
                :aria-label="t('common.actions.closeModal')"
                class="flex h-9 w-9 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white sm:h-8 sm:w-8"
                @click="showCreateSubSite = false"
              >
                <X class="h-4 w-4" aria-hidden="true" />
              </button>
            </div>

            <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="createSubSite">
              <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4 sm:px-6">
                <div>
                  <p class="mb-1 text-xs text-slate-400">{{ t('platformAdmin.sites.createSubSiteModal.parentSite') }}</p>
                  <CustomSelect
                    v-model="newSubSiteParentId"
                    :options="parentSiteOptions"
                    :invalid="Boolean(createSubSiteSubmitted && createSubSiteErrors.parent)"
                    :placeholder="t('platformAdmin.sites.createSubSiteModal.parentSitePlaceholder')"
                    :aria-label="t('platformAdmin.sites.createSubSiteModal.parentSite')"
                  />
                  <p v-if="createSubSiteSubmitted && createSubSiteErrors.parent" role="alert" class="mt-1 text-[11px] text-rose-400">
                    {{ createSubSiteErrors.parent }}
                  </p>
                </div>

                <div>
                  <label for="create-subsite-name" class="mb-1 block text-xs text-slate-400">
                    {{ t('platformAdmin.sites.createSubSiteModal.subSiteName') }}
                  </label>
                  <input
                    id="create-subsite-name"
                    ref="createSubSiteNameInput"
                    v-model="newSubSiteName"
                    :placeholder="t('platformAdmin.sites.createSubSiteModal.subSiteNamePlaceholder')"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white sm:h-9"
                    :class="
                      createSubSiteSubmitted && createSubSiteErrors.name
                        ? 'border-rose-500 focus:border-rose-400'
                        : 'border-slate-700 focus:border-indigo-500'
                    "
                  />
                  <p v-if="createSubSiteSubmitted && createSubSiteErrors.name" role="alert" class="mt-1 text-[11px] text-rose-400">
                    {{ createSubSiteErrors.name }}
                  </p>
                </div>

                <div>
                  <label for="create-subsite-desc" class="mb-1 block text-xs text-slate-400">
                    {{ t('platformAdmin.sites.createSubSiteModal.descriptionOptional') }}
                  </label>
                  <input
                    id="create-subsite-desc"
                    v-model="newSubSiteDesc"
                    :placeholder="t('platformAdmin.sites.createSubSiteModal.descriptionPlaceholder')"
                    class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white sm:h-9"
                    :class="
                      createSubSiteSubmitted && createSubSiteErrors.desc
                        ? 'border-rose-500 focus:border-rose-400'
                        : 'border-slate-700 focus:border-indigo-500'
                    "
                  />
                  <p v-if="createSubSiteSubmitted && createSubSiteErrors.desc" role="alert" class="mt-1 text-[11px] text-rose-400">
                    {{ createSubSiteErrors.desc }}
                  </p>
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
                            v-if="selectedParentSite && !selectedParentSite[svc.key]"
                            class="rounded bg-amber-500/15 px-1.5 py-0.5 font-mono text-[10px] text-amber-300"
                          >
                            {{ t('platformAdmin.sites.createSubSiteModal.disabledOnParent') }}
                          </span>
                        </div>
                        <p class="text-[11px] text-slate-400">{{ svc.description }}</p>
                      </div>
                      <button
                        type="button"
                        :disabled="!selectedParentSite || !selectedParentSite[svc.key]"
                        class="inline-flex h-9 shrink-0 items-center gap-1 rounded-md border px-3 text-[11px] font-medium transition disabled:cursor-not-allowed disabled:opacity-40 sm:h-8"
                        :class="
                          selectedParentSite?.[svc.key] && newSubSiteServices[svc.key]
                            ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                            : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                        "
                        @click="toggleNewSubSiteService(svc.key)"
                      >
                        <Minus v-if="selectedParentSite?.[svc.key] && newSubSiteServices[svc.key]" class="h-3 w-3" aria-hidden="true" />
                        <Plus v-else class="h-3 w-3" aria-hidden="true" />
                        {{ selectedParentSite?.[svc.key] && newSubSiteServices[svc.key] ? t('platformAdmin.sites.createSiteModal.remove') : t('platformAdmin.sites.createSiteModal.add') }}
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
