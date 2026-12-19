<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { Calendar, Download, LineChart, PanelLeftClose, PanelLeftOpen, Pause, Play } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useAuthStore } from '../../../stores/auth'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { HistoryKeyInfo, HistoryQueryResponse } from '../../../types/webview'
import HistoryKeysSidebar from './HistoryKeysSidebar.vue'
import HistoryChartCard from './HistoryChartCard.vue'
import HistoryStatsTable from './HistoryStatsTable.vue'

const { t } = useI18n()
const route = useRoute()
const auth = useAuthStore()
const siteStore = useSiteStore()
const toast = useToastStore()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const isPortal = computed(() => site.value?.scopeType === 'PORTAL')
const canExport = computed(() => siteStore.canExportHistory(site.value))

const SERIES_COLORS = [
  '#38bdf8', '#34d399', '#fbbf24', '#f472b6', '#a78bfa',
  '#fb7185', '#2dd4bf', '#60a5fa', '#f97316', '#84cc16',
  '#22d3ee', '#c084fc', '#facc15', '#4ade80', '#e879f9',
  '#fb923c', '#818cf8', '#a3e635', '#fda4af', '#67e8f9',
]

type PresetKey = '15m' | '1h' | '6h' | '24h' | '7d' | '30d' | '90d' | 'custom'
const PRESET_MS: Partial<Record<PresetKey, number>> = {
  '15m': 15 * 60 * 1000,
  '1h': 60 * 60 * 1000,
  '6h': 6 * 60 * 60 * 1000,
  '24h': 24 * 60 * 60 * 1000,
  '7d': 7 * 24 * 60 * 60 * 1000,
  '30d': 30 * 24 * 60 * 60 * 1000,
  '90d': 90 * 24 * 60 * 60 * 1000,
}

const presets = computed<{ key: PresetKey; label: string; ms?: number }[]>(() => [
  { key: '15m', label: t('operator.history.presets.15m'), ms: PRESET_MS['15m'] },
  { key: '1h', label: t('operator.history.presets.1h'), ms: PRESET_MS['1h'] },
  { key: '6h', label: t('operator.history.presets.6h'), ms: PRESET_MS['6h'] },
  { key: '24h', label: t('operator.history.presets.24h'), ms: PRESET_MS['24h'] },
  { key: '7d', label: t('operator.history.presets.7d'), ms: PRESET_MS['7d'] },
  { key: '30d', label: t('operator.history.presets.30d'), ms: PRESET_MS['30d'] },
  { key: '90d', label: t('operator.history.presets.90d'), ms: PRESET_MS['90d'] },
  { key: 'custom', label: t('operator.history.presets.custom') },
])

const keys = ref<HistoryKeyInfo[]>([])
const selectedIds = ref<string[]>([])
const preset = ref<PresetKey>('1h')
const customFrom = ref('')
const customTo = ref('')

const loadingKeys = ref(false)
const loadingChart = ref(false)
const exporting = ref(false)
const result = ref<HistoryQueryResponse | null>(null)
const keysPanelOpen = ref(typeof window !== 'undefined' ? window.innerWidth >= 1024 : true)
const autoRefresh = ref(true)
const chartRef = ref<InstanceType<typeof HistoryChartCard> | null>(null)

let pollTimer: number | null = null
let backgroundQueryInflight = false

const autoRefreshIntervalMs = computed(() => {
  switch (preset.value) {
    case '15m':
    case '1h':
      return 5000
    case '6h':
    case '24h':
      return 10000
    case 'custom':
      return 0
    default:
      return 20000
  }
})

const isLivePolling = computed(
  () => autoRefresh.value && preset.value !== 'custom' && selectedIds.value.length > 0 && autoRefreshIntervalMs.value > 0,
)

function toLocalDatetimeInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function resolveRange(): { from: Date; to: Date } {
  if (preset.value === 'custom' && customFrom.value && customTo.value) {
    const f = new Date(customFrom.value)
    const tDate = new Date(customTo.value)
    if (!Number.isNaN(f.getTime()) && !Number.isNaN(tDate.getTime()) && tDate > f) {
      return { from: f, to: tDate }
    }
  }
  const ms = PRESET_MS[preset.value] ?? 60 * 60 * 1000
  const to = new Date()
  return { from: new Date(to.getTime() - ms), to }
}

function selectPreset(next: PresetKey) {
  preset.value = next
  if (next === 'custom') {
    const { from, to } = resolveRange()
    if (!customFrom.value) customFrom.value = toLocalDatetimeInput(from)
    if (!customTo.value) customTo.value = toLocalDatetimeInput(to)
    return
  }
  void queryHistory()
}

function toggleKey(mappingId: string) {
  if (selectedIds.value.includes(mappingId)) {
    selectedIds.value = selectedIds.value.filter((id) => id !== mappingId)
  } else {
    if (selectedIds.value.length >= 20) return
    selectedIds.value = [...selectedIds.value, mappingId]
  }
  void queryHistory()
}

function selectAllVisible(visibleIds: string[]) {
  const merged = new Set(selectedIds.value)
  for (const id of visibleIds) {
    if (merged.size >= 20) break
    merged.add(id)
  }
  selectedIds.value = Array.from(merged)
  void queryHistory()
}

function clearSelection() {
  selectedIds.value = []
  result.value = null
  void nextTick(() => chartRef.value?.renderChart())
}

function colorForMapping(mappingId: string): string {
  const idx = keys.value.findIndex((k) => k.registerMappingId === mappingId)
  return SERIES_COLORS[(idx >= 0 ? idx : 0) % SERIES_COLORS.length]
}

async function loadKeys() {
  if (!siteId.value) return
  loadingKeys.value = true
  try {
    const res = await apiRequest<{ keys: HistoryKeyInfo[] }>(`/api/v1/webview/sites/${siteId.value}/history/keys`)
    keys.value = res.keys || []
    const validSet = new Set(keys.value.map((k) => k.registerMappingId))
    selectedIds.value = selectedIds.value.filter((id) => validSet.has(id))
    if (selectedIds.value.length === 0 && keys.value.length > 0) {
      const initial = keys.value.filter((k) => k.isActive).slice(0, 3)
      selectedIds.value = (initial.length > 0 ? initial : keys.value.slice(0, 3)).map((k) => k.registerMappingId)
    }
    if (selectedIds.value.length > 0) {
      await queryHistory()
    } else {
      result.value = null
      await nextTick()
      chartRef.value?.renderChart()
    }
  } catch (err) {
    toast.error(err, t('operator.history.loadKeysError'))
  } finally {
    loadingKeys.value = false
  }
}

async function queryHistory(silent = false) {
  if (!siteId.value || selectedIds.value.length === 0) {
    result.value = null
    await nextTick()
    chartRef.value?.renderChart()
    return
  }
  if (silent && (backgroundQueryInflight || document.hidden)) return
  if (silent) {
    backgroundQueryInflight = true
  } else {
    loadingChart.value = true
  }
  try {
    const { from, to } = resolveRange()
    const params = new URLSearchParams({
      mappingIds: selectedIds.value.join(','),
      from: from.toISOString(),
      to: to.toISOString(),
    })
    const res = await apiRequest<HistoryQueryResponse>(
      `/api/v1/webview/sites/${siteId.value}/history?${params.toString()}`,
    )
    result.value = res
    await nextTick()
    chartRef.value?.renderChart(silent)
  } catch (err) {
    if (!silent) {
      toast.error(err, t('operator.history.queryError'))
    }
  } finally {
    if (silent) {
      backgroundQueryInflight = false
    } else {
      loadingChart.value = false
    }
  }
}

function restartAutoRefresh() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
  if (!isLivePolling.value) return
  pollTimer = window.setInterval(() => {
    void queryHistory(true)
  }, autoRefreshIntervalMs.value)
}

function onVisibilityChange() {
  if (!document.hidden && isLivePolling.value) {
    void queryHistory(true)
  }
}

async function exportCsv() {
  if (!siteId.value || selectedIds.value.length === 0) return
  exporting.value = true
  try {
    const { from, to } = resolveRange()
    const params = new URLSearchParams({
      mappingIds: selectedIds.value.join(','),
      from: from.toISOString(),
      to: to.toISOString(),
    })
    let token = auth.accessToken
    if (!token) {
      token = await auth.refresh()
    }
    const resp = await fetch(`/api/v1/webview/sites/${siteId.value}/history/export.csv?${params.toString()}`, {
      headers: token ? { Authorization: `Bearer ${token}` } : {},
      credentials: 'include',
    })
    if (!resp.ok) {
      throw new Error((await resp.text()) || t('operator.history.exportFailedStatus', { status: resp.status }))
    }
    const blob = await resp.blob()
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = `history-${siteId.value.slice(0, 8)}-${preset.value}.csv`
    document.body.appendChild(a)
    a.click()
    a.remove()
    URL.revokeObjectURL(url)
    toast.success(t('operator.history.exportSuccess'))
  } catch (err) {
    toast.error(err, t('operator.history.exportFailed'))
  } finally {
    exporting.value = false
  }
}

watch(keysPanelOpen, async () => {
  await nextTick()
  chartRef.value?.resize()
})

watch([isLivePolling, autoRefreshIntervalMs], restartAutoRefresh, { immediate: true })

onMounted(() => {
  document.addEventListener('visibilitychange', onVisibilityChange)
  void loadKeys()
  restartAutoRefresh()
})

watch(siteId, () => {
  selectedIds.value = []
  void loadKeys()
})

onUnmounted(() => {
  document.removeEventListener('visibilitychange', onVisibilityChange)
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
})
</script>

<template>
  <div class="w-full space-y-4 sm:space-y-5">
    <!-- Top Header & Actions -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="flex min-w-0 flex-wrap items-center gap-2.5">
        <h2 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('operator.history.title') }}</h2>
        <span
          v-if="result?.resolution"
          class="rounded-full border border-slate-700 bg-slate-800 px-2.5 py-0.5 font-mono text-[11px] text-slate-300"
        >
          {{ t('operator.history.resolution', { value: result.resolution }) }}
        </span>
      </div>

      <div v-if="keys.length > 0" class="flex flex-wrap items-center gap-2">
        <button
          v-if="preset !== 'custom' && selectedIds.length > 0"
          type="button"
          :aria-pressed="autoRefresh"
          class="inline-flex h-10 items-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition sm:h-9"
          :class="
            autoRefresh
              ? 'border-emerald-500/40 bg-emerald-500/15 text-emerald-200 hover:bg-emerald-500/25'
              : 'border-slate-700 bg-slate-900 text-slate-300 hover:bg-slate-800'
          "
          :title="autoRefresh ? t('operator.history.autoUpdateTooltip', { seconds: Math.round(autoRefreshIntervalMs / 1000) }) : t('operator.history.autoUpdatePausedTooltip')"
          @click="autoRefresh = !autoRefresh"
        >
          <Play v-if="autoRefresh" class="h-3 w-3 fill-current" aria-hidden="true" />
          <Pause v-else class="h-3 w-3" aria-hidden="true" />
          <span>{{ autoRefresh ? t('operator.history.live') : t('operator.history.paused') }}</span>
        </button>

        <button
          type="button"
          :aria-expanded="keysPanelOpen"
          class="hidden h-9 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 lg:inline-flex"
          @click="keysPanelOpen = !keysPanelOpen"
        >
          <PanelLeftClose v-if="keysPanelOpen" class="h-3.5 w-3.5" aria-hidden="true" />
          <PanelLeftOpen v-else class="h-3.5 w-3.5" aria-hidden="true" />
          {{ keysPanelOpen ? t('operator.history.hideKeys') : t('operator.history.showKeysCount', { count: selectedIds.length }) }}
        </button>
        <button
          v-if="canExport"
          type="button"
          :disabled="exporting || selectedIds.length === 0"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium leading-none text-slate-200 transition hover:border-sky-500/50 hover:bg-slate-800 hover:text-white disabled:opacity-40 sm:h-9"
          @click="exportCsv"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" />
          {{ exporting ? t('operator.history.exporting') : t('operator.history.exportCsv') }}
        </button>
      </div>
    </div>

    <!-- Loading Skeleton -->
    <div
      v-if="loadingKeys && keys.length === 0"
      aria-busy="true"
      :aria-label="t('operator.history.loadingAria')"
      class="space-y-4"
    >
      <div class="h-14 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      <div class="grid gap-4 lg:grid-cols-[276px_minmax(0,1fr)]">
        <div class="h-64 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 lg:h-[420px]" />
        <div class="h-[280px] animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 sm:h-[380px] lg:h-[420px]" />
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-else-if="!loadingKeys && keys.length === 0"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <LineChart class="h-9 w-9 text-slate-600" aria-hidden="true" />
      <p class="mt-3 text-sm font-medium text-slate-200">{{ t('operator.history.emptyTitle') }}</p>
      <p v-if="!isPortal" class="mt-1 max-w-md text-xs text-slate-400">
        {{ t('operator.history.emptyOperatorHint') }}
      </p>
      <p v-else class="mt-1 max-w-md text-xs text-slate-400">
        {{ t('operator.history.emptyPortalHint') }}
      </p>
    </div>

    <template v-else>
      <!-- Time Range Bar -->
      <div class="flex flex-col gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-3 sm:px-4 sm:py-3">
        <div class="relative min-w-0">
          <div class="no-scrollbar flex items-center gap-1.5 overflow-x-auto pr-5 sm:pr-0">
            <Calendar class="mr-1 h-4 w-4 shrink-0 text-slate-400" aria-hidden="true" />
            <button
              v-for="p in presets"
              :key="p.key"
              type="button"
              :aria-pressed="preset === p.key"
              class="inline-flex h-9 shrink-0 items-center rounded-lg border px-2.5 text-xs font-medium transition sm:h-8"
              :class="
                preset === p.key
                  ? 'border-sky-500/60 bg-sky-500/20 text-sky-200'
                  : 'border-slate-800 bg-slate-950/60 text-slate-400 hover:border-slate-700 hover:text-white'
              "
              @click="selectPreset(p.key)"
            >
              {{ p.label }}
            </button>
          </div>
          <div
            aria-hidden="true"
            class="pointer-events-none absolute inset-y-0 right-0 w-6 bg-gradient-to-l from-slate-900 to-transparent sm:hidden"
          />
        </div>

        <div v-if="preset === 'custom'" class="flex flex-col gap-2.5 border-t border-slate-800/80 pt-3 text-xs sm:flex-row sm:flex-wrap sm:items-center">
          <div class="flex flex-col gap-1 sm:flex-row sm:items-center sm:gap-2">
            <label for="history-custom-from" class="text-[11px] font-medium text-slate-400 sm:sr-only">
              {{ t('operator.history.rangeFromLabel') }}
            </label>
            <input
              id="history-custom-from"
              v-model="customFrom"
              type="datetime-local"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 text-xs text-white focus:border-sky-500 sm:h-8 sm:w-auto"
            />
          </div>
          <span class="hidden text-slate-500 sm:inline">{{ t('operator.history.rangeTo') }}</span>
          <div class="flex flex-col gap-1 sm:flex-row sm:items-center sm:gap-2">
            <label for="history-custom-to" class="text-[11px] font-medium text-slate-400 sm:sr-only">
              {{ t('operator.history.rangeToLabel') }}
            </label>
            <input
              id="history-custom-to"
              v-model="customTo"
              type="datetime-local"
              class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 px-2.5 text-xs text-white focus:border-sky-500 sm:h-8 sm:w-auto"
            />
          </div>
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg bg-sky-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-sky-400 sm:h-8"
            @click="queryHistory(false)"
          >
            {{ t('operator.history.applyRange') }}
          </button>
        </div>
      </div>

      <!-- Main History Workspace -->
      <div class="grid gap-4 sm:gap-5" :class="keysPanelOpen ? 'lg:grid-cols-[276px_minmax(0,1fr)]' : 'lg:grid-cols-1'">
        <HistoryKeysSidebar
          v-model:open="keysPanelOpen"
          :keys="keys"
          :selected-ids="selectedIds"
          :color-for-mapping="colorForMapping"
          @toggle="toggleKey"
          @select-all="selectAllVisible"
          @clear="clearSelection"
        />

        <!-- Right Chart + Summary Table -->
        <div class="min-w-0 space-y-4 sm:space-y-5">
          <HistoryChartCard
            ref="chartRef"
            :result="result"
            :selected-count="selectedIds.length"
            :loading="loadingChart"
            :color-for-mapping="colorForMapping"
          />

          <HistoryStatsTable :result="result" :color-for-mapping="colorForMapping" />
        </div>
      </div>
    </template>
  </div>
</template>
