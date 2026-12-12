<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import * as echarts from 'echarts'
import { Calendar, ChevronDown, Download, LineChart, PanelLeftClose, PanelLeftOpen, Pause, Play, Search, X } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useAuthStore } from '../../stores/auth'
import { useLocaleStore } from '../../stores/locale'
import { useSiteStore } from '../../stores/sites'
import { useThemeStore } from '../../stores/theme'
import { useToastStore } from '../../stores/toast'
import type { HistoryKeyInfo, HistoryQueryResponse, HistorySeries } from '../../types/webview'
import { clampPrecision, decodePrecision, formatPrecisionValue } from '../../utils/precision'
import TablePagination from '../../components/TablePagination.vue'
import { usePagination } from '../../composables/usePagination'

const { t } = useI18n()
const route = useRoute()
const auth = useAuthStore()
const localeStore = useLocaleStore()
const siteStore = useSiteStore()
const theme = useThemeStore()
const toast = useToastStore()
const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const isPortal = computed(() => site.value?.scopeType === 'PORTAL')
const hideInternalMeta = computed(() => isPortal.value && !siteStore.canOperateSite(siteId.value))
const canExport = computed(() => siteStore.canExportHistory(site.value))

const SERIES_COLORS = [
  '#38bdf8', // sky
  '#34d399', // emerald
  '#fbbf24', // amber
  '#f472b6', // pink
  '#a78bfa', // violet
  '#fb7185', // rose
  '#2dd4bf', // teal
  '#60a5fa', // blue
  '#f97316', // orange
  '#84cc16', // lime
  '#22d3ee', // cyan
  '#c084fc', // purple
  '#facc15', // yellow
  '#4ade80', // green
  '#e879f9', // fuchsia
  '#fb923c', // warm orange
  '#818cf8', // indigo
  '#a3e635', // bright lime
  '#fda4af', // soft rose
  '#67e8f9', // light cyan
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
const keySearch = ref('')
const preset = ref<PresetKey>('1h')
const customFrom = ref('')
const customTo = ref('')

const loadingKeys = ref(false)
const loadingChart = ref(false)
const exporting = ref(false)
const result = ref<HistoryQueryResponse | null>(null)
const keysPanelOpen = ref(typeof window !== 'undefined' ? window.innerWidth >= 1280 : true)
const autoRefresh = ref(true)
const lastUpdatedAt = ref<Date | null>(null)

const chartEl = ref<HTMLDivElement | null>(null)
let chartInstance: echarts.ECharts | null = null
let resizeObserver: ResizeObserver | null = null
let pollTimer: number | null = null
let backgroundQueryInflight = false

// Scale background poll cadence to the active window (disabled for fixed custom date ranges).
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

const filteredKeys = computed(() => {
  const q = keySearch.value.trim().toLowerCase()
  if (!q) return keys.value
  return keys.value.filter(
    (k) =>
      k.registerName.toLowerCase().includes(q) ||
      k.deviceName.toLowerCase().includes(q) ||
      k.protocol.toLowerCase().includes(q),
  )
})

function toLocalDatetimeInput(d: Date): string {
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`
}

function resolveRange(): { from: Date; to: Date } {
  if (preset.value === 'custom' && customFrom.value && customTo.value) {
    const f = new Date(customFrom.value)
    const t = new Date(customTo.value)
    if (!Number.isNaN(f.getTime()) && !Number.isNaN(t.getTime()) && t > f) {
      return { from: f, to: t }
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

function selectAllVisible() {
  const merged = new Set(selectedIds.value)
  for (const k of filteredKeys.value) {
    if (merged.size >= 20) break
    merged.add(k.registerMappingId)
  }
  selectedIds.value = Array.from(merged)
  void queryHistory()
}

function clearSelection() {
  selectedIds.value = []
  result.value = null
  renderChart()
}

function colorForMapping(mappingId: string): string {
  const idx = keys.value.findIndex((k) => k.registerMappingId === mappingId)
  return SERIES_COLORS[(idx >= 0 ? idx : 0) % SERIES_COLORS.length]
}

function formatPoll(sec: number): string {
  if (sec < 60) return `${sec}s`
  if (sec < 3600) return `${Math.round(sec / 60)}m`
  return `${Math.round(sec / 3600)}h`
}

interface SeriesSummary {
  id: string
  color: string
  deviceName: string
  registerName: string
  unit: string
  latest: string
  min: string
  max: string
  avg: string
  pointsCount: number
}

// Aggregates min/max/avg/latest per series, using bucket min/max bounds when TimescaleDB returns downsampled aggregates.
const summaries = computed<SeriesSummary[]>(() => {
  if (!result.value) return []
  return result.value.series.map((s: HistorySeries) => {
    const prec = clampPrecision(s.precision)
    const vals: number[] = []
    let minRaw: number | null = null
    let maxRaw: number | null = null
    let latestRaw: number | null = null
    let totalSamples = 0
    for (const pt of s.points) {
      totalSamples += pt.count || 0
      if (pt.value !== null && pt.value !== undefined) {
        vals.push(pt.value)
        latestRaw = pt.value
      }
      const lo = pt.min !== undefined && pt.min !== null ? pt.min : pt.value
      const hi = pt.max !== undefined && pt.max !== null ? pt.max : pt.value
      if (lo !== null && lo !== undefined && (minRaw === null || lo < minRaw)) minRaw = lo
      if (hi !== null && hi !== undefined && (maxRaw === null || hi > maxRaw)) maxRaw = hi
    }
    const avgRaw = vals.length > 0 ? vals.reduce((a, b) => a + b, 0) / vals.length : null
    const suffix = s.unit ? ` ${s.unit}` : ''
    return {
      id: s.registerMappingId,
      color: colorForMapping(s.registerMappingId),
      deviceName: s.deviceName,
      registerName: s.registerName,
      unit: s.unit,
      latest: latestRaw !== null ? `${formatPrecisionValue(latestRaw, prec)}${suffix}` : '-',
      min: minRaw !== null ? `${formatPrecisionValue(minRaw, prec)}${suffix}` : '-',
      max: maxRaw !== null ? `${formatPrecisionValue(maxRaw, prec)}${suffix}` : '-',
      avg: avgRaw !== null ? `${formatPrecisionValue(avgRaw, prec)}${suffix}` : '-',
      pointsCount: totalSamples,
    }
  })
})

const summaryPag = usePagination(summaries)

// Rebuilds the ECharts option; when preserveZoom is set (silent poll), keeps the active dataZoom slice and disables animation.
function renderChart(preserveZoom = false) {
  if (!chartEl.value) return
  if (!chartInstance) {
    chartInstance = echarts.init(chartEl.value)
  }

  let savedZoom: { start?: number; end?: number } | null = null
  if (preserveZoom) {
    const cur = chartInstance.getOption() as { dataZoom?: Array<{ start?: number; end?: number }> } | undefined
    const dz = cur?.dataZoom?.[0]
    if (dz && (dz.start !== 0 || dz.end !== 100)) {
      savedZoom = { start: dz.start, end: dz.end }
    }
  }

  const isDark = theme.resolvedTheme === 'dark'
  const textColor = isDark ? '#94a3b8' : '#475569'
  const gridLine = isDark ? '#1e293b' : '#e2e8f0'
  const tooltipBg = isDark ? '#0f172a' : '#ffffff'
  const tooltipBorder = isDark ? '#334155' : '#cbd5e1'
  const tooltipText = isDark ? '#f1f5f9' : '#0f172a'

  const seriesData = (result.value?.series || []).map((ser) => {
    const prec = clampPrecision(ser.precision)
    const label = `${ser.deviceName} / ${ser.registerName}${ser.unit ? ` (${ser.unit})` : ''}`
    const pts = ser.points.map((pt) => {
      const y = pt.value !== null && pt.value !== undefined ? decodePrecision(pt.value, prec) : null
      return [new Date(pt.time).getTime(), y]
    })
    return {
      name: label,
      type: 'line' as const,
      showSymbol: pts.length <= 40,
      symbolSize: 5,
      smooth: false,
      connectNulls: false,
      lineStyle: { width: 2 },
      itemStyle: { color: colorForMapping(ser.registerMappingId) },
      data: pts,
    }
  })

  const isCompact = (chartEl.value?.clientWidth ?? 800) < 520

  const option: echarts.EChartsOption = {
    animationDuration: preserveZoom ? 0 : 220,
    backgroundColor: 'transparent',
    tooltip: {
      trigger: 'axis',
      confine: true,
      backgroundColor: tooltipBg,
      borderColor: tooltipBorder,
      textStyle: { color: tooltipText, fontSize: 12 },
      axisPointer: { type: 'cross', lineStyle: { color: textColor } },
    },
    legend: {
      type: 'scroll',
      bottom: 34,
      textStyle: { color: textColor, fontSize: 11 },
      pageTextStyle: { color: textColor },
    },
    grid: {
      top: 18,
      left: isCompact ? 42 : 54,
      right: isCompact ? 12 : 24,
      bottom: 86,
    },
    xAxis: {
      type: 'time',
      axisLine: { lineStyle: { color: gridLine } },
      axisLabel: { color: textColor, fontSize: 11 },
      splitLine: { show: false },
    },
    yAxis: {
      type: 'value',
      scale: true,
      axisLine: { show: false },
      axisLabel: { color: textColor, fontSize: 11 },
      splitLine: { lineStyle: { color: gridLine } },
    },
    dataZoom: [
      {
        type: 'inside',
        xAxisIndex: 0,
        ...(savedZoom ? { start: savedZoom.start, end: savedZoom.end } : {}),
      },
      {
        type: 'slider',
        xAxisIndex: 0,
        height: 20,
        bottom: 6,
        borderColor: gridLine,
        fillerColor: isDark ? 'rgba(56,189,248,0.18)' : 'rgba(2,132,199,0.16)',
        textStyle: { color: textColor, fontSize: 10 },
        ...(savedZoom ? { start: savedZoom.start, end: savedZoom.end } : {}),
      },
    ],
    series: seriesData,
  }

  chartInstance.setOption(option, true)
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
      renderChart()
    }
  } catch (err) {
    toast.error(err, t('operator.history.loadKeysError'))
  } finally {
    loadingKeys.value = false
  }
}

// Queries historical series; silent background polls skip overlapping/hidden-tab calls and suppress error toasts.
async function queryHistory(silent = false) {
  if (!siteId.value || selectedIds.value.length === 0) {
    result.value = null
    renderChart()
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
    lastUpdatedAt.value = new Date()
    renderChart(silent)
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

// Uses raw fetch instead of apiRequest to stream the CSV response as a Blob with an up-to-date bearer token.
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

let lastChartCompact: boolean | null = null

function bindChartResizeObserver(el: HTMLDivElement | null) {
  resizeObserver?.disconnect()
  resizeObserver = null
  if (!el) return
  resizeObserver = new ResizeObserver(() => {
    const compactNow = el.clientWidth < 520
    if (lastChartCompact !== null && compactNow !== lastChartCompact && chartInstance) {
      lastChartCompact = compactNow
      renderChart(true)
    } else {
      lastChartCompact = compactNow
    }
    chartInstance?.resize()
  })
  resizeObserver.observe(el)
}

watch(
  chartEl,
  (el) => {
    bindChartResizeObserver(el)
    if (el && chartInstance) {
      chartInstance.resize()
    }
  },
  { immediate: true },
)

watch(keysPanelOpen, async () => {
  await nextTick()
  chartInstance?.resize()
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

watch(
  () => [theme.resolvedTheme, localeStore.resolvedLocale],
  () => {
    renderChart()
  },
)

onUnmounted(() => {
  document.removeEventListener('visibilitychange', onVisibilityChange)
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
  resizeObserver?.disconnect()
  chartInstance?.dispose()
  chartInstance = null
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
          class="hidden h-9 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 xl:inline-flex"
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
      <div class="grid gap-4 xl:grid-cols-[276px_minmax(0,1fr)]">
        <div class="h-64 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 xl:h-[420px]" />
        <div class="h-[280px] animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 sm:h-[380px] xl:h-[420px]" />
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
          <div class="no-scrollbar flex items-center gap-1.5 overflow-x-auto pr-5">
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
            class="pointer-events-none absolute inset-y-0 right-0 w-6 bg-gradient-to-l from-slate-900 to-transparent"
          />
        </div>

        <div v-if="preset === 'custom'" class="grid grid-cols-1 gap-2.5 border-t border-slate-800/80 pt-3 text-xs sm:flex sm:flex-wrap sm:items-end">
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
          <span class="hidden self-center text-slate-500 sm:inline">{{ t('operator.history.rangeTo') }}</span>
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
      <div class="grid gap-4 sm:gap-5" :class="keysPanelOpen ? 'xl:grid-cols-[276px_minmax(0,1fr)]' : 'xl:grid-cols-1'">
        <!-- Collapsible Series Selector -->
        <aside
          class="flex min-w-0 flex-col rounded-xl border border-slate-800 bg-slate-900/60"
          :class="keysPanelOpen ? '' : 'xl:hidden'"
        >
          <!-- Mobile/Tablet Accordion Trigger (< xl) -->
          <button
            type="button"
            class="flex min-h-[44px] w-full items-center justify-between gap-2 px-3.5 py-2.5 text-left text-xs font-semibold uppercase tracking-wider text-slate-300 transition hover:bg-slate-800/30 xl:hidden"
            :aria-expanded="keysPanelOpen"
            @click="keysPanelOpen = !keysPanelOpen"
          >
            <span class="flex min-w-0 items-center gap-2">
              <ChevronDown
                class="h-4 w-4 shrink-0 text-slate-400 transition-transform"
                :class="keysPanelOpen ? '' : '-rotate-90'"
                aria-hidden="true"
              />
              <span class="truncate">{{ t('operator.history.keysHeading', { selected: selectedIds.length, total: keys.length }) }}</span>
            </span>
          </button>

          <!-- Desktop Static Panel Heading (xl+) -->
          <div class="hidden items-center justify-between gap-2 px-4 py-3 text-xs font-semibold uppercase tracking-wider text-slate-300 xl:flex">
            <span class="truncate">{{ t('operator.history.keysHeading', { selected: selectedIds.length, total: keys.length }) }}</span>
          </div>

          <div v-if="keysPanelOpen" class="space-y-2.5 border-t border-slate-800/80 p-3 sm:p-3.5">
            <div class="flex items-center gap-2">
              <div class="relative min-w-0 flex-1">
                <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
                <input
                  v-model="keySearch"
                  type="text"
                  :aria-label="t('operator.history.filterAria')"
                  :placeholder="t('operator.history.filterPlaceholder')"
                  class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-8 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-8"
                />
                <button
                  v-if="keySearch"
                  type="button"
                  :aria-label="t('common.actions.clearSearch')"
                  class="absolute right-1 top-1/2 flex h-7 w-7 -translate-y-1/2 items-center justify-center rounded text-slate-400 hover:text-white sm:h-6 sm:w-6"
                  @click="keySearch = ''"
                >
                  <X class="h-3.5 w-3.5" aria-hidden="true" />
                </button>
              </div>
            </div>

            <div class="flex items-center justify-end gap-1.5 text-[11px]">
              <button
                type="button"
                class="inline-flex h-8 items-center rounded-md px-2 font-medium text-sky-300 transition hover:bg-slate-800/80 sm:h-7"
                @click="selectAllVisible"
              >
                {{ t('operator.history.selectAll') }}
              </button>
              <button
                type="button"
                class="inline-flex h-8 items-center rounded-md px-2 font-medium text-slate-400 transition hover:bg-slate-800/80 hover:text-slate-200 sm:h-7"
                @click="clearSelection"
              >
                {{ t('operator.history.clearSelection') }}
              </button>
            </div>

            <div class="max-h-[260px] space-y-1.5 overflow-y-auto pr-1 xl:max-h-[420px]">
              <button
                v-for="k in filteredKeys"
                :key="k.registerMappingId"
                type="button"
                :aria-pressed="selectedIds.includes(k.registerMappingId)"
                class="flex min-h-[44px] w-full items-start gap-2.5 rounded-lg border px-2.5 py-2 text-left text-xs transition sm:min-h-0"
                :class="
                  selectedIds.includes(k.registerMappingId)
                    ? 'border-sky-500/50 bg-sky-500/15'
                    : 'border-slate-800/80 bg-slate-950/50 hover:border-slate-700 hover:bg-slate-800/40'
                "
                @click="toggleKey(k.registerMappingId)"
              >
                <span
                  class="mt-1 h-2.5 w-2.5 shrink-0 rounded-full"
                  :style="{
                    backgroundColor: selectedIds.includes(k.registerMappingId) ? colorForMapping(k.registerMappingId) : '#475569',
                  }"
                />
                <div class="min-w-0 flex-1">
                  <p class="truncate font-medium text-white" :title="k.registerName">
                    {{ k.registerName }}
                    <span v-if="!k.isActive && hideInternalMeta" class="ml-1 font-normal text-amber-400">{{ t('operator.history.keyPaused') }}</span>
                  </p>
                  <p v-if="k.deviceName" class="truncate text-[11px] text-slate-400" :title="k.deviceName">{{ k.deviceName }}</p>
                  <p v-if="!hideInternalMeta" class="mt-0.5 font-mono text-[10px] text-slate-500">
                    {{ t('operator.history.pollMeta', { poll: formatPoll(k.pollIntervalSeconds), days: k.retentionDays }) }}
                    <span v-if="!k.isActive" class="ml-1 text-amber-400">{{ t('operator.history.keyPaused') }}</span>
                  </p>
                </div>
              </button>
              <p v-if="filteredKeys.length === 0" class="py-4 text-center text-xs text-slate-500">
                {{ t('operator.history.noMatchingKeys') }}
              </p>
            </div>
          </div>
        </aside>

        <!-- Right Chart + Summary Table -->
        <div class="min-w-0 space-y-4 sm:space-y-5">
          <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 sm:p-5">
            <div class="relative h-[280px] w-full sm:h-[380px] lg:h-[420px]">
              <div ref="chartEl" class="h-full w-full" />
              <div
                v-if="loadingChart"
                aria-busy="true"
                class="pointer-events-none absolute inset-0 flex items-center justify-center rounded-lg bg-slate-950/35 backdrop-blur-[1px]"
              >
                <span class="h-6 w-6 animate-spin rounded-full border-2 border-slate-600 border-t-sky-400" />
              </div>
              <div
                v-else-if="selectedIds.length === 0"
                class="pointer-events-none absolute inset-0 flex items-center justify-center px-4 text-center text-xs text-slate-500"
              >
                {{ t('operator.history.selectKeysHint') }}
              </div>
              <div
                v-else-if="result && result.series.every((s) => s.points.length === 0)"
                class="pointer-events-none absolute inset-0 flex items-center justify-center px-4 text-center text-xs text-slate-500"
              >
                {{ t('operator.history.noDataPoints') }}
              </div>
            </div>
          </section>

          <!-- Summary Statistics -->
          <section v-if="summaries.length > 0" class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
            <div class="border-b border-slate-800/80 px-4 py-3">
              <h3 class="text-xs font-semibold uppercase tracking-wider text-slate-400">{{ t('operator.history.rangeStats') }}</h3>
            </div>

            <!-- Mobile / Compact Stat Rows (< lg) -->
            <div class="divide-y divide-slate-800/70 lg:hidden">
              <div v-for="row in summaryPag.paginatedItems.value" :key="row.id" class="space-y-2 p-3.5 text-xs sm:p-4">
                <div class="flex items-start justify-between gap-2">
                  <div class="min-w-0 flex-1">
                    <div class="flex items-center gap-2">
                      <span class="h-2.5 w-2.5 shrink-0 rounded-full" :style="{ backgroundColor: row.color }" />
                      <span class="truncate font-medium text-white" :title="row.registerName">{{ row.registerName }}</span>
                    </div>
                    <p v-if="row.deviceName" class="mt-0.5 truncate pl-4.5 text-[11px] text-slate-400" :title="row.deviceName">
                      {{ row.deviceName }}
                    </p>
                  </div>
                  <span class="shrink-0 font-mono text-[11px] tabular-nums text-slate-400">
                    {{ t('operator.history.pointsShort', { count: row.pointsCount }) }}
                  </span>
                </div>
                <div class="grid grid-cols-2 gap-x-4 gap-y-1.5 border-t border-slate-800/60 pt-2 font-mono text-[11px] tabular-nums sm:grid-cols-4">
                  <div class="min-w-0">
                    <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.history.table.latest') }}</span>
                    <span class="block truncate font-semibold text-slate-100">{{ row.latest }}</span>
                  </div>
                  <div class="min-w-0">
                    <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.history.table.avgShort') }}</span>
                    <span class="block truncate text-slate-300">{{ row.avg }}</span>
                  </div>
                  <div class="min-w-0">
                    <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.history.table.min') }}</span>
                    <span class="block truncate text-slate-300">{{ row.min }}</span>
                  </div>
                  <div class="min-w-0">
                    <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.history.table.max') }}</span>
                    <span class="block truncate text-slate-300">{{ row.max }}</span>
                  </div>
                </div>
              </div>
            </div>

            <!-- Desktop Table (lg+) -->
            <div class="hidden overflow-x-auto lg:block">
              <table class="w-full text-left text-xs">
                <thead class="border-b border-slate-800 text-slate-400">
                  <tr>
                    <th class="whitespace-nowrap px-4 py-2.5 font-medium">{{ t('operator.history.table.series') }}</th>
                    <th class="whitespace-nowrap px-3.5 py-2.5 text-right font-medium">{{ t('operator.history.table.latest') }}</th>
                    <th class="whitespace-nowrap px-3.5 py-2.5 text-right font-medium">{{ t('operator.history.table.min') }}</th>
                    <th class="whitespace-nowrap px-3.5 py-2.5 text-right font-medium">{{ t('operator.history.table.max') }}</th>
                    <th class="whitespace-nowrap px-3.5 py-2.5 text-right font-medium">{{ t('operator.history.table.average') }}</th>
                    <th class="whitespace-nowrap px-4 py-2.5 text-right font-medium">{{ t('operator.history.table.samples') }}</th>
                  </tr>
                </thead>
                <tbody class="divide-y divide-slate-800/70">
                  <tr v-for="row in summaryPag.paginatedItems.value" :key="row.id" class="hover:bg-slate-800/30">
                    <td class="max-w-[280px] px-4 py-2.5">
                      <div class="flex items-start gap-2">
                        <span class="mt-1 h-2.5 w-2.5 shrink-0 rounded-full" :style="{ backgroundColor: row.color }" />
                        <div class="min-w-0">
                          <p class="truncate font-medium text-white" :title="row.registerName">{{ row.registerName }}</p>
                          <p v-if="row.deviceName" class="truncate text-[11px] text-slate-500" :title="row.deviceName">{{ row.deviceName }}</p>
                        </div>
                      </div>
                    </td>
                    <td class="whitespace-nowrap px-3.5 py-2.5 text-right font-mono tabular-nums text-slate-100">{{ row.latest }}</td>
                    <td class="whitespace-nowrap px-3.5 py-2.5 text-right font-mono tabular-nums text-slate-300">{{ row.min }}</td>
                    <td class="whitespace-nowrap px-3.5 py-2.5 text-right font-mono tabular-nums text-slate-300">{{ row.max }}</td>
                    <td class="whitespace-nowrap px-3.5 py-2.5 text-right font-mono tabular-nums text-slate-300">{{ row.avg }}</td>
                    <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-400">{{ row.pointsCount }}</td>
                  </tr>
                </tbody>
              </table>
            </div>
            <TablePagination
              v-model:page="summaryPag.page.value"
              v-model:page-size="summaryPag.pageSize.value"
              :total-items="summaryPag.totalItems.value"
            />
          </section>
        </div>
      </div>
    </template>
  </div>
</template>
