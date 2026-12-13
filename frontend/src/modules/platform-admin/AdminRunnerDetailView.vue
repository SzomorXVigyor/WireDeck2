<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import { useI18n } from 'vue-i18n'
import {
  AlertTriangle,
  ArrowDownLeft,
  ArrowLeft,
  ArrowUpRight,
  RefreshCw,
  RotateCw,
  Server,
  ShieldCheck,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { RunnerDetailResponse, RunnerRecord, Site } from '../../types/iam'
import {
  formatByteRate,
  formatBytes,
  formatDateTime,
  formatDurationSeconds,
  formatHandshakeState,
  shortKey,
} from '../../utils/format'
import StatusBadge from '../../components/StatusBadge.vue'
import ConfirmActionModal from '../../components/ConfirmActionModal.vue'

const route = useRoute()
const toast = useToastStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const runner = ref<RunnerRecord | null>(null)
const site = ref<Site | null>(null)
const loading = ref(true)
const refreshing = ref(false)
const restarting = ref(false)
const showRestartConfirm = ref(false)
const loadError = ref<string | null>(null)

let pollTimer: number | null = null

async function loadRunner(silent = false) {
  if (!siteId.value) return
  if (silent) {
    refreshing.value = true
  } else {
    loading.value = true
  }
  try {
    const res = await apiRequest<RunnerDetailResponse>(`/api/v1/iam/admin/runners/${siteId.value}`)
    runner.value = res.runner
    site.value = res.site ?? null
    loadError.value = null
  } catch (err) {
    const msg = err instanceof Error ? err.message : t('platformAdmin.runnerDetail.loadErrorFallback')
    loadError.value = msg
    if (!silent) {
      toast.error(err, t('platformAdmin.runnerDetail.loadErrorFallback'))
    }
  } finally {
    loading.value = false
    refreshing.value = false
  }
}

function startPolling() {
  stopPolling()
  pollTimer = window.setInterval(() => {
    if (!document.hidden && !refreshing.value) {
      void loadRunner(true)
    }
  }, 5000)
}

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

async function restartRunner() {
  if (!siteId.value || restarting.value) return
  restarting.value = true
  try {
    await apiRequest(`/api/v1/iam/admin/runners/${siteId.value}/restart`, { method: 'POST' })
    showRestartConfirm.value = false
    toast.success(t('platformAdmin.runners.toasts.restartTriggered'))
    await loadRunner(true)
  } catch (err) {
    toast.error(err, t('platformAdmin.runners.toasts.restartFailed'))
  } finally {
    restarting.value = false
  }
}

const stats = computed(() => runner.value?.stats ?? null)

const streamUtilizationPct = computed(() => {
  if (!stats.value || stats.value.maxStreams <= 0) return 0
  return Math.min(100, Math.round((stats.value.activeStreams / stats.value.maxStreams) * 100))
})

const streamBarClass = computed(() => {
  if (streamUtilizationPct.value >= 85) return 'bg-rose-400'
  if (streamUtilizationPct.value >= 60) return 'bg-amber-400'
  return 'bg-sky-400'
})

const totalErrors = computed(() => {
  if (!stats.value) return 0
  return stats.value.dialErrorsTotal + stats.value.streamsRejectedTotal
})

watch(siteId, () => {
  void loadRunner(false)
})

onMounted(() => {
  void loadRunner(false)
  startPolling()
})

onUnmounted(stopPolling)
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Top navigation & action bar -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
      <div class="min-w-0 space-y-1.5">
        <div class="flex flex-wrap items-center gap-2 text-xs text-slate-400">
          <RouterLink
            to="/admin/runners"
            class="inline-flex items-center gap-1 text-slate-400 transition hover:text-white"
          >
            <ArrowLeft class="h-3.5 w-3.5" />
            {{ t('platformAdmin.runners.title') }}
          </RouterLink>
          <span class="text-slate-600">/</span>
          <span class="truncate font-mono text-slate-300">{{ site?.slug || siteId }}</span>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
            {{
              site?.name
                ? t('platformAdmin.runnerDetail.namedTitle', { siteName: site.name })
                : t('platformAdmin.runnerDetail.fallbackTitle')
            }}
          </h1>
          <StatusBadge v-if="runner" :status="runner.status" size="sm" />
          <span
            v-if="runner"
            class="hidden rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] uppercase text-slate-300 md:inline-flex"
          >
            {{ runner.desiredState }} / {{ runner.observedState || t('platformAdmin.runners.unknownState') }}
          </span>
          <span
            v-if="runner?.nodeName"
            class="rounded border border-slate-700 bg-slate-800 px-2 py-0.5 font-mono text-[10px] text-slate-300"
          >
            {{ runner.nodeName }}<span class="hidden md:inline">{{ runner.nodeLabel ? ` (${runner.nodeLabel})` : '' }}</span>
          </span>
        </div>

        <p v-if="runner" class="hidden truncate font-mono text-xs text-slate-400 md:block">
          {{ runner.containerName }}
          <span v-if="stats?.interface" class="text-slate-500">({{ stats.interface }})</span>
        </p>
      </div>

      <div class="grid grid-cols-2 gap-2 sm:flex sm:flex-wrap sm:items-center">
        <RouterLink
          :to="`/admin/sites/${siteId}`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
        >
          <Server class="h-3.5 w-3.5 text-indigo-400" aria-hidden="true" />
          {{ t('platformAdmin.runnerDetail.siteMetricsButton') }}
        </RouterLink>
        <button
          type="button"
          class="hidden h-9 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 md:inline-flex"
          :disabled="refreshing"
          @click="loadRunner(true)"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': refreshing }" aria-hidden="true" />
          {{ t('common.actions.refresh') }}
        </button>
        <button
          type="button"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 disabled:opacity-50 sm:h-9"
          :disabled="restarting || !runner"
          @click="showRestartConfirm = true"
        >
          <RotateCw class="h-3.5 w-3.5" :class="{ 'animate-spin': restarting }" aria-hidden="true" />
          {{ t('platformAdmin.runnerDetail.restartRunnerButton') }}
        </button>
      </div>
    </div>

    <!-- Loading skeleton -->
    <div v-if="loading && !runner" aria-busy="true" class="space-y-4">
      <div class="h-28 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
    </div>

    <!-- Fatal load error -->
    <div
      v-else-if="loadError && !runner"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-start gap-2.5">
        <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
        <div>
          <p class="font-semibold text-rose-100">{{ t('platformAdmin.runnerDetail.loadErrorTitle') }}</p>
          <p class="mt-0.5 text-rose-300">{{ loadError }}</p>
        </div>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadRunner(false)"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <template v-else-if="runner">
      <!-- Runner error alert -->
      <div
        v-if="runner.lastError"
        role="alert"
        class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs sm:flex-row sm:items-center"
      >
        <div class="flex items-start gap-2.5">
          <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
          <div class="min-w-0">
            <p class="font-semibold text-rose-200">{{ t('platformAdmin.runnerDetail.lastErrorTitle') }}</p>
            <p class="mt-0.5 break-words font-mono text-[11px] text-rose-300">{{ runner.lastError }}</p>
          </div>
        </div>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
          :disabled="restarting"
          @click="showRestartConfirm = true"
        >
          <RotateCw class="h-3.5 w-3.5" :class="{ 'animate-spin': restarting }" aria-hidden="true" />
          {{ t('platformAdmin.runnerDetail.restartRunnerButton') }}
        </button>
      </div>

      <!-- Unified Live Tunnel Telemetry Strip (2-col mobile, 3-col tablet/laptop, 6-col xl+) -->
      <section class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
        <div class="grid grid-cols-2 divide-slate-800/80 sm:grid-cols-3 xl:grid-cols-6 xl:divide-x">
          <!-- RX Throughput -->
          <div class="p-3.5 sm:p-4">
            <div class="flex items-center gap-1.5 text-[11px] text-slate-400">
              <ArrowDownLeft class="h-3.5 w-3.5 shrink-0 text-emerald-400" aria-hidden="true" />
              <span class="truncate">{{ t('platformAdmin.runnerDetail.inboundRx') }}</span>
            </div>
            <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
              {{ stats ? formatByteRate(stats.rxBytesPerSec) : '-' }}
            </p>
            <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
              {{ t('platformAdmin.runnerDetail.totalPrefix', { value: stats ? formatBytes(stats.rxBytes) : '-' }) }}
            </p>
          </div>

          <!-- TX Throughput -->
          <div class="border-l border-slate-800/80 p-3.5 sm:p-4 xl:border-l-0">
            <div class="flex items-center gap-1.5 text-[11px] text-slate-400">
              <ArrowUpRight class="h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
              <span class="truncate">{{ t('platformAdmin.runnerDetail.outboundTx') }}</span>
            </div>
            <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
              {{ stats ? formatByteRate(stats.txBytesPerSec) : '-' }}
            </p>
            <p class="mt-0.5 truncate font-mono text-[11px] tabular-nums text-slate-500">
              {{ t('platformAdmin.runnerDetail.totalPrefix', { value: stats ? formatBytes(stats.txBytes) : '-' }) }}
            </p>
          </div>

          <!-- Active Streams -->
          <div class="border-t border-slate-800/80 p-3.5 sm:border-l sm:border-t-0 sm:p-4 xl:border-l-0">
            <div class="flex items-center justify-between gap-1 text-[11px] text-slate-400">
              <span class="truncate">{{ t('platformAdmin.runnerDetail.activeStreams') }}</span>
              <span v-if="stats" class="shrink-0 font-mono tabular-nums text-slate-500">{{ streamUtilizationPct }}%</span>
            </div>
            <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
              <template v-if="stats">
                {{ stats.activeStreams }}
                <span class="text-xs font-normal text-slate-500">/ {{ stats.maxStreams }}</span>
              </template>
              <template v-else>-</template>
            </p>
            <div
              role="progressbar"
              :aria-valuenow="streamUtilizationPct"
              aria-valuemin="0"
              aria-valuemax="100"
              :aria-label="t('platformAdmin.runnerDetail.activeStreams')"
              class="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-slate-800"
            >
              <div
                class="h-full rounded-full transition-[width] duration-200"
                :class="streamBarClass"
                :style="{ width: `${streamUtilizationPct}%` }"
              />
            </div>
          </div>

          <!-- Relay Uptime -->
          <div class="border-l border-t border-slate-800/80 p-3.5 sm:border-l-0 sm:p-4 xl:border-t-0">
            <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.runnerDetail.relayUptime') }}</p>
            <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
              {{ stats ? formatDurationSeconds(stats.uptimeSeconds) : '-' }}
            </p>
            <p class="mt-0.5 truncate font-mono text-[11px] text-slate-500">
              {{ runner.configured ? t('platformAdmin.runnerDetail.grpcConfigured') : t('platformAdmin.runnerDetail.grpcAwaiting') }}
            </p>
          </div>

          <!-- Handshake Age -->
          <div class="border-t border-slate-800/80 p-3.5 sm:border-l sm:p-4 xl:border-l-0 xl:border-t-0">
            <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.runnerDetail.handshakeAge') }}</p>
            <p class="mt-1.5 font-mono text-base font-semibold tabular-nums text-white sm:text-lg">
              {{ runner.handshakeAgeSeconds !== undefined ? formatDurationSeconds(runner.handshakeAgeSeconds) : '-' }}
            </p>
            <p class="mt-0.5 truncate font-mono text-[11px] text-slate-500" :title="runner.handshakeState">
              {{ formatHandshakeState(runner.handshakeState) }}
            </p>
          </div>

          <!-- Dial Errors & Rejected Streams -->
          <div class="border-l border-t border-slate-800/80 p-3.5 sm:p-4 xl:border-l-0 xl:border-t-0">
            <p class="truncate text-[11px] text-slate-400">{{ t('platformAdmin.runnerDetail.errorsRejected') }}</p>
            <p
              class="mt-1.5 font-mono text-base font-semibold tabular-nums sm:text-lg"
              :class="totalErrors > 0 ? 'text-amber-300' : 'text-white'"
            >
              <template v-if="stats">
                {{ stats.dialErrorsTotal }}
                <span class="text-xs font-normal text-slate-500">/ {{ stats.streamsRejectedTotal }}</span>
              </template>
              <template v-else>-</template>
            </p>
            <p class="mt-0.5 truncate font-mono text-[11px] text-slate-500">
              {{ stats ? t('platformAdmin.runnerDetail.sinceRelayStart') : t('platformAdmin.runnerDetail.statsUnavailable') }}
            </p>
          </div>
        </div>
      </section>

      <!-- Container Runtime & WireGuard Metadata -->
      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5">
        <h2 class="mb-4 flex items-center gap-2 text-sm font-semibold text-white">
          <ShieldCheck class="h-4 w-4 text-indigo-400" aria-hidden="true" />
          {{ t('platformAdmin.runnerDetail.configSectionTitle') }}
        </h2>
        <dl class="grid gap-x-6 gap-y-4 text-xs sm:grid-cols-2 xl:grid-cols-4">
          <div class="min-w-0">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.containerName') }}</dt>
            <dd class="mt-1 break-all font-mono text-slate-200">{{ runner.containerName }}</dd>
          </div>
          <div class="hidden min-w-0 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.containerId') }}</dt>
            <dd class="mt-1 truncate font-mono text-slate-200" :title="runner.containerId">
              {{ runner.containerId ? shortKey(runner.containerId, 12, 0) : '-' }}
            </dd>
          </div>
          <div class="hidden min-w-0 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.wireRelayImage') }}</dt>
            <dd class="mt-1 break-all font-mono text-slate-200">{{ runner.image }}</dd>
          </div>
          <div class="hidden min-w-0 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.configFingerprint') }}</dt>
            <dd class="mt-1 truncate font-mono text-slate-200" :title="runner.confFingerprint">
              {{ shortKey(runner.confFingerprint, 16, 8) }}
            </dd>
          </div>
          <div class="min-w-0">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.lastHandshake') }}</dt>
            <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(runner.lastHandshakeAt) }}</dd>
          </div>
          <div class="hidden min-w-0 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.lastHealthCheck') }}</dt>
            <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(runner.lastCheckedAt) }}</dd>
          </div>
          <div class="hidden min-w-0 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.lastReconciled') }}</dt>
            <dd class="mt-1 font-mono tabular-nums text-slate-200">{{ formatDateTime(runner.lastReconciledAt) }}</dd>
          </div>
          <div v-if="site?.wireguard" class="min-w-0">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.remoteEndpoint') }}</dt>
            <dd class="mt-1 break-all font-mono text-slate-200">
              {{ site.wireguard.endpointHost }}:{{ site.wireguard.endpointPort }}
            </dd>
          </div>
          <div v-if="site?.wireguard" class="min-w-0 sm:col-span-2">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.allowedLanSubnets') }}</dt>
            <dd class="mt-1 break-words font-mono text-slate-200">{{ site.wireguard.lanSubnets.join(', ') }}</dd>
          </div>
          <div v-if="site?.wireguard" class="hidden min-w-0 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.mtuKeepalive') }}</dt>
            <dd class="mt-1 font-mono tabular-nums text-slate-200">
              {{ site.wireguard.mtu || 1420 }} / {{ site.wireguard.persistentKeepalive }}s
            </dd>
          </div>
          <div v-if="site?.wireguard" class="hidden min-w-0 md:block">
            <dt class="text-slate-500">{{ t('platformAdmin.runnerDetail.platformClientKey') }}</dt>
            <dd class="mt-1 truncate font-mono text-slate-200" :title="site.wireguard.clientPublicKey">
              {{ shortKey(site.wireguard.clientPublicKey, 14, 6) }}
            </dd>
          </div>
        </dl>
      </section>
    </template>

    <ConfirmActionModal
      :open="showRestartConfirm"
      :title="t('platformAdmin.runners.restartModal.title')"
      :item-name="runner?.containerName || site?.name"
      :description="t('platformAdmin.runners.restartModal.description')"
      :confirm-label="t('platformAdmin.runners.restartModal.confirmLabel')"
      tone="warning"
      :busy="restarting"
      @close="showRestartConfirm = false"
      @confirm="restartRunner"
    />
  </div>
</template>
