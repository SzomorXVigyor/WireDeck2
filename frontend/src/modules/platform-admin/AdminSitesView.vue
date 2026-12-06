<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { ChevronRight, Minus, Plus, Server, Share2, ShieldCheck, X } from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import { useSiteStore } from '../../stores/sites'
import { firstError, validateCidrList, validateOptionalText, validateRequiredText, validateSlug } from '../../utils/validation'
import type { PortalDetail, PortalSummary, Site, VpnMode, VpnNode } from '../../types/iam'
import StatusBadge from '../../components/StatusBadge.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import WireguardConfEditor from '../../components/WireguardConfEditor.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

type ServiceKey = 'webviewEnabled' | 'vncEnabled'

interface PlatformServiceDef {
  key: ServiceKey
  name: string
  description: string
  badgeClass: string
}

// Dynamic registry of attachable site services - add future platform services here.
const PLATFORM_SERVICES: PlatformServiceDef[] = [
  {
    key: 'vncEnabled',
    name: 'WebVNC',
    description: 'Browser remote VNC access with server-side authentication',
    badgeClass: 'bg-emerald-500/15 text-emerald-300',
  },
  {
    key: 'webviewEnabled',
    name: 'WebView',
    description: 'Modbus dashboards, controls, TimescaleDB history, and alarms',
    badgeClass: 'bg-sky-500/15 text-sky-300',
  },
]

const router = useRouter()
const toast = useToastStore()
const siteStore = useSiteStore()
const sites = ref<Site[]>([])
const portals = ref<PortalSummary[]>([])
const vpnNodes = ref<VpnNode[]>([])
const sitesPag = usePagination(sites)
const portalsPag = usePagination(portals)
const loading = ref(false)
const loadError = ref<string | null>(null)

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
    label: `${s.name} (${s.vpnMode === 'MANAGED' ? 'Managed VPN' : 'External WG'})`,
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
  parent: !newSubSiteParentId.value ? 'Select a parent site.' : null,
  name: validateRequiredText(newSubSiteName.value, 'Sub-site name', { min: 1, max: 120 }),
  desc: validateOptionalText(newSubSiteDesc.value, 'Description', 500),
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
    toast.error(err, 'Validation Error')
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
    toast.success(`Created sub-site "${created.name}".`)
    void siteStore.fetchSites()
    await router.push(`/admin/sites/${parent.id}/sub-sites/${created.id}?tab=endpoints`)
  } catch (e) {
    toast.error(e, 'Failed to create sub-site')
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
    name: validateRequiredText(newName.value, 'Site name', { min: 2, max: 100 }),
    slug: newSlug.value.trim() ? validateSlug(newSlug.value, 'Slug') : null,
    subnet: isManaged
      ? /^\d{1,3}\.\d{1,3}\.0\.0\/16$/.test(newVpnSubnet.value.trim())
        ? null
        : 'Enter a valid IPv4 /16 subnet (e.g. 172.22.0.0/16).'
      : null,
    conf: !isManaged && !newConf.value.trim() ? 'WireGuard configuration is required.' : null,
    subnets: !isManaged
      ? needsNarrowing.value && !newOverrideSubnets.value.trim()
        ? 'Enter the site LAN subnets to narrow 0.0.0.0/0.'
        : validateCidrList(newOverrideSubnets.value, 'LAN Subnets')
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
    loadError.value = err instanceof Error ? err.message : 'Failed to load sites'
    toast.error(err, 'Failed to load sites')
  } finally {
    loading.value = false
  }
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    if (showCreate.value) showCreate.value = false
    if (showCreateSubSite.value) showCreateSubSite.value = false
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
    toast.error(vErr, 'Validation Error')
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
    toast.success(`Created site "${res.site.name}".`)
    if (res.warnings?.length) {
      toast.warning(res.warnings.join(' '))
    }
    await loadSites()
  } catch (err) {
    if (err instanceof ApiError && err.isCatchAllAllowedIPs()) {
      needsNarrowing.value = true
      toast.warning(
        'Config uses 0.0.0.0/0. Enter the site LAN subnets to narrow AllowedIPs and submit again.',
        'Subnet Narrowing Required',
      )
    } else {
      toast.error(err, 'Failed to create site')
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
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">Sites & Onboarding</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          Onboard sites with a Managed WireGuard VPN server or an External WireGuard config, then manage endpoints, services, and metrics.
        </p>
      </div>
      <div class="flex flex-col gap-2 sm:flex-row sm:items-center">
        <button
          v-if="sites.length > 0"
          type="button"
          class="inline-flex h-9 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3.5 text-xs font-semibold text-indigo-200 transition hover:bg-indigo-500/25 sm:w-auto"
          @click="openCreateSubSiteModal"
        >
          <Share2 class="h-3.5 w-3.5" />
          Create Sub-Site
        </button>
        <button
          type="button"
          class="inline-flex h-9 w-full shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:w-auto"
          @click="openCreateModal"
        >
          <Plus class="h-4 w-4" />
          Onboard Site
        </button>
      </div>
    </div>

    <div
      v-if="loadError && sites.length === 0"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <span>{{ loadError }}</span>
      <button
        type="button"
        class="inline-flex h-8 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3 text-xs font-medium text-rose-100 hover:bg-rose-500/30"
        @click="loadSites"
      >
        Retry
      </button>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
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
                  {{ s.vpnMode === 'MANAGED' ? 'Managed VPN' : 'External WG' }}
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
              <template v-for="svc in PLATFORM_SERVICES" :key="svc.key">
                <span v-if="s[svc.key]" class="rounded px-2 py-0.5 font-medium" :class="svc.badgeClass">
                  {{ svc.name }}
                </span>
              </template>
              <span v-if="!PLATFORM_SERVICES.some((svc) => s[svc.key])" class="text-slate-500">No services</span>
            </div>
            <RouterLink
              :to="`/admin/sites/${s.id}`"
              class="inline-flex h-8 shrink-0 items-center justify-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
            >
              Manage
              <ChevronRight class="h-3.5 w-3.5" />
            </RouterLink>
          </div>
        </div>
        <div v-if="!loading && sites.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          No sites onboarded yet.
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-4 py-3">Site</th>
              <th class="px-4 py-3">VPN Mode & Endpoint</th>
              <th class="px-4 py-3">Status</th>
              <th class="px-4 py-3">Attached Services</th>
              <th class="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="s in sitesPag.paginatedItems.value" :key="s.id" class="hover:bg-slate-800/30">
              <td class="px-4 py-3">
                <RouterLink
                  :to="`/admin/sites/${s.id}`"
                  class="font-medium text-white transition hover:text-indigo-300"
                >
                  {{ s.name }}
                </RouterLink>
                <p class="font-mono text-[11px] text-slate-500">{{ s.slug }}</p>
              </td>
              <td class="px-4 py-3 font-mono text-[11px] text-slate-300">
                <div class="flex flex-wrap items-center gap-1.5">
                  <span
                    class="rounded px-1.5 py-0.5 text-[10px]"
                    :class="s.vpnMode === 'MANAGED' ? 'bg-indigo-500/20 text-indigo-300' : 'bg-slate-800 text-slate-400'"
                  >
                    {{ s.vpnMode === 'MANAGED' ? 'Managed VPN' : 'External WG' }}
                  </span>
                  <span v-if="s.wireguard">{{ s.wireguard.endpointHost }}:{{ s.wireguard.endpointPort }}</span>
                </div>
              </td>
              <td class="space-y-1 px-4 py-3">
                <StatusBadge :status="s.status" size="sm" />
                <p class="font-mono text-[10px] text-slate-500">{{ s.isActive ? 'ACTIVE' : 'STOPPED' }} | {{ s.handshakeState }}</p>
              </td>
              <td class="px-4 py-3 text-[11px]">
                <div class="flex flex-wrap gap-1.5">
                  <template v-for="svc in PLATFORM_SERVICES" :key="svc.key">
                    <span v-if="s[svc.key]" class="rounded px-1.5 py-0.5 font-medium" :class="svc.badgeClass">
                      {{ svc.name }}
                    </span>
                  </template>
                  <span v-if="!PLATFORM_SERVICES.some((svc) => s[svc.key])" class="text-slate-500">None</span>
                </div>
              </td>
              <td class="px-4 py-3 text-right">
                <RouterLink
                  :to="`/admin/sites/${s.id}`"
                  class="inline-flex items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 py-1.5 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
                >
                  Manage
                  <ChevronRight class="h-3.5 w-3.5" />
                </RouterLink>
              </td>
            </tr>
            <tr v-if="!loading && sites.length === 0">
              <td colspan="5" class="px-4 py-8 text-center text-slate-500">No sites onboarded yet.</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="sitesPag.page.value"
        v-model:page-size="sitesPag.pageSize.value"
        :total-items="sitesPag.totalItems.value"
      />
    </div>

    <!-- Sub-Sites Section -->
    <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 px-4 py-3 sm:px-5">
        <div class="flex items-center gap-2">
          <Share2 class="h-4 w-4 text-indigo-400" />
          <h2 class="text-sm font-semibold text-white">Sub-Sites</h2>
        </div>
        <span class="font-mono text-[11px] tabular-nums text-slate-500">{{ portals.length }} total</span>
      </div>

      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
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
                Parent:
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
              <template v-for="svc in PLATFORM_SERVICES" :key="svc.key">
                <span v-if="p[svc.key]" class="rounded px-2 py-0.5 font-medium" :class="svc.badgeClass">
                  {{ svc.name }}
                </span>
              </template>
              <span v-if="!PLATFORM_SERVICES.some((svc) => p[svc.key])" class="text-slate-500">No services</span>
            </div>
            <RouterLink
              :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
              class="inline-flex h-8 shrink-0 items-center justify-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
            >
              Manage
              <ChevronRight class="h-3.5 w-3.5" />
            </RouterLink>
          </div>
        </div>
        <div v-if="!loading && portals.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          No sub-sites created yet.
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-4 py-3">Site</th>
              <th class="px-4 py-3">Parent Site</th>
              <th class="px-4 py-3">Status</th>
              <th class="px-4 py-3">Attached Services</th>
              <th class="px-4 py-3 text-right">Actions</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="p in portalsPag.paginatedItems.value" :key="p.id" class="hover:bg-slate-800/30">
              <td class="px-4 py-3">
                <RouterLink
                  :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
                  class="font-medium text-white transition hover:text-indigo-300"
                >
                  {{ p.name }}
                </RouterLink>
                <p class="font-mono text-[11px] text-slate-500">{{ p.slug }}</p>
              </td>
              <td class="px-4 py-3 text-xs text-slate-300">
                <RouterLink
                  :to="`/admin/sites/${p.siteId}`"
                  class="transition hover:text-indigo-300 hover:underline"
                >
                  {{ p.parentSiteName || p.siteId }}
                </RouterLink>
              </td>
              <td class="space-y-1 px-4 py-3">
                <StatusBadge :status="p.status" size="sm" />
                <p class="font-mono text-[10px] text-slate-500">{{ p.isActive ? 'ACTIVE' : 'STOPPED' }}</p>
              </td>
              <td class="px-4 py-3 text-[11px]">
                <div class="flex flex-wrap gap-1.5">
                  <template v-for="svc in PLATFORM_SERVICES" :key="svc.key">
                    <span v-if="p[svc.key]" class="rounded px-1.5 py-0.5 font-medium" :class="svc.badgeClass">
                      {{ svc.name }}
                    </span>
                  </template>
                  <span v-if="!PLATFORM_SERVICES.some((svc) => p[svc.key])" class="text-slate-500">None</span>
                </div>
              </td>
              <td class="px-4 py-3 text-right">
                <RouterLink
                  :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
                  class="inline-flex items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 py-1.5 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
                >
                  Manage
                  <ChevronRight class="h-3.5 w-3.5" />
                </RouterLink>
              </td>
            </tr>
            <tr v-if="!loading && portals.length === 0">
              <td colspan="5" class="px-4 py-8 text-center text-slate-500">No sub-sites created yet.</td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="portalsPag.page.value"
        v-model:page-size="portalsPag.pageSize.value"
        :total-items="portalsPag.totalItems.value"
      />
    </section>

    <!-- Create Site Modal -->
    <Teleport to="body">
      <div
        v-if="showCreate"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="showCreate = false"
      >
        <div class="max-h-[90dvh] w-full max-w-xl overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl sm:p-6">
          <div class="flex items-center justify-between gap-2">
            <h2 class="text-base font-semibold text-white">Onboard New Site</h2>
            <button
              type="button"
              aria-label="Close modal"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="showCreate = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>
          <form novalidate class="mt-4 space-y-4" @submit.prevent="createSite">
            <div class="grid gap-3 sm:grid-cols-2">
              <div>
                <label class="mb-1 block text-xs text-slate-400">Site Name</label>
                <input
                  v-model="newName"
                  placeholder="Plant Alpha"
                  class="w-full rounded-lg border bg-slate-950 px-3 py-2 text-sm text-white focus:outline-none"
                  :class="showCreateErr('name') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="createTouched.name = true"
                />
                <p v-if="showCreateErr('name')" class="mt-1 text-[11px] text-rose-400">{{ showCreateErr('name') }}</p>
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-400">Slug (optional)</label>
                <input
                  v-model="newSlug"
                  placeholder="auto-generated"
                  class="w-full rounded-lg border bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:outline-none"
                  :class="showCreateErr('slug') ? 'border-rose-500 focus:border-rose-400' : 'border-slate-700 focus:border-indigo-500'"
                  @blur="createTouched.slug = true"
                />
                <p v-if="showCreateErr('slug')" class="mt-1 text-[11px] text-rose-400">{{ showCreateErr('slug') }}</p>
              </div>
            </div>

            <!-- VPN Provisioning Mode Switcher -->
            <div>
              <label class="mb-1.5 block text-xs text-slate-400">WireGuard Provisioning Mode</label>
              <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <button
                  type="button"
                  class="flex items-start gap-2.5 rounded-xl border p-3 text-left transition"
                  :class="
                    newVpnMode === 'MANAGED'
                      ? 'border-indigo-500 bg-indigo-500/15 text-white'
                      : 'border-slate-800 bg-slate-950/70 text-slate-400 hover:text-slate-200'
                  "
                  @click="newVpnMode = 'MANAGED'"
                >
                  <Server class="mt-0.5 h-4 w-4 shrink-0 text-indigo-400" />
                  <div>
                    <p class="text-xs font-semibold">Managed VPN Server</p>
                    <p class="mt-0.5 text-[11px] text-slate-400">Auto-deploy WireGate VPN server + WireRelay config</p>
                  </div>
                </button>
                <button
                  type="button"
                  class="flex items-start gap-2.5 rounded-xl border p-3 text-left transition"
                  :class="
                    newVpnMode === 'EXTERNAL'
                      ? 'border-indigo-500 bg-indigo-500/15 text-white'
                      : 'border-slate-800 bg-slate-950/70 text-slate-400 hover:text-slate-200'
                  "
                  @click="newVpnMode = 'EXTERNAL'"
                >
                  <ShieldCheck class="mt-0.5 h-4 w-4 shrink-0 text-sky-400" />
                  <div>
                    <p class="text-xs font-semibold">External WireGuard</p>
                    <p class="mt-0.5 text-[11px] text-slate-400">Upload existing client .conf file</p>
                  </div>
                </button>
              </div>
            </div>

            <!-- Orchestrator Placement (separate VPN server & tunnel selection) -->
            <div class="grid gap-3" :class="newVpnMode === 'MANAGED' ? 'sm:grid-cols-2' : 'grid-cols-1'">
              <div v-if="newVpnMode === 'MANAGED'">
                <label class="mb-1 block text-xs text-slate-300">VPN Server Orchestrator</label>
                <CustomSelect
                  v-model="newVpnNodeId"
                  :options="vpnNodeOptions"
                  placeholder="Select VPN orchestrator"
                  aria-label="VPN Server Orchestrator"
                />
              </div>
              <div>
                <label class="mb-1 block text-xs text-slate-300">Tunnel Orchestrator</label>
                <CustomSelect
                  v-model="newTunnelNodeId"
                  :options="tunnelNodeOptions"
                  placeholder="Select tunnel orchestrator"
                  aria-label="Tunnel Orchestrator"
                />
              </div>
            </div>

            <!-- Managed VPN Options -->
            <div v-if="newVpnMode === 'MANAGED'" class="space-y-3 rounded-xl border border-indigo-500/25 bg-indigo-950/15 p-3.5">
              <div class="grid gap-3 sm:grid-cols-3">
                <div class="sm:col-span-2">
                  <label class="mb-1 block text-xs text-slate-300">VPN Subnet (/16)</label>
                  <CustomSelect
                    v-model="newVpnSubnet"
                    :options="VPN_SUBNET_OPTIONS"
                    :invalid="Boolean(showCreateErr('subnet'))"
                    placeholder="Select VPN subnet"
                    aria-label="VPN Subnet"
                  />
                  <p v-if="showCreateErr('subnet')" class="mt-1 text-[11px] text-rose-400">{{ showCreateErr('subnet') }}</p>
                </div>
                <div>
                  <label class="mb-1 block text-xs text-slate-300">UDP Port (auto)</label>
                  <input
                    v-model="newVpnPort"
                    type="number"
                    placeholder="Auto"
                    class="w-full rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 font-mono text-xs text-white focus:border-indigo-500 focus:outline-none"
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
              <p v-if="showCreateErr('conf')" class="text-[11px] text-rose-400">{{ showCreateErr('conf') }}</p>
              <p v-if="showCreateErr('subnets')" class="text-[11px] text-rose-400">{{ showCreateErr('subnets') }}</p>
            </template>

            <!-- Dynamic Service List -->
            <div class="space-y-2">
              <p class="text-xs font-medium uppercase tracking-wider text-slate-400">Site Services</p>
              <div class="divide-y divide-slate-800 rounded-xl border border-slate-800 bg-slate-950/70">
                <div
                  v-for="svc in PLATFORM_SERVICES"
                  :key="svc.key"
                  class="flex items-center justify-between gap-3 px-3.5 py-2.5"
                >
                  <div class="min-w-0">
                    <p class="text-xs font-medium text-white">{{ svc.name }}</p>
                    <p class="text-[11px] text-slate-400">{{ svc.description }}</p>
                  </div>
                  <button
                    type="button"
                    class="inline-flex shrink-0 items-center gap-1 rounded-md border px-2.5 py-1.5 text-[11px] font-medium transition"
                    :class="
                      newServices[svc.key]
                        ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                        : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                    "
                    @click="toggleNewService(svc.key)"
                  >
                    <Minus v-if="newServices[svc.key]" class="h-3 w-3" />
                    <Plus v-else class="h-3 w-3" />
                    {{ newServices[svc.key] ? 'Remove' : 'Add' }}
                  </button>
                </div>
              </div>
            </div>

            <label class="inline-flex items-center gap-2 text-xs text-slate-200">
              <input v-model="newActivate" type="checkbox" />
              Activate WireRelay runner immediately
            </label>

            <div class="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                class="inline-flex h-9 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 hover:bg-slate-800"
                @click="showCreate = false"
              >
                Cancel
              </button>
              <button
                type="submit"
                :disabled="creating"
                class="inline-flex h-9 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white hover:bg-indigo-400 disabled:opacity-50"
              >
                {{ creating ? 'Provisioning...' : 'Create Site' }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>

    <!-- Create Sub-Site Modal -->
    <Teleport to="body">
      <div
        v-if="showCreateSubSite"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
        @click.self="showCreateSubSite = false"
      >
        <div class="max-h-[90dvh] w-full max-w-lg overflow-y-auto rounded-2xl border border-slate-700 bg-slate-900 p-5 shadow-2xl sm:p-6">
          <div class="flex items-center justify-between gap-2">
            <h2 class="text-base font-semibold text-white">Create Sub-Site</h2>
            <button
              type="button"
              aria-label="Close modal"
              class="flex h-8 w-8 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="showCreateSubSite = false"
            >
              <X class="h-4 w-4" />
            </button>
          </div>

          <form novalidate class="mt-4 space-y-4" @submit.prevent="createSubSite">
            <div>
              <label class="mb-1 block text-xs text-slate-400">Parent Site</label>
              <CustomSelect
                v-model="newSubSiteParentId"
                :options="parentSiteOptions"
                :invalid="Boolean(createSubSiteSubmitted && createSubSiteErrors.parent)"
                placeholder="Select parent site..."
                aria-label="Parent Site"
              />
              <p v-if="createSubSiteSubmitted && createSubSiteErrors.parent" class="mt-1 text-[11px] text-rose-400">
                {{ createSubSiteErrors.parent }}
              </p>
            </div>

            <div>
              <label class="mb-1 block text-xs text-slate-400">Sub-Site Name</label>
              <input
                v-model="newSubSiteName"
                placeholder="Partner Line A"
                class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white focus:outline-none"
                :class="
                  createSubSiteSubmitted && createSubSiteErrors.name
                    ? 'border-rose-500 focus:border-rose-400'
                    : 'border-slate-700 focus:border-indigo-500'
                "
              />
              <p v-if="createSubSiteSubmitted && createSubSiteErrors.name" class="mt-1 text-[11px] text-rose-400">
                {{ createSubSiteErrors.name }}
              </p>
            </div>

            <div>
              <label class="mb-1 block text-xs text-slate-400">Description (optional)</label>
              <input
                v-model="newSubSiteDesc"
                placeholder="External partner access"
                class="h-10 w-full rounded-lg border bg-slate-950 px-3 text-sm text-white focus:outline-none"
                :class="
                  createSubSiteSubmitted && createSubSiteErrors.desc
                    ? 'border-rose-500 focus:border-rose-400'
                    : 'border-slate-700 focus:border-indigo-500'
                "
              />
              <p v-if="createSubSiteSubmitted && createSubSiteErrors.desc" class="mt-1 text-[11px] text-rose-400">
                {{ createSubSiteErrors.desc }}
              </p>
            </div>

            <div class="space-y-2">
              <p class="text-xs font-medium uppercase tracking-wider text-slate-400">Sub-Site Services</p>
              <div class="divide-y divide-slate-800 rounded-xl border border-slate-800 bg-slate-950/70">
                <div
                  v-for="svc in PLATFORM_SERVICES"
                  :key="svc.key"
                  class="flex items-center justify-between gap-3 px-3.5 py-2.5"
                >
                  <div class="min-w-0">
                    <div class="flex flex-wrap items-center gap-1.5">
                      <p class="text-xs font-medium text-white">{{ svc.name }}</p>
                      <span
                        v-if="selectedParentSite && !selectedParentSite[svc.key]"
                        class="rounded bg-amber-500/15 px-1.5 py-0.5 font-mono text-[10px] text-amber-300"
                      >
                        Disabled on parent
                      </span>
                    </div>
                    <p class="text-[11px] text-slate-400">{{ svc.description }}</p>
                  </div>
                  <button
                    type="button"
                    :disabled="!selectedParentSite || !selectedParentSite[svc.key]"
                    class="inline-flex shrink-0 items-center gap-1 rounded-md border px-2.5 py-1.5 text-[11px] font-medium transition disabled:cursor-not-allowed disabled:opacity-40"
                    :class="
                      selectedParentSite?.[svc.key] && newSubSiteServices[svc.key]
                        ? 'border-rose-500/40 bg-rose-500/10 text-rose-200 hover:bg-rose-500/20'
                        : 'border-emerald-500/40 bg-emerald-500/10 text-emerald-200 hover:bg-emerald-500/20'
                    "
                    @click="toggleNewSubSiteService(svc.key)"
                  >
                    <Minus v-if="selectedParentSite?.[svc.key] && newSubSiteServices[svc.key]" class="h-3 w-3" />
                    <Plus v-else class="h-3 w-3" />
                    {{ selectedParentSite?.[svc.key] && newSubSiteServices[svc.key] ? 'Remove' : 'Add' }}
                  </button>
                </div>
              </div>
            </div>

            <label class="inline-flex items-center gap-2 text-xs text-slate-200">
              <input v-model="newSubSiteActive" type="checkbox" />
              Activate sub-site immediately
            </label>

            <div class="flex items-center justify-end gap-2 pt-2">
              <button
                type="button"
                class="inline-flex h-9 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium leading-none text-slate-300 hover:bg-slate-800"
                @click="showCreateSubSite = false"
              >
                Cancel
              </button>
              <button
                type="submit"
                :disabled="creatingSubSite"
                class="inline-flex h-9 items-center justify-center rounded-lg bg-indigo-500 px-4 text-xs font-semibold leading-none text-white hover:bg-indigo-400 disabled:opacity-50"
              >
                {{ creatingSubSite ? 'Creating...' : 'Create Sub-Site' }}
              </button>
            </div>
          </form>
        </div>
      </div>
    </Teleport>
  </div>
</template>
