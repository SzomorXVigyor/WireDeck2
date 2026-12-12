<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { AlertTriangle, RefreshCw } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import { useLocaleStore } from '../../stores/locale'
import { useSiteStore } from '../../stores/sites'
import type { PortalSummary, SiteVpnDetails } from '../../types/iam'
import type { SiteStorageMetrics } from '../../types/webview'
import { formatBytes } from '../../utils/format'

const { t } = useI18n()
const route = useRoute()
const toast = useToastStore()
const localeStore = useLocaleStore()
const siteStore = useSiteStore()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))

const storageMetrics = ref<SiteStorageMetrics | null>(null)
const vpnDetails = ref<SiteVpnDetails | null>(null)
const portals = ref<PortalSummary[]>([])

const loading = ref(true)
const refreshing = ref(false)
const loadError = ref<string | null>(null)
let loadSeq = 0

const storageScaleBytes = computed(() => {
  const m = storageMetrics.value
  if (!m) return 1
  if (m.maxStorageBytes && m.maxStorageBytes > 0) return m.maxStorageBytes
  return Math.max(m.usedBytes, m.allocatedBytes, 1)
})

const usedBarWidth = computed(() => {
  const m = storageMetrics.value
  if (!m || storageScaleBytes.value <= 0) return 0
  return Math.min(100, Math.max(0, (m.usedBytes / storageScaleBytes.value) * 100))
})

const allocatedBarWidth = computed(() => {
  const m = storageMetrics.value
  if (!m || storageScaleBytes.value <= 0) return 0
  return Math.min(100, Math.max(0, (m.allocatedBytes / storageScaleBytes.value) * 100))
})

const usedExceeded = computed(() => {
  const maxB = storageMetrics.value?.maxStorageBytes
  return Boolean(maxB && maxB > 0 && (storageMetrics.value?.usedBytes || 0) >= maxB)
})

const allocatedExceeded = computed(() => {
  const maxB = storageMetrics.value?.maxStorageBytes
  return Boolean(maxB && maxB > 0 && (storageMetrics.value?.allocatedBytes || 0) > maxB)
})

const siteRouterCount = computed(
  () => (vpnDetails.value?.peers || []).filter((p) => !p.isSystem && p.peerType === 'SITE' && !p.parentPeerId).length,
)
const mgmtRouterCount = computed(
  () => (vpnDetails.value?.peers || []).filter((p) => !p.isSystem && p.peerType === 'MANAGEMENT' && !p.parentPeerId).length,
)
const vpnUserCount = computed(
  () => (vpnDetails.value?.peers || []).filter((p) => !p.isSystem && p.peerType === 'USER').length,
)

const effectiveMaxSiteRouters = computed(() =>
  site.value?.limits?.maxRouters !== undefined ? Math.min(500, site.value.limits.maxRouters) : 500,
)
const effectiveMaxMgmtRouters = computed(() =>
  site.value?.limits?.maxRouters !== undefined ? Math.min(250, site.value.limits.maxRouters) : 250,
)
const effectiveMaxVpnUsers = computed(() =>
  site.value?.limits?.maxVpnUsers !== undefined ? Math.min(200, site.value.limits.maxVpnUsers) : 200,
)

interface CapacityRow {
  key: string
  label: string
  valueLabel: string
  pct: number | null
}

function pctOf(used: number, max: number | null): number | null {
  if (max === null) return null
  if (max <= 0) return used > 0 ? 100 : 0
  return Math.min(100, Math.max(0, (used / max) * 100))
}

function barColorClass(pct: number | null): string {
  if (pct === null) return 'bg-sky-400'
  if (pct >= 100) return 'bg-rose-500'
  if (pct >= 80) return 'bg-amber-400'
  return 'bg-sky-400'
}

const capacityRows = computed<CapacityRow[]>(() => {
  const rows: CapacityRow[] = []
  const m = storageMetrics.value
  const s = site.value

  if (s?.webviewEnabled && m) {
    rows.push({
      key: 'registers',
      label: t('siteAdmin.metrics.resources.registers'),
      valueLabel: t('siteAdmin.metrics.resources.ratio', { used: m.totalRegisters, max: m.effectiveMaxRegisters }),
      pct: pctOf(m.totalRegisters, m.effectiveMaxRegisters),
    })
    rows.push({
      key: 'devices',
      label: t('siteAdmin.metrics.resources.devices'),
      valueLabel: t('siteAdmin.metrics.resources.ratio', { used: m.totalDevices, max: m.maxDevices }),
      pct: pctOf(m.totalDevices, m.maxDevices),
    })
  }

  if (s?.vpnMode === 'MANAGED') {
    rows.push({
      key: 'siteRouters',
      label: t('siteAdmin.metrics.resources.siteRouters'),
      valueLabel: t('siteAdmin.metrics.resources.ratio', {
        used: siteRouterCount.value,
        max: effectiveMaxSiteRouters.value,
      }),
      pct: pctOf(siteRouterCount.value, effectiveMaxSiteRouters.value),
    })
    rows.push({
      key: 'mgmtRouters',
      label: t('siteAdmin.metrics.resources.mgmtRouters'),
      valueLabel: t('siteAdmin.metrics.resources.ratio', {
        used: mgmtRouterCount.value,
        max: effectiveMaxMgmtRouters.value,
      }),
      pct: pctOf(mgmtRouterCount.value, effectiveMaxMgmtRouters.value),
    })
    rows.push({
      key: 'vpnUsers',
      label: t('siteAdmin.metrics.resources.vpnUsers'),
      valueLabel: t('siteAdmin.metrics.resources.ratio', {
        used: vpnUserCount.value,
        max: effectiveMaxVpnUsers.value,
      }),
      pct: pctOf(vpnUserCount.value, effectiveMaxVpnUsers.value),
    })
  }

  const maxSub = s?.limits?.maxSubSites
  rows.push({
    key: 'subSites',
    label: t('siteAdmin.metrics.resources.subSites'),
    valueLabel:
      maxSub === 0
        ? t('siteAdmin.metrics.resources.subSitesDisabled')
        : maxSub !== undefined
          ? t('siteAdmin.metrics.resources.ratio', { used: portals.value.length, max: maxSub })
          : `${portals.value.length} (${t('siteAdmin.metrics.resources.unlimited')})`,
    pct: maxSub !== undefined ? pctOf(portals.value.length, maxSub) : null,
  })

  return rows
})

function formatPollInterval(sec: number): string {
  switch (sec) {
    case 5:
      return t('siteAdmin.webviewManage.options.poll5s')
    case 10:
      return t('siteAdmin.webviewManage.options.poll10s')
    case 15:
      return t('siteAdmin.webviewManage.options.poll15s')
    case 30:
      return t('siteAdmin.webviewManage.options.poll30s')
    case 60:
      return t('siteAdmin.webviewManage.options.poll1m')
    case 300:
      return t('siteAdmin.webviewManage.options.poll5m')
    case 900:
      return t('siteAdmin.webviewManage.options.poll15m')
    case 3600:
      return t('siteAdmin.webviewManage.options.poll1h')
    default:
      return t('siteAdmin.webviewManage.options.pollSecFallback', { sec })
  }
}

function formatRetention(days: number): string {
  switch (days) {
    case 1:
      return t('siteAdmin.webviewManage.options.retention1d')
    case 7:
      return t('siteAdmin.webviewManage.options.retention7d')
    case 30:
      return t('siteAdmin.webviewManage.options.retention30d')
    case 90:
      return t('siteAdmin.webviewManage.options.retention90d')
    case 365:
      return t('siteAdmin.webviewManage.options.retention365d')
    default:
      return t('siteAdmin.webviewManage.options.retentionDaysFallback', { days })
  }
}

function formatNumber(n: number): string {
  return n.toLocaleString(localeStore.intlLocale)
}

async function loadMetrics(silent = false) {
  const targetSiteId = siteId.value
  if (!targetSiteId) return
  const seq = ++loadSeq
  const isStale = () => seq !== loadSeq || targetSiteId !== siteId.value

  if (silent) {
    refreshing.value = true
  } else {
    loading.value = true
  }
  loadError.value = null

  if (!site.value || site.value.id !== targetSiteId) {
    await siteStore.fetchSingleSite(targetSiteId)
    if (isStale()) return
  }

  const s = siteStore.byId(targetSiteId)
  const tasks: Promise<void>[] = []
  let firstErr: unknown = null

  if (s?.webviewEnabled) {
    tasks.push(
      apiRequest<SiteStorageMetrics>(`/api/v1/webview/sites/${targetSiteId}/operator/storage-metrics`)
        .then((res) => {
          if (!isStale()) storageMetrics.value = res
        })
        .catch((err) => {
          if (!isStale()) firstErr = firstErr ?? err
        }),
    )
  } else {
    storageMetrics.value = null
  }

  if (s?.vpnMode === 'MANAGED') {
    tasks.push(
      apiRequest<SiteVpnDetails>(`/api/v1/iam/sites/${targetSiteId}/operator/vpn/peers`)
        .then((res) => {
          if (!isStale()) vpnDetails.value = res
        })
        .catch(() => {
          if (!isStale()) vpnDetails.value = null
        }),
    )
  } else {
    vpnDetails.value = null
  }

  tasks.push(
    apiRequest<{ portals: PortalSummary[] }>(`/api/v1/iam/sites/${targetSiteId}/operator/portals`)
      .then((res) => {
        if (!isStale()) portals.value = res.portals || []
      })
      .catch(() => {
        if (!isStale()) portals.value = []
      }),
  )

  await Promise.all(tasks)
  if (isStale()) return

  if (firstErr && !storageMetrics.value && s?.webviewEnabled) {
    loadError.value = firstErr instanceof Error ? firstErr.message : t('siteAdmin.metrics.loadFailed')
    if (silent) {
      toast.error(firstErr, t('siteAdmin.metrics.loadFailed'))
    }
  }

  loading.value = false
  refreshing.value = false
}

onMounted(() => {
  void loadMetrics(false)
})

watch(siteId, () => {
  storageMetrics.value = null
  vpnDetails.value = null
  portals.value = []
  void loadMetrics(false)
})
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.metrics.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('siteAdmin.metrics.subtitle') }}</p>
      </div>
      <button
        type="button"
        :disabled="loading || refreshing"
        class="hidden h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 disabled:opacity-50 sm:inline-flex"
        @click="loadMetrics(true)"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': refreshing }" aria-hidden="true" />
        {{ t('siteAdmin.metrics.refresh') }}
      </button>
    </div>

    <div
      v-if="loading && !storageMetrics && capacityRows.length === 0"
      aria-busy="true"
      class="space-y-4"
    >
      <div class="h-36 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="grid gap-3.5 sm:grid-cols-2">
        <div v-for="idx in 4" :key="idx" class="h-20 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      </div>
    </div>

    <div
      v-else-if="loadError && !storageMetrics && capacityRows.length === 0"
      role="alert"
      class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-sm text-rose-200 sm:flex-row sm:items-center sm:p-5"
    >
      <div>
        <p class="font-semibold">{{ t('siteAdmin.metrics.loadErrorTitle') }}</p>
        <p class="mt-1 text-xs text-rose-200/80">{{ loadError }}</p>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
        @click="loadMetrics(false)"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <template v-else>
      <!-- History Storage Wide Slide Chart -->
      <section
        v-if="site?.webviewEnabled && storageMetrics"
        class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 space-y-3.5"
      >
        <div
          v-if="!storageMetrics.historyAvailable"
          role="status"
          class="flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200"
        >
          <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-300" aria-hidden="true" />
          <span>{{ t('siteAdmin.metrics.historyUnavailable') }}</span>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.metrics.storage.title') }}</h2>
          <div class="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs text-slate-400">
            <span class="inline-flex items-baseline gap-1.5 leading-none">
              <span
                class="inline-block h-2 w-2 shrink-0 self-center rounded-full"
                :class="usedExceeded ? 'bg-rose-500' : 'bg-sky-400'"
              />
              <span class="text-xs leading-none">{{ t('siteAdmin.metrics.storage.usedLabel') }}:</span>
              <strong class="font-mono text-xs font-semibold leading-none tabular-nums text-slate-100">
                {{ formatBytes(storageMetrics.usedBytes) }}
              </strong>
            </span>
            <span class="inline-flex items-baseline gap-1.5 leading-none">
              <span
                class="inline-block h-2 w-2 shrink-0 self-center rounded-full"
                :class="allocatedExceeded ? 'bg-amber-400' : 'bg-indigo-400'"
              />
              <span class="text-xs leading-none">{{ t('siteAdmin.metrics.storage.allocatedLabel') }}:</span>
              <strong
                class="font-mono text-xs font-semibold leading-none tabular-nums"
                :class="allocatedExceeded ? 'text-amber-200' : 'text-slate-100'"
              >
                {{ formatBytes(storageMetrics.allocatedBytes) }}
              </strong>
            </span>
            <span class="inline-flex items-baseline gap-1.5 leading-none">
              <span class="text-xs leading-none">{{ t('siteAdmin.metrics.storage.maxLabel') }}:</span>
              <strong class="font-mono text-xs font-semibold leading-none tabular-nums text-slate-100">
                {{
                  storageMetrics.maxStorageBytes !== undefined
                    ? formatBytes(storageMetrics.maxStorageBytes)
                    : t('siteAdmin.metrics.storage.unlimited')
                }}
              </strong>
            </span>
          </div>
        </div>

        <!-- Wider layered horizontal slide chart -->
        <div
          role="progressbar"
          :aria-label="t('siteAdmin.metrics.storage.title')"
          :aria-valuenow="Math.round(usedBarWidth)"
          aria-valuemin="0"
          aria-valuemax="100"
          class="relative h-5 w-full overflow-hidden rounded-full bg-slate-950 ring-1 ring-slate-800"
        >
          <div
            class="absolute inset-y-0 left-0 rounded-full transition-all duration-300"
            :class="allocatedExceeded ? 'bg-amber-500/45' : 'bg-indigo-500/45'"
            :style="{ width: `${allocatedBarWidth}%` }"
          />
          <div
            class="absolute inset-y-0 left-0 rounded-full transition-all duration-300"
            :class="usedExceeded ? 'bg-rose-500' : 'bg-sky-400'"
            :style="{ width: `${usedBarWidth}%` }"
          />
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-slate-400">
          <span class="font-mono tabular-nums">
            {{
              t('siteAdmin.metrics.storage.breakdown', {
                raw: formatBytes(storageMetrics.usedRawBytes),
                agg1m: formatBytes(storageMetrics.usedAgg1mBytes),
                agg1h: formatBytes(storageMetrics.usedAgg1hBytes),
                samples: formatNumber(storageMetrics.rawSamples),
              })
            }}
          </span>
          <span class="font-mono tabular-nums text-slate-400">
            {{
              t('siteAdmin.metrics.storage.policySummary', {
                poll: formatPollInterval(storageMetrics.minHistoryPollSeconds ?? 1),
                retention: formatRetention(storageMetrics.maxHistoryRetentionDays ?? 365),
              })
            }}
          </span>
        </div>

        <div
          v-if="usedExceeded"
          role="alert"
          class="flex items-start gap-2 rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-xs text-rose-200"
        >
          <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-300" aria-hidden="true" />
          <span>{{ t('siteAdmin.metrics.storage.warningUsedExceeded') }}</span>
        </div>
        <div
          v-else-if="allocatedExceeded && storageMetrics.maxStorageBytes !== undefined"
          role="status"
          class="flex items-start gap-2 rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-200"
        >
          <AlertTriangle class="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-300" aria-hidden="true" />
          <span>
            {{
              t('siteAdmin.metrics.storage.warningAllocatedExceeded', {
                allocated: formatBytes(storageMetrics.allocatedBytes),
                max: formatBytes(storageMetrics.maxStorageBytes),
              })
            }}
          </span>
        </div>
      </section>

      <!-- Site Resource & Capacity Metrics -->
      <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 space-y-4">
        <div>
          <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.metrics.resources.title') }}</h2>
          <p class="mt-0.5 text-xs text-slate-400">{{ t('siteAdmin.metrics.resources.subtitle') }}</p>
        </div>

        <div class="grid gap-3.5 sm:grid-cols-2">
          <div
            v-for="row in capacityRows"
            :key="row.key"
            class="rounded-lg border border-slate-800/80 bg-slate-950/50 p-3.5 space-y-2"
          >
            <div class="flex items-baseline justify-between gap-2">
              <span class="text-xs font-medium text-slate-200">{{ row.label }}</span>
              <span class="font-mono text-xs font-semibold tabular-nums text-white">{{ row.valueLabel }}</span>
            </div>
            <div
              v-if="row.pct !== null"
              role="progressbar"
              :aria-label="row.label"
              :aria-valuenow="Math.round(row.pct)"
              aria-valuemin="0"
              aria-valuemax="100"
              class="h-2 w-full overflow-hidden rounded-full bg-slate-900 ring-1 ring-slate-800"
            >
              <div
                class="h-full rounded-full transition-all duration-300"
                :class="barColorClass(row.pct)"
                :style="{ width: `${row.pct}%` }"
              />
            </div>
          </div>
        </div>
      </section>
    </template>
  </div>
</template>
