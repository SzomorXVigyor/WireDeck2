<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import { ChevronRight, Minus, Plus, Server, Share2, ShieldCheck } from 'lucide-vue-next'
import { ApiError, apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import { formatHandshakeState } from '../../utils/format'
import { firstError, validateCidrList, validatePort, validateRequiredText, validateSlug } from '../../utils/validation'
import type { PortalDetail, PortalSummary, Site, VpnMode, VpnNode } from '../../types/iam'
import { SITE_SERVICES, type ServiceKey } from '../../utils/siteServices'
import LoadErrorBanner from '../../components/LoadErrorBanner.vue'
import BaseModal from '../../components/BaseModal.vue'
import PageActions from '../../components/PageActions.vue'
import ListRow from '../../components/ListRow.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import CustomSelect, { type SelectOption } from '../../components/CustomSelect.vue'
import NumericTextInput from '../../components/NumericTextInput.vue'
import SubSiteCreateModal from '../../components/subsite/SubSiteCreateModal.vue'
import WireguardConfEditor from '../../components/WireguardConfEditor.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const { t } = useI18n()

const router = useRouter()
const toast = useToastStore()
const sites = ref<Site[]>([])
const portals = ref<PortalSummary[]>([])
const vpnNodes = ref<VpnNode[]>([])
const sitesPag = usePagination(sites)
const portalsPag = usePagination(portals)
const loading = ref(true)
const loadError = ref<string | null>(null)

const createSiteNameInput = ref<HTMLInputElement | null>(null)
const showCreateSubSite = ref(false)

async function openCreatedSubSite(created: PortalDetail) {
  showCreateSubSite.value = false
  await router.push(`/admin/sites/${created.siteId}/sub-sites/${created.id}?tab=endpoints`)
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
    // Empty means the server picks a free port.
    port: isManaged && newVpnPort.value.trim() ? validatePort(newVpnPort.value) : null,
    conf: !isManaged && !newConf.value.trim() ? t('platformAdmin.sites.validation.confRequired') : null,
    subnets: !isManaged
      ? needsNarrowing.value && !newOverrideSubnets.value.trim()
        ? t('platformAdmin.sites.validation.narrowingRequired')
        : validateCidrList(newOverrideSubnets.value, t('platformAdmin.sites.validation.lanSubnetsField'))
      : null,
  }
})

function showCreateErr(field: 'name' | 'slug' | 'subnet' | 'port' | 'conf' | 'subnets'): string | null {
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

onMounted(() => {
  void loadSites()
  void loadVpnNodes()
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
      if (newVpnPort.value.trim()) body.vpnListenPort = Number(newVpnPort.value)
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
    <div class="wd-page-head">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('platformAdmin.sites.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('platformAdmin.sites.subtitle') }}
        </p>
      </div>
      <PageActions>
        <button
          v-if="sites.length > 0"
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3.5 text-xs font-semibold text-indigo-200 transition hover:bg-indigo-500/25 sm:h-9"
          @click="showCreateSubSite = true"
        >
          <Share2 class="h-3.5 w-3.5" aria-hidden="true" />
          <span>{{ t('platformAdmin.sites.createSubSite') }}</span>
        </button>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:h-9"
          @click="openCreateModal"
        >
          <Plus class="h-4 w-4" aria-hidden="true" />
          <span>{{ t('platformAdmin.sites.onboardSite') }}</span>
        </button>
      </PageActions>
    </div>

    <LoadErrorBanner v-if="loadError && sites.length === 0" :message="loadError" @retry="loadSites" />

    <div class="wd-list">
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
        <div class="wd-rows lg:hidden">
          <ListRow v-for="s in sitesPag.paginatedItems.value" :key="s.id" :title="s.name" :to="`/admin/sites/${s.id}`">
            <template #meta>
              <span class="shrink-0" :class="{ 'text-indigo-300': s.vpnMode === 'MANAGED' }">
                {{ s.vpnMode === 'MANAGED' ? t('platformAdmin.sites.mode.managed') : t('platformAdmin.sites.mode.external') }}
              </span>
              <span v-if="s.wireguard" class="truncate font-mono">{{ s.wireguard.endpointHost }}:{{ s.wireguard.endpointPort }}</span>
              <template v-for="svc in SITE_SERVICES" :key="svc.key">
                <span v-if="s[svc.key]" class="shrink-0" :class="svc.textClass">{{ svc.name }}</span>
              </template>
            </template>
            <template #aside>
              <StatusBadge :status="s.status" class="shrink-0" />
            </template>
          </ListRow>
          <p v-if="sites.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.sites.emptySites') }}
          </p>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.site') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.vpnModeEndpoint') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.attachedServices') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.sites.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="s in sitesPag.paginatedItems.value" :key="s.id">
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
                      class="shrink-0 text-xs"
                      :class="s.vpnMode === 'MANAGED' ? 'text-indigo-300' : 'text-slate-400'"
                    >
                      {{ s.vpnMode === 'MANAGED' ? t('platformAdmin.sites.mode.managed') : t('platformAdmin.sites.mode.external') }}
                    </span>
                    <span v-if="s.wireguard" class="truncate">{{ s.wireguard.endpointHost }}:{{ s.wireguard.endpointPort }}</span>
                  </div>
                </td>
                <td class="space-y-1 whitespace-nowrap px-4 py-3">
                  <StatusBadge :status="s.status" />
                  <p class="text-[11px] text-slate-500">
                    {{ s.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }} | {{ formatHandshakeState(s.handshakeState) }}
                  </p>
                </td>
                <td class="px-4 py-3 text-[11px]">
                  <div class="flex flex-wrap gap-1.5">
                    <template v-for="svc in SITE_SERVICES" :key="svc.key">
                      <span v-if="s[svc.key]" class="text-xs" :class="svc.textClass">
                        {{ svc.name }}
                      </span>
                    </template>
                    <span v-if="!SITE_SERVICES.some((svc) => s[svc.key])" class="text-slate-500">
                      {{ t('platformAdmin.sites.none') }}
                    </span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="wd-actions">
                    <RouterLink
                      :to="`/admin/sites/${s.id}`"
                      class="wd-act"
                    >
                      {{ t('platformAdmin.sites.manage') }}
                      <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                    </RouterLink>
                  </div>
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
    <section class="wd-list">
      <div class="wd-toolbar">
        <div>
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
        <div class="wd-rows lg:hidden">
          <ListRow v-for="p in portalsPag.paginatedItems.value" :key="p.id" :title="p.name" :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`">
            <template #meta>
              <span class="truncate">{{ p.parentSiteName || p.siteId }}</span>
              <template v-for="svc in SITE_SERVICES" :key="svc.key">
                <span v-if="p[svc.key]" class="shrink-0" :class="svc.textClass">{{ svc.name }}</span>
              </template>
            </template>
            <template #aside>
              <StatusBadge :status="p.status" class="shrink-0" />
            </template>
          </ListRow>
          <p v-if="portals.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.sites.emptySubSites') }}
          </p>
        </div>

        <!-- Desktop Table (lg+) -->
        <div class="hidden overflow-x-auto lg:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.site') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.parentSite') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.sites.table.attachedServices') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.sites.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="p in portalsPag.paginatedItems.value" :key="p.id">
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
                  <StatusBadge :status="p.status" />
                  <p class="text-[11px] text-slate-500">
                    {{ p.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
                  </p>
                </td>
                <td class="px-4 py-3 text-[11px]">
                  <div class="flex flex-wrap gap-1.5">
                    <template v-for="svc in SITE_SERVICES" :key="svc.key">
                      <span v-if="p[svc.key]" class="text-xs" :class="svc.textClass">
                        {{ svc.name }}
                      </span>
                    </template>
                    <span v-if="!SITE_SERVICES.some((svc) => p[svc.key])" class="text-slate-500">
                      {{ t('platformAdmin.sites.none') }}
                    </span>
                  </div>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="wd-actions">
                    <RouterLink
                      :to="`/admin/sites/${p.siteId}/sub-sites/${p.id}`"
                      class="wd-act"
                    >
                      {{ t('platformAdmin.sites.manage') }}
                      <ChevronRight class="h-3.5 w-3.5" aria-hidden="true" />
                    </RouterLink>
                  </div>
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
    <BaseModal
      :open="showCreate"
      :title="t('platformAdmin.sites.createSiteModal.title')"
      :initial-focus-ref="createSiteNameInput"
      max-width="xl"
      @close="showCreate = false"
    >
      <form novalidate class="flex min-h-0 flex-1 flex-col" @submit.prevent="createSite">
        <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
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
                <NumericTextInput
                  id="create-site-udp-port"
                  v-model="newVpnPort"
                  :min="1"
                  :max="65535"
                  :placeholder="t('platformAdmin.sites.createSiteModal.autoPlaceholder')"
                  :external-error="showCreateErr('port')"
                  @blur="createTouched.port = true"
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
            <p class="text-xs font-semibold text-slate-200">
              {{ t('platformAdmin.sites.createSiteModal.siteServices') }}
            </p>
            <div class="divide-y divide-slate-800/80">
              <div
                v-for="svc in SITE_SERVICES"
                :key="svc.key"
                class="flex items-center justify-between gap-3 py-2.5"
              >
                <div class="min-w-0">
                  <p class="text-xs font-medium text-white">{{ svc.name }}</p>
                  <p class="text-[11px] text-slate-400">{{ t(svc.siteDescKey) }}</p>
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

        <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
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
    </BaseModal>

    <SubSiteCreateModal
      :open="showCreateSubSite"
      api-scope="admin"
      :sites="sites"
      :on-created="openCreatedSubSite"
      @close="showCreateSubSite = false"
    />
  </div>
</template>
