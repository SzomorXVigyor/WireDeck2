<script setup lang="ts">
import { onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import * as echarts from 'echarts'
import { useLocaleStore } from '../../../stores/locale'
import { useThemeStore } from '../../../stores/theme'
import type { HistoryQueryResponse } from '../../../types/webview'
import { clampPrecision, decodePrecision } from '../../../utils/precision'
import {
  buildAlignedAxisTooltipHtml,
  type ChartTimePoint,
  type ChartTooltipSeries,
} from '../../../utils/chartTooltip'

const props = defineProps<{
  result: HistoryQueryResponse | null
  selectedCount: number
  loading: boolean
  colorForMapping: (mappingId: string) => string
}>()

const { t } = useI18n()
const theme = useThemeStore()
const localeStore = useLocaleStore()

const chartEl = ref<HTMLDivElement | null>(null)
let chartInstance: echarts.ECharts | null = null
let resizeObserver: ResizeObserver | null = null
let lastChartCompact: boolean | null = null
const hiddenSeriesNames = new Set<string>()

// Rebuilds the ECharts option; when preserveZoom is set (silent poll), keeps the active dataZoom slice and disables animation.
function renderChart(preserveZoom = false) {
  if (!chartEl.value) return
  if (!chartInstance) {
    chartInstance = echarts.init(chartEl.value)
    chartInstance.on('legendselectchanged', (ev: unknown) => {
      const selected = (ev as { selected?: Record<string, boolean> })?.selected
      if (!selected) return
      hiddenSeriesNames.clear()
      for (const [name, visible] of Object.entries(selected)) {
        if (!visible) hiddenSeriesNames.add(name)
      }
    })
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

  const tooltipSeries: ChartTooltipSeries[] = []
  const seriesData = (props.result?.series || []).map((ser) => {
    const prec = clampPrecision(ser.precision)
    const label = `${ser.deviceName} / ${ser.registerName}${ser.unit ? ` (${ser.unit})` : ''}`
    const colorHex = props.colorForMapping(ser.registerMappingId)
    const pts: ChartTimePoint[] = ser.points.map((pt) => {
      const y = pt.value !== null && pt.value !== undefined ? decodePrecision(pt.value, prec) : null
      return [new Date(pt.time).getTime(), y]
    })
    tooltipSeries.push({
      name: label,
      colorHex,
      unit: ser.unit || '',
      precision: prec,
      points: pts,
    })
    return {
      name: label,
      type: 'line' as const,
      showSymbol: pts.length <= 40,
      symbolSize: 5,
      smooth: false,
      connectNulls: false,
      lineStyle: { width: 2 },
      itemStyle: { color: colorHex },
      data: pts,
    }
  })

  if (!preserveZoom) {
    hiddenSeriesNames.clear()
  }
  const activeNames = new Set(tooltipSeries.map((s) => s.name))
  for (const name of Array.from(hiddenSeriesNames)) {
    if (!activeNames.has(name)) hiddenSeriesNames.delete(name)
  }
  const legendSelected: Record<string, boolean> | undefined =
    hiddenSeriesNames.size > 0
      ? Object.fromEntries(tooltipSeries.map((s) => [s.name, !hiddenSeriesNames.has(s.name)]))
      : undefined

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
      formatter: (params: unknown) =>
        buildAlignedAxisTooltipHtml({
          params,
          seriesList: tooltipSeries,
          formatTimestamp: (ts) => new Date(ts).toLocaleString(),
          hiddenSeriesNames,
        }),
    },
    legend: {
      type: 'scroll',
      bottom: 34,
      ...(legendSelected ? { selected: legendSelected } : {}),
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

function resize() {
  chartInstance?.resize()
}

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

watch(
  () => [theme.resolvedTheme, localeStore.resolvedLocale],
  () => {
    renderChart()
  },
)

onUnmounted(() => {
  resizeObserver?.disconnect()
  chartInstance?.dispose()
  chartInstance = null
})

defineExpose({
  renderChart,
  resize,
})
</script>

<template>
  <section class="rounded-xl border border-slate-800 bg-slate-900/60 p-3.5 sm:p-5">
    <div class="relative h-[280px] w-full sm:h-[380px] lg:h-[420px]">
      <div ref="chartEl" class="h-full w-full" />
      <div
        v-if="loading"
        aria-busy="true"
        class="pointer-events-none absolute inset-0 flex items-center justify-center rounded-lg bg-slate-950/35 backdrop-blur-[1px]"
      >
        <span class="h-6 w-6 animate-spin rounded-full border-2 border-slate-600 border-t-sky-400" />
      </div>
      <div
        v-else-if="selectedCount === 0"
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
</template>
