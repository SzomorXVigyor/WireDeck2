<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { RefreshCw, Server, Snowflake, Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { VpnNode } from '../../types/iam'
import { formatDateTime } from '../../utils/format'
import DeleteConfirmModal from '../../components/DeleteConfirmModal.vue'

const toast = useToastStore()
const { t } = useI18n()
const nodes = ref<VpnNode[]>([])
const loading = ref(false)
const togglingId = ref<string | null>(null)
const nodeToRemove = ref<VpnNode | null>(null)
const removing = ref(false)

let pollTimer: number | null = null

function canRemove(n: VpnNode): boolean {
  return !n.online && n.usedPorts === 0 && n.activeTunnelCount === 0
}

function removeTooltip(n: VpnNode): string {
  if (n.online) return t('platformAdmin.nodes.removeTooltipOnline')
  if (n.usedPorts > 0 || n.activeTunnelCount > 0) return t('platformAdmin.nodes.removeTooltipInUse')
  return t('platformAdmin.nodes.removeTooltipReady')
}

async function loadNodes(silent = false) {
  if (!silent) loading.value = true
  try {
    const res = await apiRequest<{ nodes: VpnNode[] }>('/api/v1/iam/admin/vpn-nodes')
    nodes.value = res.nodes || []
  } catch (err) {
    if (!silent) toast.error(err, t('platformAdmin.nodes.toasts.loadFailed'))
  } finally {
    loading.value = false
  }
}

async function toggleActive(n: VpnNode) {
  if (togglingId.value) return
  togglingId.value = n.id
  try {
    const next = !n.isActive
    await apiRequest(`/api/v1/iam/admin/vpn-nodes/${n.id}`, {
      method: 'PATCH',
      body: JSON.stringify({ isActive: next }),
    })
    toast.success(
      next
        ? t('platformAdmin.nodes.toasts.unfrozen', { name: n.name })
        : t('platformAdmin.nodes.toasts.frozen', { name: n.name }),
    )
    await loadNodes(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.nodes.toasts.updateFailed'))
  } finally {
    togglingId.value = null
  }
}

async function confirmRemoveNode() {
  const target = nodeToRemove.value
  if (!target || removing.value) return
  removing.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/vpn-nodes/${target.id}`, { method: 'DELETE' })
    nodeToRemove.value = null
    toast.success(t('platformAdmin.nodes.toasts.removed', { name: target.name }))
    await loadNodes(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.nodes.toasts.removeFailed'))
  } finally {
    removing.value = false
  }
}

onMounted(() => {
  void loadNodes(false)
  pollTimer = window.setInterval(() => {
    if (!document.hidden) void loadNodes(true)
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
          {{ t('platformAdmin.nodes.title') }}
        </h1>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('platformAdmin.nodes.subtitle') }}</p>
      </div>
      <button
        type="button"
        class="hidden h-9 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-800 md:inline-flex sm:self-auto"
        @click="loadNodes(false)"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': loading }" />
        {{ t('common.actions.refresh') }}
      </button>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile Cards -->
      <div class="divide-y divide-slate-800/70 md:hidden">
        <div v-for="n in nodes" :key="n.id" class="space-y-2.5 p-4 text-xs">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-1.5">
                <span class="inline-block h-2 w-2 shrink-0 rounded-full" :class="n.online ? 'bg-emerald-400' : 'bg-rose-500'" />
                <span class="truncate text-sm font-semibold text-white">{{ n.name }}</span>
                <span v-if="n.label" class="rounded border border-slate-700 bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-300">
                  {{ n.label }}
                </span>
              </div>
              <p class="mt-1 truncate font-mono text-[11px] text-slate-400">{{ n.accessHost }}</p>
            </div>
            <div class="flex shrink-0 flex-col items-end gap-1">
              <span
                class="rounded-full px-2 py-0.5 font-mono text-[10px] font-medium"
                :class="n.online ? 'bg-emerald-500/15 text-emerald-300' : 'bg-rose-500/15 text-rose-300'"
              >
                {{ n.online ? t('common.status.ONLINE') : t('common.status.OFFLINE') }}
              </span>
              <span
                v-if="!n.isActive"
                class="rounded-full bg-sky-500/15 px-2 py-0.5 font-mono text-[10px] font-medium text-sky-300"
              >
                {{ t('platformAdmin.nodes.frozenBadge') }}
              </span>
            </div>
          </div>
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap gap-1.5">
              <span
                v-if="n.enableVpnServers"
                class="rounded border border-indigo-500/30 bg-indigo-500/15 px-1.5 py-0.5 font-mono text-[10px] text-indigo-200"
              >
                {{ t('platformAdmin.nodes.featureVpnServer') }}
              </span>
              <span
                v-if="n.enableTunnels"
                class="rounded border border-sky-500/30 bg-sky-500/15 px-1.5 py-0.5 font-mono text-[10px] text-sky-200"
              >
                {{ t('platformAdmin.nodes.featureTunnel') }}
              </span>
            </div>
            <span class="font-mono text-[11px] tabular-nums text-slate-300">
              {{ t('platformAdmin.nodes.countSummary', { vpn: n.activeVpnCount, tunnel: n.activeTunnelCount }) }}
            </span>
          </div>
          <div class="flex items-center gap-2 pt-0.5">
            <button
              type="button"
              :disabled="togglingId === n.id"
              class="inline-flex h-9 flex-1 items-center justify-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition disabled:opacity-50"
              :class="
                n.isActive
                  ? 'border-slate-700 bg-slate-800 text-slate-200 hover:bg-slate-700'
                  : 'border-sky-500/40 bg-sky-500/15 text-sky-200 hover:bg-sky-500/25'
              "
              @click="toggleActive(n)"
            >
              <Snowflake class="h-3.5 w-3.5" />
              {{ n.isActive ? t('platformAdmin.nodes.freezeButton') : t('platformAdmin.nodes.unfreezeButton') }}
            </button>
            <button
              type="button"
              :disabled="!canRemove(n)"
              :title="removeTooltip(n)"
              class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-rose-500/30 bg-rose-500/10 px-3 text-xs font-medium text-rose-300 transition hover:bg-rose-500/20 disabled:cursor-not-allowed disabled:opacity-40"
              @click="nodeToRemove = n"
            >
              <Trash2 class="h-3.5 w-3.5" />
              {{ t('platformAdmin.nodes.removeButton') }}
            </button>
          </div>
        </div>
        <div v-if="!loading && nodes.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ t('platformAdmin.nodes.empty') }}
        </div>
      </div>

      <!-- Desktop Table -->
      <div class="hidden overflow-x-auto md:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="px-4 py-3">{{ t('platformAdmin.nodes.table.orchestrator') }}</th>
              <th class="px-4 py-3">{{ t('platformAdmin.nodes.table.features') }}</th>
              <th class="px-4 py-3">{{ t('platformAdmin.nodes.table.status') }}</th>
              <th class="px-4 py-3">{{ t('platformAdmin.nodes.table.accessHost') }}</th>
              <th class="px-4 py-3">{{ t('platformAdmin.nodes.table.vpnPorts') }}</th>
              <th class="px-4 py-3 text-right">{{ t('platformAdmin.nodes.table.vpnsTunnels') }}</th>
              <th class="px-4 py-3 text-right">{{ t('platformAdmin.nodes.table.lastHeartbeat') }}</th>
              <th class="px-4 py-3 text-right">{{ t('platformAdmin.nodes.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="n in nodes" :key="n.id" class="hover:bg-slate-800/30">
              <td class="px-4 py-3">
                <div class="flex items-center gap-2">
                  <Server class="h-4 w-4 shrink-0 text-indigo-400" />
                  <span class="font-medium text-white">{{ n.name }}</span>
                  <span
                    v-if="n.label"
                    class="rounded border border-slate-700 bg-slate-800 px-1.5 py-0.5 font-mono text-[10px] text-slate-300"
                  >
                    {{ n.label }}
                  </span>
                </div>
                <p class="mt-0.5 font-mono text-[10px] text-slate-500">{{ n.apiUrl }}</p>
              </td>
              <td class="px-4 py-3">
                <div class="flex flex-wrap gap-1">
                  <span
                    v-if="n.enableVpnServers"
                    class="rounded border border-indigo-500/30 bg-indigo-500/15 px-1.5 py-0.5 font-mono text-[10px] text-indigo-200"
                  >
                    {{ t('platformAdmin.nodes.featureVpnServer') }}
                  </span>
                  <span
                    v-if="n.enableTunnels"
                    class="rounded border border-sky-500/30 bg-sky-500/15 px-1.5 py-0.5 font-mono text-[10px] text-sky-200"
                  >
                    {{ t('platformAdmin.nodes.featureTunnel') }}
                  </span>
                </div>
              </td>
              <td class="px-4 py-3">
                <div class="flex items-center gap-1.5">
                  <span class="inline-block h-2 w-2 rounded-full" :class="n.online ? 'bg-emerald-400' : 'bg-rose-500'" />
                  <span class="font-mono text-[11px]" :class="n.online ? 'text-emerald-300' : 'text-rose-300'">
                    {{ n.online ? t('common.status.ONLINE') : t('common.status.OFFLINE') }}
                  </span>
                </div>
                <p v-if="!n.isActive" class="font-mono text-[10px] text-sky-400">{{ t('platformAdmin.nodes.frozenBadge') }}</p>
              </td>
              <td class="px-4 py-3 font-mono text-[11px] text-slate-200">
                <p>{{ n.accessHost }}</p>
                <p v-if="n.publicHost && n.publicHost !== n.accessHost" class="text-[10px] text-slate-500">
                  {{ t('platformAdmin.nodes.publicPrefix', { host: n.publicHost }) }}
                </p>
              </td>
              <td class="px-4 py-3 font-mono text-[11px] tabular-nums text-slate-300">
                <template v-if="n.enableVpnServers">
                  <p>{{ n.portMin }}-{{ n.portMax }}</p>
                  <p class="text-[10px] text-slate-500">
                    {{ t('platformAdmin.nodes.portsSummary', { used: n.usedPorts, free: n.availablePorts }) }}
                  </p>
                </template>
                <span v-else class="text-slate-500">-</span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right font-mono tabular-nums text-slate-200">
                {{ n.activeVpnCount }} <span class="text-slate-500">/</span> {{ n.activeTunnelCount }}
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right font-mono text-[11px] tabular-nums text-slate-400">
                {{ n.lastSeenAt ? formatDateTime(n.lastSeenAt) : t('platformAdmin.nodes.never') }}
              </td>
              <td class="px-4 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    type="button"
                    :disabled="togglingId === n.id"
                    class="inline-flex h-8 items-center gap-1.5 rounded-lg border px-3 text-[11px] font-medium transition disabled:opacity-50"
                    :class="
                      n.isActive
                        ? 'border-slate-700 bg-slate-800 text-slate-200 hover:bg-slate-700'
                        : 'border-sky-500/40 bg-sky-500/15 text-sky-200 hover:bg-sky-500/25'
                    "
                    @click="toggleActive(n)"
                  >
                    <Snowflake class="h-3.5 w-3.5" />
                    {{ n.isActive ? t('platformAdmin.nodes.freezeButton') : t('platformAdmin.nodes.unfreezeButton') }}
                  </button>
                  <button
                    type="button"
                    :disabled="!canRemove(n)"
                    :title="removeTooltip(n)"
                    class="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 disabled:cursor-not-allowed disabled:opacity-40"
                    @click="nodeToRemove = n"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="!loading && nodes.length === 0">
              <td colspan="8" class="px-4 py-8 text-center text-slate-500">{{ t('platformAdmin.nodes.empty') }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </div>

    <DeleteConfirmModal
      :open="Boolean(nodeToRemove)"
      :title="t('platformAdmin.nodes.removeModal.title')"
      :item-name="nodeToRemove?.name || ''"
      :description="t('platformAdmin.nodes.removeModal.description')"
      :confirm-label="t('platformAdmin.nodes.removeModal.confirmLabel')"
      @close="nodeToRemove = null"
      @confirm="confirmRemoveNode"
    />
  </div>
</template>
