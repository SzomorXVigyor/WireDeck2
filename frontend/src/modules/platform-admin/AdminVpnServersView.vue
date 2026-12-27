<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw, RotateCw, ShieldCheck } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { SiteVpnServer } from '../../types/iam'
import { formatBytes, formatDurationSeconds } from '../../utils/format'
import ListRow from '../../components/ListRow.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import ConfirmActionModal from '../../components/ConfirmActionModal.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const toast = useToastStore()
const { t } = useI18n()
const servers = ref<SiteVpnServer[]>([])
const serversPag = usePagination(servers)
const loading = ref(true)
const loadError = ref<string | null>(null)
const serverToRestart = ref<SiteVpnServer | null>(null)
const restarting = ref(false)

let pollTimer: number | null = null

async function loadServers(silent = false) {
  if (!silent) {
    loading.value = true
    loadError.value = null
  }
  try {
    const res = await apiRequest<{ servers: SiteVpnServer[] }>('/api/v1/iam/admin/vpn-servers')
    servers.value = res.servers || []
    loadError.value = null
  } catch (err) {
    if (!silent) {
      loadError.value = err instanceof Error ? err.message : t('platformAdmin.vpnServers.toasts.loadFailed')
      toast.error(err, t('platformAdmin.vpnServers.toasts.loadFailed'))
    }
  } finally {
    loading.value = false
  }
}

async function confirmRestart() {
  if (!serverToRestart.value || restarting.value) return
  const target = serverToRestart.value
  restarting.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/sites/${target.siteId}/vpn/restart`, { method: 'POST' })
    serverToRestart.value = null
    toast.success(
      t('platformAdmin.vpnServers.toasts.restarted', { target: target.siteName || target.siteId }),
    )
    await loadServers(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.vpnServers.toasts.restartFailed'))
  } finally {
    restarting.value = false
  }
}

onMounted(() => {
  void loadServers(false)
  pollTimer = window.setInterval(() => {
    if (!document.hidden) void loadServers(true)
  }, 15000)
})

onUnmounted(() => {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="wd-page-head">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">
          {{ t('platformAdmin.vpnServers.title') }}
        </h1>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.vpnServers.subtitle') }}</p>
      </div>
      <button
        type="button"
        class="hidden h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-800 lg:inline-flex"
        @click="loadServers(false)"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
        {{ t('common.actions.refresh') }}
      </button>
    </div>

    <div
      v-if="loadError && servers.length === 0"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-lg border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <span>{{ loadError }}</span>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadServers(false)"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <div class="wd-list">
      <!-- Loading Skeleton -->
      <div v-if="loading && servers.length === 0" aria-busy="true" class="divide-y divide-slate-800/70">
        <div v-for="idx in 3" :key="idx" class="flex animate-pulse items-center justify-between gap-4 px-4 py-4">
          <div class="space-y-2">
            <div class="h-4 w-44 rounded bg-slate-800" />
            <div class="h-3 w-52 rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-24 rounded-lg bg-slate-800/70" />
        </div>
      </div>

      <template v-else>
        <!-- Mobile & Tablet Cards (< xl so 7-col table stays spacious) -->
        <div class="wd-rows xl:hidden">
          <ListRow v-for="srv in serversPag.paginatedItems.value" :key="srv.id" :title="srv.siteName || srv.siteId.slice(0, 8)">
            <template #meta>
              <span class="truncate font-mono">{{ srv.publicHost }}:{{ srv.listenPort }}</span>
              <span class="shrink-0 tabular-nums">
                <span class="text-emerald-300">{{ srv.connectedPeers }}</span> {{ t('platformAdmin.vpnServers.onlineSuffix', { total: srv.totalPeers }) }}
              </span>
            </template>
            <template #aside>
              <StatusBadge :status="(srv.status as any) || 'UNKNOWN'" class="shrink-0" />
            </template>
            <dl class="wd-facts">
              <div>
                <dt>{{ t('platformAdmin.vpnServers.table.siteEndpoint') }}</dt>
                <dd class="break-all font-mono text-xs">{{ srv.publicHost }}:{{ srv.listenPort }}<br /><span class="text-slate-400">{{ srv.subnetCidr }} | MTU {{ srv.mtu }}</span></dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.vpnServers.table.orchestrator') }}</dt>
                <dd>{{ srv.nodeName }}<template v-if="srv.nodeLabel"> ({{ srv.nodeLabel }})</template></dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.vpnServers.table.peers') }}</dt>
                <dd class="font-mono tabular-nums">{{ srv.connectedPeers }} / {{ srv.totalPeers }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.vpnServers.table.rxTx') }}</dt>
                <dd class="font-mono text-xs tabular-nums">{{ formatBytes(srv.rxBytes) }} / {{ formatBytes(srv.txBytes) }}</dd>
              </div>
              <div>
                <dt>{{ t('platformAdmin.vpnServers.table.uptime') }}</dt>
                <dd class="tabular-nums">{{ srv.uptimeSeconds > 0 ? formatDurationSeconds(srv.uptimeSeconds) : '-' }}</dd>
              </div>
              <p v-if="srv.lastError" role="alert" class="break-words py-2.5 text-xs text-rose-300">{{ srv.lastError }}</p>
            </dl>
            <template #actions>
              <RouterLink class="wd-sheet-btn" :to="`/admin/sites/${srv.siteId}?tab=wireguard`">
                <ShieldCheck class="h-4 w-4" aria-hidden="true" /> {{ t('platformAdmin.vpnServers.endpointsButton') }}
              </RouterLink>
              <button type="button" class="wd-sheet-btn" :disabled="!srv.isActive" @click="serverToRestart = srv">
                <RotateCw class="h-4 w-4" aria-hidden="true" /> {{ t('platformAdmin.vpnServers.restartButton') }}
              </button>
            </template>
          </ListRow>
          <p v-if="servers.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
            {{ t('platformAdmin.vpnServers.empty') }}
          </p>
        </div>

        <!-- Desktop Table (xl+) -->
        <div class="hidden overflow-x-auto xl:block">
          <table class="w-full text-left text-xs">
            <thead class="wd-band">
              <tr>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.vpnServers.table.siteEndpoint') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.vpnServers.table.orchestrator') }}</th>
                <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('platformAdmin.vpnServers.table.status') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.vpnServers.table.peers') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.vpnServers.table.rxTx') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.vpnServers.table.uptime') }}</th>
                <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('platformAdmin.vpnServers.table.actions') }}</th>
              </tr>
            </thead>
            <tbody class="wd-rows">
              <tr v-for="srv in serversPag.paginatedItems.value" :key="srv.id">
                <td class="max-w-[240px] px-4 py-3">
                  <RouterLink
                    :to="`/admin/sites/${srv.siteId}?tab=wireguard`"
                    class="block truncate font-medium text-white transition hover:text-indigo-300"
                    :title="srv.siteName || srv.siteId"
                  >
                    {{ srv.siteName || srv.siteId.slice(0, 8) }}
                  </RouterLink>
                  <p class="truncate font-mono text-[11px] text-slate-300">{{ srv.publicHost }}:{{ srv.listenPort }}</p>
                  <p class="truncate font-mono text-[10px] text-slate-500">{{ srv.subnetCidr }} | MTU {{ srv.mtu }}</p>
                </td>
                <td class="max-w-[180px] px-4 py-3 font-mono text-[11px] text-slate-300">
                  <p class="truncate">{{ srv.nodeName }}</p>
                  <p v-if="srv.nodeLabel" class="truncate text-[10px] text-slate-500">{{ srv.nodeLabel }}</p>
                </td>
                <td class="space-y-1 px-4 py-3">
                  <StatusBadge :status="(srv.status as any) || 'UNKNOWN'" />
                  <p class="text-[11px] text-slate-500">
                    {{ srv.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
                  </p>
                  <p v-if="srv.lastError" class="max-w-xs truncate text-[10px] text-rose-400" :title="srv.lastError">{{ srv.lastError }}</p>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right font-mono tabular-nums text-slate-200">
                  <span class="text-emerald-300">{{ srv.connectedPeers }}</span>
                  <span class="text-slate-500"> / {{ srv.totalPeers }}</span>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right font-mono tabular-nums">
                  <p class="text-emerald-300">{{ formatBytes(srv.rxBytes) }}</p>
                  <p class="text-[11px] text-sky-300">{{ formatBytes(srv.txBytes) }}</p>
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right font-mono tabular-nums text-slate-300">
                  {{ srv.uptimeSeconds > 0 ? formatDurationSeconds(srv.uptimeSeconds) : '-' }}
                </td>
                <td class="whitespace-nowrap px-4 py-3 text-right">
                  <div class="wd-actions">
                    <RouterLink
                      :to="`/admin/sites/${srv.siteId}?tab=wireguard`"
                      class="wd-act"
                    >
                      <ShieldCheck class="h-3.5 w-3.5" aria-hidden="true" />
                      {{ t('platformAdmin.vpnServers.endpointsButton') }}
                    </RouterLink>
                    <button
                      type="button"
                      :disabled="!srv.isActive"
                      class="wd-act"
                      @click="serverToRestart = srv"
                    >
                      <RotateCw class="h-3.5 w-3.5" aria-hidden="true" />
                      {{ t('platformAdmin.vpnServers.restartButton') }}
                    </button>
                  </div>
                </td>
              </tr>
              <tr v-if="servers.length === 0">
                <td colspan="7" class="px-4 py-8 text-center text-slate-500">{{ t('platformAdmin.vpnServers.empty') }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <TablePagination
          v-model:page="serversPag.page.value"
          v-model:page-size="serversPag.pageSize.value"
          :total-items="serversPag.totalItems.value"
        />
      </template>
    </div>

    <ConfirmActionModal
      :open="Boolean(serverToRestart)"
      :title="t('platformAdmin.vpnServers.restartModal.title')"
      :item-name="serverToRestart ? `${serverToRestart.siteName || serverToRestart.siteId} (${serverToRestart.publicHost}:${serverToRestart.listenPort})` : ''"
      :description="t('platformAdmin.vpnServers.restartModal.description')"
      :confirm-label="t('platformAdmin.vpnServers.restartModal.confirmLabel')"
      tone="warning"
      :busy="restarting"
      @close="serverToRestart = null"
      @confirm="confirmRestart"
    />
  </div>
</template>
