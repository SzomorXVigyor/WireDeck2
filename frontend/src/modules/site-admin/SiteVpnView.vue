<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { CornerDownRight, Download, RefreshCw, ShieldCheck } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import type { SiteVpnDetails, VpnPeer, VpnPeerConfigDownload, VpnPeerType } from '../../types/iam'
import { formatBytes, formatDurationSeconds } from '../../utils/format'
import StatusBadge from '../../components/StatusBadge.vue'
import VpnConfigModal from '../../components/VpnConfigModal.vue'

const route = useRoute()
const siteStore = useSiteStore()
const toast = useToastStore()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))

const vpnDetails = ref<SiteVpnDetails | null>(null)
const loadingVpn = ref(false)
const activeFilter = ref<'ALL' | 'USER' | 'MANAGEMENT' | 'SITE'>('ALL')
const activeConfig = ref<VpnPeerConfigDownload | null>(null)

let pollTimer: number | null = null

const filteredPeers = computed(() => {
  const list = vpnDetails.value?.peers || []
  if (activeFilter.value === 'ALL') return list
  return list.filter((p) => p.peerType === activeFilter.value)
})

async function loadOperatorVpn(silent = false) {
  if (!siteId.value || site.value?.vpnMode !== 'MANAGED') {
    vpnDetails.value = null
    return
  }
  if (!silent) loadingVpn.value = true
  try {
    vpnDetails.value = await apiRequest<SiteVpnDetails>(
      `/api/v1/iam/sites/${siteId.value}/operator/vpn/peers`,
    )
  } catch (err) {
    if (!silent) toast.error(err, 'Failed to load VPN endpoints')
  } finally {
    loadingVpn.value = false
  }
}

async function downloadConfig(p: VpnPeer) {
  try {
    activeConfig.value = await apiRequest<VpnPeerConfigDownload>(
      `/api/v1/iam/sites/${siteId.value}/operator/vpn/peers/${p.id}/config`,
    )
  } catch (err) {
    toast.error(err, 'Failed to download client config')
  }
}

function peerBadge(t: VpnPeerType) {
  switch (t) {
    case 'USER':
      return { label: 'User', cls: 'bg-sky-500/15 text-sky-300 border-sky-500/30' }
    case 'MANAGEMENT':
      return { label: 'Management', cls: 'bg-amber-500/15 text-amber-300 border-amber-500/30' }
    case 'SITE':
      return { label: 'Site', cls: 'bg-violet-500/15 text-violet-300 border-violet-500/30' }
    default:
      return { label: t, cls: 'bg-slate-800 text-slate-300 border-slate-700' }
  }
}

onMounted(async () => {
  if (siteStore.sites.length === 0) {
    await siteStore.fetchSites()
  }
  await loadOperatorVpn(false)
  pollTimer = window.setInterval(() => {
    if (!document.hidden && site.value?.vpnMode === 'MANAGED') {
      void loadOperatorVpn(true)
    }
  }, 15000)
})

onUnmounted(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})

watch(siteId, async () => {
  await loadOperatorVpn(false)
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">VPN Endpoints</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          Managed WireGuard endpoints, live connection status, and operator client configurations.
        </p>
      </div>
      <button
        type="button"
        class="hidden h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 hover:bg-slate-800 md:inline-flex sm:self-auto"
        @click="loadOperatorVpn(false)"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loadingVpn }" />
        Refresh
      </button>
    </div>

    <div
      v-if="site && site.vpnMode !== 'MANAGED'"
      class="rounded-xl border border-slate-800 bg-slate-900/60 p-6 text-center text-xs text-slate-400"
    >
      This site uses an external WireGuard server. Managed VPN endpoints are not configured.
    </div>

    <section v-else class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <div class="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 px-4 py-3.5 sm:px-5">
        <div class="flex flex-wrap items-center gap-2">
          <ShieldCheck class="h-4 w-4 text-amber-400" />
          <h2 class="text-sm font-semibold text-white">Endpoints</h2>
          <StatusBadge v-if="vpnDetails" :status="(vpnDetails.server.status as any) || 'UNKNOWN'" size="sm" />
        </div>
        <p v-if="vpnDetails" class="hidden font-mono text-[11px] text-slate-400 md:block">
          {{ vpnDetails.server.publicHost }}:{{ vpnDetails.server.listenPort }} | {{ vpnDetails.server.subnetCidr }} |
          {{ vpnDetails.server.connectedPeers }} / {{ vpnDetails.server.totalPeers }} online
        </p>
      </div>

      <div class="no-scrollbar flex items-center gap-1.5 overflow-x-auto border-b border-slate-800/70 bg-slate-950/40 px-4 py-2.5 sm:px-5">
        <button
          v-for="tab in ([
            { id: 'ALL', label: `All (${vpnDetails?.peers.length ?? 0})` },
            { id: 'USER', label: 'User' },
            { id: 'MANAGEMENT', label: 'Management' },
            { id: 'SITE', label: 'Site' },
          ] as const)"
          :key="tab.id"
          type="button"
          class="shrink-0 rounded-lg border px-2.5 py-1 text-[11px] font-medium transition"
          :class="
            activeFilter === tab.id
              ? 'border-amber-500/50 bg-amber-500/15 text-amber-200'
              : 'border-slate-800 bg-slate-900 text-slate-400 hover:text-slate-200'
          "
          @click="activeFilter = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>

      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
        <div
          v-for="p in filteredPeers"
          :key="p.id"
          class="space-y-2.5 p-4 text-xs"
          :class="{ 'bg-slate-950/35 pl-7': Boolean(p.parentPeerId) }"
        >
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <div class="flex items-center gap-2">
                <CornerDownRight v-if="p.parentPeerId" class="h-3.5 w-3.5 shrink-0 text-slate-500" />
                <span
                  class="inline-block h-2 w-2 shrink-0 rounded-full"
                  :class="!p.isEnabled ? 'bg-rose-500' : p.connected ? 'bg-emerald-400' : 'bg-slate-600'"
                />
                <span class="truncate text-sm font-semibold text-white">{{ p.name }}</span>
              </div>
              <p v-if="p.parentPeerId" class="mt-0.5 text-[11px] text-slate-400">
                Interface {{ p.wgInterfaceName || 'wg' }} on {{ p.parentPeerName || 'router' }}
              </p>
              <p v-if="p.notes" class="mt-0.5 break-words text-[11px] text-slate-400">{{ p.notes }}</p>
            </div>
            <span class="shrink-0 rounded border px-1.5 py-0.5 font-mono text-[10px]" :class="peerBadge(p.peerType).cls">
              {{ peerBadge(p.peerType).label }}
            </span>
          </div>

          <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800/80 bg-slate-950/60 px-3 py-2 font-mono text-[11px]">
            <span class="text-slate-200">{{ p.assignedIp }}</span>
            <span v-if="!p.isEnabled" class="text-rose-400">Disabled</span>
            <span v-else-if="p.connected" class="text-emerald-300">
              Online ({{ formatDurationSeconds(p.handshakeAgeSeconds || 0) }})
            </span>
            <span v-else class="text-slate-400">
              {{ p.handshakeAgeSeconds !== undefined ? `${formatDurationSeconds(p.handshakeAgeSeconds)} ago` : 'Offline' }}
            </span>
          </div>

          <button
            v-if="p.canDownloadConfig"
            type="button"
            class="inline-flex h-9 w-full items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 text-xs font-medium text-amber-200 transition hover:bg-amber-500/25"
            @click="downloadConfig(p)"
          >
            <Download class="h-3.5 w-3.5" />
            Download .conf
          </button>
        </div>
        <div v-if="!loadingVpn && filteredPeers.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          No VPN endpoints configured yet. Contact a Platform Admin to add endpoints.
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-4 py-2.5 sm:px-5">Endpoint</th>
              <th class="px-4 py-2.5">Type</th>
              <th class="px-4 py-2.5">VPN IP</th>
              <th class="px-4 py-2.5">Status</th>
              <th class="px-4 py-2.5 text-right">RX / TX</th>
              <th class="px-4 py-2.5 text-right sm:px-5">Config</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr
              v-for="p in filteredPeers"
              :key="p.id"
              class="hover:bg-slate-800/30"
              :class="{ 'bg-slate-950/35': Boolean(p.parentPeerId) }"
            >
              <td class="px-4 py-3 sm:px-5" :class="{ 'pl-8 sm:pl-10': Boolean(p.parentPeerId) }">
                <div class="flex items-center gap-2">
                  <CornerDownRight v-if="p.parentPeerId" class="h-3.5 w-3.5 shrink-0 text-slate-500" />
                  <span
                    class="inline-block h-2 w-2 shrink-0 rounded-full"
                    :class="!p.isEnabled ? 'bg-rose-500' : p.connected ? 'bg-emerald-400' : 'bg-slate-600'"
                  />
                  <span class="font-medium text-white">{{ p.name }}</span>
                </div>
                <p v-if="p.parentPeerId" class="mt-0.5 text-[11px] text-slate-400">
                  Extra interface {{ p.wgInterfaceName || 'wg' }} on {{ p.parentPeerName || 'router' }}
                </p>
                <p v-if="p.notes" class="mt-0.5 text-[11px] text-slate-500">{{ p.notes }}</p>
              </td>
              <td class="px-4 py-3">
                <span class="rounded border px-1.5 py-0.5 font-mono text-[10px]" :class="peerBadge(p.peerType).cls">
                  {{ peerBadge(p.peerType).label }}
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-200">{{ p.assignedIp }}</td>
              <td class="px-4 py-3 font-mono text-[11px]">
                <span v-if="!p.isEnabled" class="text-rose-400">Disabled</span>
                <span v-else-if="p.connected" class="text-emerald-300">
                  Online ({{ formatDurationSeconds(p.handshakeAgeSeconds || 0) }})
                </span>
                <span v-else class="text-slate-400">
                  {{ p.handshakeAgeSeconds !== undefined ? `${formatDurationSeconds(p.handshakeAgeSeconds)} ago` : 'Offline' }}
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right font-mono text-[11px] tabular-nums">
                <span class="text-emerald-300">{{ formatBytes(p.rxBytes) }}</span>
                <span class="mx-1 text-slate-600">/</span>
                <span class="text-sky-300">{{ formatBytes(p.txBytes) }}</span>
              </td>
              <td class="px-4 py-3 text-right sm:px-5">
                <button
                  v-if="p.canDownloadConfig"
                  type="button"
                  class="inline-flex h-7 items-center gap-1 rounded border border-amber-500/40 bg-amber-500/15 px-2.5 text-[11px] font-medium text-amber-200 hover:bg-amber-500/25"
                  @click="downloadConfig(p)"
                >
                  <Download class="h-3 w-3" />
                  Download .conf
                </button>
                <span v-else class="text-[11px] text-slate-500">Read-only</span>
              </td>
            </tr>
            <tr v-if="!loadingVpn && filteredPeers.length === 0">
              <td colspan="6" class="px-4 py-6 text-center text-slate-500">
                No VPN endpoints configured yet. Contact a Platform Admin to add endpoints.
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </section>

    <VpnConfigModal :config="activeConfig" @close="activeConfig = null" />
  </div>
</template>
