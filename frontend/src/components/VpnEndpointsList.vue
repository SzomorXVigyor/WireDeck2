<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { CornerDownRight, Download, KeyRound, Pencil, Plus, Router, Search, Trash2 } from 'lucide-vue-next'
import type { SiteLimits, VpnPeer, VpnPeerType } from '../types/iam'
import { formatBytes, formatDurationSeconds } from '../utils/format'
import { usePagination } from '../composables/usePagination'
import ListRow from './ListRow.vue'
import TablePagination from './TablePagination.vue'

const props = defineProps<{
  peers: VpnPeer[]
  siteLimits?: SiteLimits
}>()

const emit = defineEmits<{
  add: []
  edit: [peer: VpnPeer]
  download: [peer: VpnPeer]
  toggle: [peer: VpnPeer]
  router: [peer: VpnPeer]
  rotate: [peer: VpnPeer]
  delete: [peer: VpnPeer]
}>()

const { t } = useI18n()

// Unified endpoints list (system immutables + user + management + site)
type PeerFilter = 'ALL' | 'SYSTEM' | 'USER' | 'MANAGEMENT' | 'SITE'
const activeFilter = ref<PeerFilter>('ALL')
const searchQuery = ref('')

const filteredPeers = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return props.peers.filter((p) => {
    const nt = p.peerType
    if (activeFilter.value === 'SYSTEM' && !p.isSystem) return false
    if (activeFilter.value !== 'ALL' && activeFilter.value !== 'SYSTEM' && nt !== activeFilter.value) return false
    if (!q) return true
    return (
      p.name.toLowerCase().includes(q) ||
      p.assignedIp.toLowerCase().includes(q) ||
      (p.notes || '').toLowerCase().includes(q) ||
      (p.endpoint || '').toLowerCase().includes(q) ||
      (p.wgInterfaceName || '').toLowerCase().includes(q) ||
      (p.parentPeerName || '').toLowerCase().includes(q)
    )
  })
})
const peersPag = usePagination(filteredPeers)

const physicalRouterCount = computed(
  () => props.peers.filter((p) => !p.isSystem && p.peerType === 'SITE' && !p.parentPeerId).length,
)
const managementRouterCount = computed(
  () => props.peers.filter((p) => !p.isSystem && p.peerType === 'MANAGEMENT' && !p.parentPeerId).length,
)
const effectiveMaxSiteRouters = computed(() =>
  props.siteLimits?.maxRouters !== undefined ? Math.min(500, props.siteLimits.maxRouters) : 500,
)
const effectiveMaxMgmtRouters = computed(() =>
  props.siteLimits?.maxRouters !== undefined ? Math.min(250, props.siteLimits.maxRouters) : 250,
)
const effectiveMaxVpnUsers = computed(() =>
  props.siteLimits?.maxVpnUsers !== undefined ? Math.min(200, props.siteLimits.maxVpnUsers) : 200,
)
const vpnUserCount = computed(
  () => props.peers.filter((p) => !p.isSystem && p.peerType === 'USER').length,
)

function isRouterCapablePeer(p: VpnPeer): boolean {
  const nt = p.peerType
  return nt === 'SITE' || nt === 'MANAGEMENT'
}

function isMikrotikRscPeer(p: VpnPeer): boolean {
  return isRouterCapablePeer(p) && p.configFormat === 'MIKROTIK'
}

function isMikrotikRouterRoot(p: VpnPeer): boolean {
  return isRouterCapablePeer(p) && !p.parentPeerId && p.configFormat === 'MIKROTIK'
}

function downloadTooltip(p: VpnPeer): string {
  if (isMikrotikRouterRoot(p)) {
    return t('platformAdmin.vpnPanel.tooltips.downloadFullRsc')
  }
  if (p.parentPeerId) {
    return t('platformAdmin.vpnPanel.tooltips.downloadSnippetRsc', { iface: p.wgInterfaceName || 'WireGuard' })
  }
  if (isMikrotikRscPeer(p)) {
    return t('platformAdmin.vpnPanel.tooltips.downloadMikrotikRsc')
  }
  return t('platformAdmin.vpnPanel.tooltips.downloadWgConf')
}

function peerTypeBadge(peerType: VpnPeerType) {
  switch (peerType) {
    case 'USER':
      return { label: t('platformAdmin.vpnPanel.peerTypes.USER'), cls: 'text-sky-300' }
    case 'MANAGEMENT':
      return { label: t('platformAdmin.vpnPanel.peerTypes.MANAGEMENT'), cls: 'text-amber-300' }
    case 'SITE':
      return { label: t('platformAdmin.vpnPanel.peerTypes.SITE'), cls: 'text-violet-300' }
    case 'SYSTEM_RELAY':
      return { label: t('platformAdmin.vpnPanel.peerTypes.SYSTEM_RELAY'), cls: 'text-emerald-300' }
    case 'SYSTEM_ADMIN':
      return { label: t('platformAdmin.vpnPanel.peerTypes.SYSTEM_ADMIN'), cls: 'text-indigo-300' }
    default:
      return { label: peerType, cls: 'text-slate-300' }
  }
}
</script>

<template>
  <section class="wd-list">
    <div class="wd-toolbar">
      <div>
        <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <h3 class="text-sm font-semibold text-white">{{ t('platformAdmin.vpnPanel.endpointsTitle') }}</h3>
          <span
            v-if="siteLimits?.maxRouters !== undefined"
            class="font-mono text-xs tabular-nums"
            :class="
              physicalRouterCount >= effectiveMaxSiteRouters
                ? 'text-amber-200'
                : 'text-slate-300'
            "
          >
            {{ t('platformAdmin.vpnPanel.routerLimitBadge', { used: physicalRouterCount, max: effectiveMaxSiteRouters }) }}
          </span>
          <span
            v-if="siteLimits?.maxRouters !== undefined"
            class="font-mono text-xs tabular-nums"
            :class="
              managementRouterCount >= effectiveMaxMgmtRouters
                ? 'text-amber-200'
                : 'text-slate-300'
            "
          >
            {{ t('platformAdmin.vpnPanel.mgmtLimitBadge', { used: managementRouterCount, max: effectiveMaxMgmtRouters }) }}
          </span>
          <span
            v-if="siteLimits?.maxVpnUsers !== undefined"
            class="font-mono text-xs tabular-nums"
            :class="
              vpnUserCount >= effectiveMaxVpnUsers
                ? 'text-amber-200'
                : 'text-slate-300'
            "
          >
            {{ t('platformAdmin.vpnPanel.vpnUserLimitBadge', { used: vpnUserCount, max: effectiveMaxVpnUsers }) }}
          </span>
        </div>
        <p class="mt-0.5 hidden text-[11px] text-slate-400 sm:block">
          {{ t('platformAdmin.vpnPanel.endpointsSubtitle') }}
        </p>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-indigo-500 px-3.5 text-xs font-semibold text-white transition hover:bg-indigo-400 sm:h-9"
        @click="emit('add')"
      >
        <Plus class="h-4 w-4" />
        {{ t('platformAdmin.vpnPanel.addEndpoint') }}
      </button>
    </div>

    <!-- Filters & Search -->
    <div class="wd-toolbar">
      <div class="wd-seg">
        <button
          v-for="tab in ([
            { id: 'ALL', label: t('platformAdmin.vpnPanel.filters.all', { count: peers.length }) },
            { id: 'SYSTEM', label: t('platformAdmin.vpnPanel.filters.system') },
            { id: 'USER', label: t('platformAdmin.vpnPanel.filters.user') },
            { id: 'MANAGEMENT', label: t('platformAdmin.vpnPanel.filters.management') },
            { id: 'SITE', label: t('platformAdmin.vpnPanel.filters.site') },
          ] as const)"
          :key="tab.id"
          type="button"
          :aria-pressed="activeFilter === tab.id"
          @click="activeFilter = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>
      <div class="relative w-full sm:w-64">
        <Search class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
        <input
          v-model="searchQuery"
          :placeholder="t('platformAdmin.vpnPanel.searchPlaceholder')"
          class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 pr-3 pl-8 sm:h-9 text-xs text-white placeholder:text-slate-500 focus:border-indigo-500 focus:outline-none"
        />
      </div>
    </div>

    <!-- Mobile Cards -->
    <div class="wd-rows md:hidden">
      <ListRow v-for="p in peersPag.paginatedItems.value" :key="p.id" :title="p.name">
        <template v-if="p.parentPeerId" #lead>
          <CornerDownRight class="h-4 w-4 shrink-0 text-slate-500" aria-hidden="true" />
        </template>
        <template #meta>
          <span class="shrink-0 font-mono">{{ p.assignedIp }}</span>
          <span class="truncate" :class="peerTypeBadge(p.peerType).cls">{{ peerTypeBadge(p.peerType).label }}</span>
        </template>
        <template #aside>
          <span v-if="!p.isEnabled" class="wd-state text-rose-300">{{ t('platformAdmin.vpnPanel.disabled') }}</span>
          <span v-else-if="p.connected" class="wd-state text-emerald-300">
            {{ t('platformAdmin.vpnPanel.onlineDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds || 0) }) }}
          </span>
          <span v-else class="wd-state text-slate-400">
            {{
              p.handshakeAgeSeconds !== undefined
                ? t('platformAdmin.vpnPanel.agoDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds) })
                : t('platformAdmin.vpnPanel.neverConnected')
            }}
          </span>
        </template>
        <dl class="wd-facts">
          <div>
            <dt>{{ t('platformAdmin.vpnPanel.table.type') }}</dt>
            <dd>
              <span :class="peerTypeBadge(p.peerType).cls">{{ peerTypeBadge(p.peerType).label }}</span>
              <span v-if="isRouterCapablePeer(p) && p.configFormat === 'WIREGUARD'" class="ml-2 text-slate-300">WG .conf</span>
              <span v-else-if="isRouterCapablePeer(p) && !p.parentPeerId && p.deviceTemplateKey" class="ml-2 text-slate-300">{{ p.deviceTemplateKey }}</span>
            </dd>
          </div>
          <div>
            <dt>{{ t('platformAdmin.vpnPanel.table.vpnIp') }}</dt>
            <dd class="font-mono">{{ p.assignedIp }}</dd>
          </div>
          <div>
            <dt>{{ t('platformAdmin.vpnPanel.table.liveStatus') }}</dt>
            <dd>
              <span v-if="!p.isEnabled" class="wd-state text-rose-300">{{ t('platformAdmin.vpnPanel.disabled') }}</span>
              <span v-else-if="p.connected" class="wd-state text-emerald-300">
                {{ t('platformAdmin.vpnPanel.onlineDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds || 0) }) }}
              </span>
              <span v-else class="wd-state text-slate-400">
                {{
                  p.handshakeAgeSeconds !== undefined
                    ? t('platformAdmin.vpnPanel.agoDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds) })
                    : t('platformAdmin.vpnPanel.neverConnected')
                }}
              </span>
              <p v-if="p.endpoint" class="font-mono text-xs text-slate-400">{{ p.endpoint }}</p>
            </dd>
          </div>
          <div>
            <dt>{{ t('platformAdmin.vpnPanel.table.rxTx') }}</dt>
            <dd class="font-mono text-xs tabular-nums">{{ formatBytes(p.rxBytes) }} / {{ formatBytes(p.txBytes) }}</dd>
          </div>
          <p v-if="p.parentPeerId" class="py-2.5 text-xs text-slate-400">
            {{
              t('platformAdmin.vpnPanel.interfaceOnRouter', {
                iface: p.wgInterfaceName || 'wg',
                router: p.parentPeerName || t('platformAdmin.vpnPanel.routerFallback'),
              })
            }}
          </p>
          <p v-if="p.notes" class="break-words py-2.5 text-xs text-slate-400">{{ p.notes }}</p>
        </dl>
        <template #actions>
          <button type="button" class="wd-sheet-btn" v-if="p.canDownloadConfig" @click="emit('download', p)">
            <Download class="h-4 w-4" aria-hidden="true" /> {{ downloadTooltip(p) }}
          </button>
          <button type="button" class="wd-sheet-btn" v-if="isMikrotikRouterRoot(p)" @click="emit('router', p)">
            <Router class="h-4 w-4" aria-hidden="true" /> {{ t('platformAdmin.vpnPanel.tooltips.routerVersion') }}
          </button>
          <button type="button" class="wd-sheet-btn" v-if="!p.isSystem" @click="emit('edit', p)">
            <Pencil class="h-4 w-4" aria-hidden="true" /> {{ t('platformAdmin.vpnPanel.tooltips.editEndpoint') }}
          </button>
          <button
            type="button"
            class="wd-sheet-btn"
            v-if="!p.isSystem"
            data-keep-open
            @click="emit('toggle', p)"
          >
            {{ p.isEnabled ? t('platformAdmin.vpnPanel.disable') : t('platformAdmin.vpnPanel.enable') }}
          </button>
          <button type="button" class="wd-sheet-btn" @click="emit('rotate', p)">
            <KeyRound class="h-4 w-4" aria-hidden="true" /> {{ t('platformAdmin.vpnPanel.tooltips.rotateKeys') }}
          </button>
          <button
            type="button"
            class="wd-sheet-btn wd-sheet-btn-danger"
            v-if="!p.isSystem"
            @click="emit('delete', p)"
          >
            <Trash2 class="h-4 w-4" aria-hidden="true" /> {{ t('platformAdmin.vpnPanel.tooltips.deleteEndpoint') }}
          </button>
        </template>
      </ListRow>
      <p v-if="filteredPeers.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
        {{ t('platformAdmin.vpnPanel.emptyFiltered') }}
      </p>
    </div>

    <!-- Desktop Table -->
    <div class="hidden overflow-x-auto md:block">
      <table class="w-full text-left text-xs">
        <thead class="wd-band">
          <tr>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.vpnPanel.table.endpoint') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.vpnPanel.table.type') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.vpnPanel.table.vpnIp') }}</th>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.vpnPanel.table.liveStatus') }}</th>
            <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.vpnPanel.table.rxTx') }}</th>
            <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.sites.table.actions') }}</th>
          </tr>
        </thead>
        <tbody class="wd-rows">
          <tr
            v-for="p in peersPag.paginatedItems.value"
            :key="p.id"
          >
            <td class="px-4 py-3" :class="{ 'pl-8 sm:pl-10': Boolean(p.parentPeerId) }">
              <div class="flex items-center gap-2">
                <CornerDownRight v-if="p.parentPeerId" class="h-3.5 w-3.5 shrink-0 text-slate-500" />
                <span class="font-medium text-white" :class="{ 'line-through opacity-60': !p.isEnabled }">
                  {{ p.name }}
                </span>
                <span
                  v-if="p.isSystem"
                  class="font-mono text-xs text-slate-400"
                >
                  {{ t('platformAdmin.vpnPanel.systemBadge') }}
                </span>
              </div>
              <p v-if="p.parentPeerId" class="mt-0.5 text-[11px] text-slate-400">
                {{
                  t('platformAdmin.vpnPanel.extraInterfaceOnRouter', {
                    iface: p.wgInterfaceName || 'wg',
                    router: p.parentPeerName || t('platformAdmin.vpnPanel.routerFallback'),
                  })
                }}
              </p>
              <p v-if="p.notes" class="mt-0.5 text-[11px] text-slate-500">{{ p.notes }}</p>
            </td>
            <td class="px-4 py-3">
              <div class="flex flex-wrap items-center gap-1">
                <span
                  class="font-mono text-xs"
                  :class="peerTypeBadge(p.peerType).cls"
                >
                  {{ peerTypeBadge(p.peerType).label }}
                </span>
                <span
                  v-if="isRouterCapablePeer(p) && p.configFormat === 'WIREGUARD'"
                  class="font-mono text-xs text-sky-300"
                >
                  WG .conf
                </span>
                <span
                  v-else-if="isRouterCapablePeer(p) && !p.parentPeerId && p.deviceTemplateKey"
                  class="font-mono text-xs text-slate-300"
                >
                  {{ p.deviceTemplateKey }}
                </span>
              </div>
            </td>
            <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-200">{{ p.assignedIp }}</td>
            <td class="px-4 py-3">
              <span v-if="!p.isEnabled" class="wd-state text-rose-300">{{ t('platformAdmin.vpnPanel.disabled') }}</span>
              <span v-else-if="p.connected" class="wd-state text-emerald-300">
                {{ t('platformAdmin.vpnPanel.onlineDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds || 0) }) }}
              </span>
              <span v-else class="wd-state text-slate-400">
                {{
                  p.handshakeAgeSeconds !== undefined
                    ? t('platformAdmin.vpnPanel.agoDuration', { duration: formatDurationSeconds(p.handshakeAgeSeconds) })
                    : t('platformAdmin.vpnPanel.neverConnected')
                }}
              </span>
              <p v-if="p.endpoint" class="font-mono text-[11px] text-slate-500">{{ p.endpoint }}</p>
            </td>
            <td class="whitespace-nowrap px-4 py-3 text-right font-mono text-[11px] tabular-nums text-slate-300">
              <p class="text-emerald-300">{{ formatBytes(p.rxBytes) }}</p>
              <p class="text-sky-300">{{ formatBytes(p.txBytes) }}</p>
            </td>
            <td class="px-4 py-3 text-right">
              <div class="wd-actions">
                <button
                  v-if="p.canDownloadConfig"
                  type="button"
                  class="wd-act"
                  :title="downloadTooltip(p)"
                  @click="emit('download', p)"
                >
                  <Download class="h-3 w-3" />
                  {{ isMikrotikRscPeer(p) ? '.rsc' : '.conf' }}
                </button>
                <button
                  v-if="!p.isSystem"
                  type="button"
                  class="wd-act"
                  @click="emit('toggle', p)"
                >
                  {{ p.isEnabled ? t('platformAdmin.vpnPanel.disable') : t('platformAdmin.vpnPanel.enable') }}
                </button>
                <button
                  v-if="isMikrotikRouterRoot(p)"
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.routerVersion')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.routerVersion')"
                  class="wd-act"
                  @click="emit('router', p)"
                >
                  <Router class="h-3 w-3" />
                </button>
                <button
                  v-if="!p.isSystem"
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.editEndpoint')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.editEndpoint')"
                  class="wd-act"
                  @click="emit('edit', p)"
                >
                  <Pencil class="h-3 w-3" />
                </button>
                <button
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.rotateKeys')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.rotateKeys')"
                  class="wd-act"
                  @click="emit('rotate', p)"
                >
                  <KeyRound class="h-3 w-3" />
                </button>
                <button
                  v-if="!p.isSystem"
                  type="button"
                  :title="t('platformAdmin.vpnPanel.tooltips.deleteEndpoint')"
                  :aria-label="t('platformAdmin.vpnPanel.tooltips.deleteEndpoint')"
                  class="wd-act wd-act-danger"
                  @click="emit('delete', p)"
                >
                  <Trash2 class="h-3 w-3" />
                </button>
              </div>
            </td>
          </tr>
          <tr v-if="filteredPeers.length === 0">
            <td colspan="6" class="px-4 py-8 text-center text-slate-500">
              {{ t('platformAdmin.vpnPanel.emptyFiltered') }}
            </td>
          </tr>
        </tbody>
      </table>
    </div>
    <TablePagination
      v-model:page="peersPag.page.value"
      v-model:page-size="peersPag.pageSize.value"
      :total-items="peersPag.totalItems.value"
    />
  </section>
</template>
