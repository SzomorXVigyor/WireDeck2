<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { HistoryQueryResponse, HistorySeries } from '../../../types/webview'
import { clampPrecision, formatPrecisionValue } from '../../../utils/precision'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'

const props = defineProps<{
  result: HistoryQueryResponse | null
  colorForMapping: (mappingId: string) => string
}>()

const { t } = useI18n()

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
  if (!props.result) return []
  return props.result.series.map((s: HistorySeries) => {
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
      color: props.colorForMapping(s.registerMappingId),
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
</script>

<template>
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
</template>
