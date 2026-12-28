<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Check, Copy, Power, RefreshCw, RotateCw } from 'lucide-vue-next'
import { apiRequest, mayHaveBeenSaved } from '../services/api'
import { useToastStore } from '../stores/toast'
import { copyToClipboard } from '../utils/clipboard'
import type { SiteLimits, SiteVpnDetails, VpnPeer, VpnPeerConfigDownload } from '../types/iam'
import { formatBytes } from '../utils/format'
import StatusBadge from './StatusBadge.vue'
import ConfirmActionModal from './ConfirmActionModal.vue'
import DeleteConfirmModal from './DeleteConfirmModal.vue'
import RouterInfoModal from './RouterInfoModal.vue'
import VpnConfigModal from './VpnConfigModal.vue'
import VpnEndpointsList from './VpnEndpointsList.vue'
import VpnPeerFormModal from './VpnPeerFormModal.vue'

const props = defineProps<{
  siteId: string
  siteLimits?: SiteLimits
}>()

const { t } = useI18n()
const toast = useToastStore()

const details = ref<SiteVpnDetails | null>(null)
const loading = ref(false)
const togglingServer = ref(false)
const restartingServer = ref(false)
const copiedKey = ref<string | null>(null)

const allPeers = computed(() => details.value?.peers || [])

// Download modal
const activeConfig = ref<VpnPeerConfigDownload | null>(null)

// Add / Edit Peer Modal
const showPeerModal = ref(false)
const editingPeer = ref<VpnPeer | null>(null)

// Confirm modals
const peerToDelete = ref<VpnPeer | null>(null)
const peerToRotate = ref<VpnPeer | null>(null)
const routerPeer = ref<VpnPeer | null>(null)
const confirmToggleVpn = ref(false)
const rotating = ref(false)

let pollTimer: number | null = null

async function loadVPN(silent = false) {
  if (!props.siteId) return
  if (!silent) loading.value = true
  try {
    details.value = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${props.siteId}/vpn`)
  } catch (err) {
    if (!silent) toast.error(err, t('platformAdmin.vpnPanel.toast.loadFailed'))
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void loadVPN(false)
  pollTimer = window.setInterval(() => {
    if (!document.hidden) void loadVPN(true)
  }, 15000)
})

onUnmounted(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})

watch(
  () => props.siteId,
  () => {
    void loadVPN(false)
  },
)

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

function openPeerModal(peer: VpnPeer | null) {
  editingPeer.value = peer
  showPeerModal.value = true
}

function childInterfaceCount(routerId: string): number {
  return allPeers.value.filter((p) => p.parentPeerId === routerId).length
}

const deleteConfirmDescription = computed(() => {
  if (!peerToDelete.value) return ''
  const children = childInterfaceCount(peerToDelete.value.id)
  if (children > 0) {
    return t('platformAdmin.vpnPanel.confirm.deleteWithChildrenDesc', { count: children })
  }
  return t('platformAdmin.vpnPanel.confirm.deleteSingleDesc')
})

async function togglePeerEnabled(p: VpnPeer) {
  try {
    const res = await apiRequest<{ peer: VpnPeer; warnings?: string[] }>(
      `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${p.id}`,
      {
        method: 'PATCH',
        body: JSON.stringify({ isEnabled: !p.isEnabled }),
      },
    )
    toast.success(
      res.peer.isEnabled
        ? t('platformAdmin.vpnPanel.toast.peerEnabled', { name: res.peer.name })
        : t('platformAdmin.vpnPanel.toast.peerDisabled', { name: res.peer.name }),
    )
    if (res.warnings?.length) toast.warning(res.warnings.join(' '))
    await loadVPN(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.peerStateFailed'))
  }
}

async function downloadPeerConfig(p: VpnPeer) {
  try {
    activeConfig.value = await apiRequest<VpnPeerConfigDownload>(
      `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${p.id}/config`,
    )
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.fetchConfigFailed'))
  }
}

interface RotatedPeer {
  peer: VpnPeer
  config?: VpnPeerConfigDownload
  warnings?: string[]
}

/** After a rotation without a clear answer: another public key on the server means it did go through. */
async function findRotated(target: VpnPeer): Promise<RotatedPeer | null> {
  const { peers } = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${props.siteId}/vpn`)
  const peer = peers.find((p) => p.id === target.id)
  if (!peer || peer.publicKey === target.publicKey) return null
  if (!peer.canDownloadConfig) return { peer }
  const config = await apiRequest<VpnPeerConfigDownload>(
    `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${peer.id}/config`,
  )
  return { peer, config }
}

async function confirmRotatePeer() {
  if (!peerToRotate.value || rotating.value) return
  const target = peerToRotate.value
  let unclear = false
  rotating.value = true
  try {
    const res = await apiRequest<RotatedPeer>(
      `/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${target.id}/rotate-keys`,
      { method: 'POST' },
    ).catch(async (err: unknown) => {
      unclear = mayHaveBeenSaved(err)
      const rotated = unclear ? await findRotated(target) : null
      unclear = false
      if (!rotated) throw err
      return rotated
    })
    peerToRotate.value = null
    toast.success(t('platformAdmin.vpnPanel.toast.keysRotated', { name: target.name }))
    if (res.warnings?.length) toast.warning(res.warnings.join(' '))
    if (res.config) {
      activeConfig.value = res.config
    }
    await loadVPN(true)
  } catch (err) {
    if (unclear) toast.warning(t('platformAdmin.vpnPanel.toast.rotateUnclear', { name: target.name }))
    else toast.error(err, t('platformAdmin.vpnPanel.toast.rotateFailed'))
  } finally {
    rotating.value = false
  }
}

async function confirmDeletePeer() {
  const target = peerToDelete.value
  peerToDelete.value = null
  if (!target) return
  try {
    const res = await apiRequest<{ warnings?: string[] }>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/peers/${target.id}`, {
      method: 'DELETE',
    })
    if (res?.warnings && res.warnings.length > 0) {
      toast.info(res.warnings[0])
    } else {
      toast.success(t('platformAdmin.vpnPanel.toast.peerRemoved', { name: target.name, ip: target.assignedIp }))
    }
    await loadVPN(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.deleteFailed'))
  }
}

async function confirmToggleServerActive() {
  if (!details.value || togglingServer.value) return
  const nextActive = !details.value.server.isActive
  togglingServer.value = true
  try {
    details.value = await apiRequest<SiteVpnDetails>(`/api/v1/iam/admin/sites/${props.siteId}/vpn/active`, {
      method: 'POST',
      body: JSON.stringify({ active: nextActive }),
    })
    confirmToggleVpn.value = false
    toast.success(
      nextActive
        ? t('platformAdmin.vpnPanel.toast.serverStarted')
        : t('platformAdmin.vpnPanel.toast.serverStopped'),
    )
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.serverToggleFailed'))
  } finally {
    togglingServer.value = false
  }
}

async function restartVpnServer() {
  if (restartingServer.value) return
  restartingServer.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${props.siteId}/vpn/restart`, { method: 'POST' })
    toast.success(t('platformAdmin.vpnPanel.toast.serverRestarted'))
    await loadVPN(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnPanel.toast.serverRestartFailed'))
  } finally {
    restartingServer.value = false
  }
}
</script>

<template>
  <div class="space-y-5">
    <div v-if="loading && !details" class="wd-panel p-8 text-center text-xs text-slate-400">
      {{ t('platformAdmin.vpnPanel.loadingServer') }}
    </div>

    <template v-else-if="details">
      <!-- Managed VPN Server Header Card -->
      <section class="wd-list">
        <div class="wd-toolbar">
          <div>
            <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <h2 class="text-sm font-semibold text-white">{{ t('platformAdmin.vpnPanel.serverTitle') }}</h2>
              <StatusBadge :status="details.server.status || 'UNKNOWN'" />
              <span class="font-mono text-xs text-slate-300">
                {{ details.server.nodeName }}
              </span>
            </div>
            <p class="mt-0.5 hidden text-xs text-slate-400 lg:block">
              {{ t('platformAdmin.vpnPanel.serverSubtitle') }}
            </p>
          </div>
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="hidden h-9 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 lg:inline-flex"
              @click="loadVPN(false)"
            >
              <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
              {{ t('common.actions.refresh') }}
            </button>
            <button
              type="button"
              :disabled="restartingServer || !details.server.isActive"
              class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50 sm:h-9"
              @click="restartVpnServer"
            >
              <RotateCw class="h-3.5 w-3.5" :class="{ 'animate-spin': restartingServer }" />
              {{ t('platformAdmin.vpnPanel.restart') }}
            </button>
            <button
              type="button"
              :disabled="togglingServer"
              class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition disabled:opacity-50 sm:h-9"
              :class="
                details.server.isActive
                  ? 'border-rose-500/40 bg-rose-500/15 text-rose-200 hover:bg-rose-500/25'
                  : 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
              "
              @click="confirmToggleVpn = true"
            >
              <Power class="h-3.5 w-3.5" />
              {{ details.server.isActive ? t('platformAdmin.vpnPanel.stopVpn') : t('platformAdmin.vpnPanel.startVpn') }}
            </button>
          </div>
        </div>

        <dl class="grid gap-x-6 gap-y-3.5 px-4 py-3.5 text-xs sm:grid-cols-2 xl:grid-cols-4">
          <div class="min-w-0">
            <dt class="text-slate-500">{{ t('platformAdmin.vpnPanel.publicEndpoint') }}</dt>
            <dd class="mt-1 break-all font-mono text-slate-100">
              {{ details.server.publicHost }}:{{ details.server.listenPort }}
            </dd>
          </div>
          <div class="min-w-0">
            <dt class="text-slate-500">{{ t('platformAdmin.vpnPanel.vpnSubnetServerIp') }}</dt>
            <dd class="mt-1 font-mono text-slate-100">
              {{ details.server.subnetCidr }} <span class="text-slate-500">({{ details.server.serverIp }})</span>
            </dd>
          </div>
          <div class="min-w-0">
            <dt class="text-slate-500">{{ t('platformAdmin.vpnPanel.onlinePeers') }}</dt>
            <dd class="mt-1 font-mono tabular-nums text-slate-100">
              {{
                t('platformAdmin.vpnPanel.onlinePeersCount', {
                  connected: details.server.connectedPeers,
                  total: details.server.totalPeers,
                })
              }}
              <span class="block text-[11px] text-slate-400">
                RX {{ formatBytes(details.server.rxBytes) }} | TX {{ formatBytes(details.server.txBytes) }}
              </span>
            </dd>
          </div>
          <div class="min-w-0">
            <dt class="text-slate-500">{{ t('platformAdmin.vpnPanel.serverPublicKey', { mtu: details.server.mtu }) }}</dt>
            <dd class="mt-1 flex items-center gap-1.5 font-mono text-slate-200">
              <span class="truncate" :title="details.server.publicKey">{{ details.server.publicKey }}</span>
              <button
                type="button"
                :title="t('platformAdmin.vpnPanel.serverPublicKey', { mtu: details.server.mtu })"
                :aria-label="t('platformAdmin.vpnPanel.serverPublicKey', { mtu: details.server.mtu })"
                class="inline-flex h-10 w-10 shrink-0 sm:h-6 sm:w-6 items-center justify-center rounded text-slate-400 hover:bg-slate-800 hover:text-white"
                @click="copyText(details.server.publicKey)"
              >
                <Check v-if="copiedKey === details.server.publicKey" class="h-3.5 w-3.5 text-emerald-400" />
                <Copy v-else class="h-3.5 w-3.5" />
              </button>
            </dd>
          </div>
        </dl>

        <p
          v-if="details.server.lastError"
          class="border-t border-rose-500/30 bg-rose-500/10 px-4 py-2.5 text-xs text-rose-300"
        >
          {{ details.server.lastError }}
        </p>
      </section>

      <VpnEndpointsList
        :peers="allPeers"
        :site-limits="siteLimits"
        @add="openPeerModal(null)"
        @edit="openPeerModal"
        @download="downloadPeerConfig"
        @toggle="togglePeerEnabled"
        @router="routerPeer = $event"
        @rotate="peerToRotate = $event"
        @delete="peerToDelete = $event"
      />
    </template>

    <VpnPeerFormModal
      :open="showPeerModal"
      :site-id="siteId"
      :peer="editingPeer"
      :peers="allPeers"
      :site-limits="siteLimits"
      @close="showPeerModal = false"
      @config="activeConfig = $event"
      @changed="loadVPN(true)"
    />

    <!-- Config Download / Copy Modal -->
    <VpnConfigModal :config="activeConfig" @close="activeConfig = null" />

    <!-- MikroTik router version / update dialog -->
    <RouterInfoModal :site-id="siteId" :peer="routerPeer" @close="routerPeer = null" />

    <!-- Confirm Start/Stop Managed VPN Server -->
    <ConfirmActionModal
      :open="confirmToggleVpn"
      :title="details?.server.isActive ? t('platformAdmin.vpnPanel.confirm.stopServerTitle') : t('platformAdmin.vpnPanel.confirm.startServerTitle')"
      :item-name="details ? `${details.server.publicHost}:${details.server.listenPort}` : ''"
      :description="
        details?.server.isActive
          ? t('platformAdmin.vpnPanel.confirm.stopServerDesc')
          : t('platformAdmin.vpnPanel.confirm.startServerDesc')
      "
      :confirm-label="details?.server.isActive ? t('platformAdmin.vpnPanel.confirm.stopServerAction') : t('platformAdmin.vpnPanel.confirm.startServerAction')"
      :tone="details?.server.isActive ? 'danger' : 'success'"
      :busy="togglingServer"
      @close="confirmToggleVpn = false"
      @confirm="confirmToggleServerActive"
    />

    <!-- Confirm Key Rotation -->
    <ConfirmActionModal
      :open="Boolean(peerToRotate)"
      :title="t('platformAdmin.vpnPanel.confirm.rotateTitle')"
      :item-name="peerToRotate ? `${peerToRotate.name} (${peerToRotate.assignedIp})` : ''"
      :description="t('platformAdmin.vpnPanel.confirm.rotateDesc')"
      :confirm-label="t('platformAdmin.vpnPanel.confirm.rotateAction')"
      tone="warning"
      :busy="rotating"
      @close="peerToRotate = null"
      @confirm="confirmRotatePeer"
    />

    <!-- Confirm Delete Endpoint -->
    <DeleteConfirmModal
      :open="Boolean(peerToDelete)"
      :title="t('platformAdmin.vpnPanel.confirm.deleteTitle')"
      :item-name="peerToDelete ? `${peerToDelete.name} (${peerToDelete.assignedIp})` : ''"
      :description="deleteConfirmDescription"
      @close="peerToDelete = null"
      @confirm="confirmDeletePeer"
    />
  </div>
</template>
