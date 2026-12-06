<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw, RotateCw, ShieldCheck } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { SiteVpnServer } from '../../types/iam'
import { formatBytes, formatDurationSeconds } from '../../utils/format'
import StatusBadge from '../../components/StatusBadge.vue'
import ConfirmActionModal from '../../components/ConfirmActionModal.vue'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const toast = useToastStore()
const { t } = useI18n()
const servers = ref<SiteVpnServer[]>([])
const serversPag = usePagination(servers)
const loading = ref(false)
const serverToRestart = ref<SiteVpnServer | null>(null)
const restarting = ref(false)

let pollTimer: number | null = null

async function loadServers(silent = false) {
  if (!silent) loading.value = true
  try {
    const res = await apiRequest<{ servers: SiteVpnServer[] }>('/api/v1/iam/admin/vpn-servers')
    servers.value = res.servers || []
  } catch (err) {
    if (!silent) toast.error(err, t('platformAdmin.vpnServers.toasts.loadFailed'))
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
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">
          {{ t('platformAdmin.vpnServers.title') }}
        </h1>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.vpnServers.subtitle') }}</p>
      </div>
      <button
        type="button"
        class="hidden h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-800 md:inline-flex sm:self-auto"
        @click="loadServers(false)"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
        {{ t('common.actions.refresh') }}
      </button>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
        <div v-for="srv in serversPag.paginatedItems.value" :key="srv.id" class="space-y-2.5 p-4 text-xs">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <RouterLink
                :to="`/admin/sites/${srv.siteId}?tab=wireguard`"
                class="block truncate text-sm font-semibold text-white transition hover:text-indigo-300"
              >
                {{ srv.siteName || srv.siteId.slice(0, 8) }}
              </RouterLink>
              <p class="mt-0.5 truncate font-mono text-[11px] text-slate-400">{{ srv.publicHost }}:{{ srv.listenPort }}</p>
            </div>
            <StatusBadge :status="(srv.status as any) || 'UNKNOWN'" size="sm" class="shrink-0" />
          </div>
          <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800/80 bg-slate-950/60 px-3 py-2 font-mono text-[11px]">
            <span class="truncate text-slate-400">{{ srv.nodeName }}</span>
            <span class="shrink-0 tabular-nums text-slate-200">
              <span class="text-emerald-300">{{ srv.connectedPeers }}</span>
              <span class="text-slate-500"> {{ t('platformAdmin.vpnServers.onlineSuffix', { total: srv.totalPeers }) }}</span>
            </span>
          </div>
          <p v-if="srv.lastError" class="break-words rounded-lg border border-rose-500/30 bg-rose-500/10 px-2.5 py-1.5 text-[11px] text-rose-300">
            {{ srv.lastError }}
          </p>
          <div class="flex items-center gap-2 pt-0.5">
            <RouterLink
              :to="`/admin/sites/${srv.siteId}?tab=wireguard`"
              class="inline-flex h-9 flex-1 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 hover:bg-indigo-500/25"
            >
              <ShieldCheck class="h-3.5 w-3.5" /> {{ t('platformAdmin.vpnServers.endpointsButton') }}
            </RouterLink>
            <button
              type="button"
              :disabled="!srv.isActive"
              class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 hover:bg-slate-700 disabled:opacity-50"
              @click="serverToRestart = srv"
            >
              <RotateCw class="h-3.5 w-3.5" /> {{ t('platformAdmin.vpnServers.restartButton') }}
            </button>
          </div>
        </div>
        <div v-if="!loading && servers.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ t('platformAdmin.vpnServers.empty') }}
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-4 py-3">{{ t('platformAdmin.vpnServers.table.siteEndpoint') }}</th>
              <th class="px-4 py-3">{{ t('platformAdmin.vpnServers.table.orchestrator') }}</th>
              <th class="px-4 py-3">{{ t('platformAdmin.vpnServers.table.status') }}</th>
              <th class="px-4 py-3 text-right">{{ t('platformAdmin.vpnServers.table.peers') }}</th>
              <th class="px-4 py-3 text-right">{{ t('platformAdmin.vpnServers.table.rxTx') }}</th>
              <th class="px-4 py-3 text-right">{{ t('platformAdmin.vpnServers.table.uptime') }}</th>
              <th class="px-4 py-3 text-right">{{ t('platformAdmin.vpnServers.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="srv in serversPag.paginatedItems.value" :key="srv.id" class="hover:bg-slate-800/30">
              <td class="px-4 py-3">
                <RouterLink
                  :to="`/admin/sites/${srv.siteId}?tab=wireguard`"
                  class="font-medium text-white transition hover:text-indigo-300"
                >
                  {{ srv.siteName || srv.siteId.slice(0, 8) }}
                </RouterLink>
                <p class="font-mono text-[11px] text-slate-300">{{ srv.publicHost }}:{{ srv.listenPort }}</p>
                <p class="font-mono text-[10px] text-slate-500">{{ srv.subnetCidr }} | MTU {{ srv.mtu }}</p>
              </td>
              <td class="px-4 py-3 font-mono text-[11px] text-slate-300">
                <p>{{ srv.nodeName }}</p>
                <p v-if="srv.nodeLabel" class="text-[10px] text-slate-500">{{ srv.nodeLabel }}</p>
              </td>
              <td class="space-y-1 px-4 py-3">
                <StatusBadge :status="(srv.status as any) || 'UNKNOWN'" size="sm" />
                <p class="font-mono text-[10px] text-slate-500">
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
              <td class="px-4 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <RouterLink
                    :to="`/admin/sites/${srv.siteId}?tab=wireguard`"
                    class="inline-flex h-8 items-center gap-1 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-2.5 text-[11px] font-medium text-indigo-200 transition hover:bg-indigo-500/25"
                  >
                    <ShieldCheck class="h-3.5 w-3.5" />
                    {{ t('platformAdmin.vpnServers.endpointsButton') }}
                  </RouterLink>
                  <button
                    type="button"
                    :disabled="!srv.isActive"
                    class="inline-flex h-8 items-center gap-1 rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-50"
                    @click="serverToRestart = srv"
                  >
                    <RotateCw class="h-3.5 w-3.5" />
                    {{ t('platformAdmin.vpnServers.restartButton') }}
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="!loading && servers.length === 0">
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
