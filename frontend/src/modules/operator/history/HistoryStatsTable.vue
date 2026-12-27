<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { HistoryQueryResponse, HistorySeries } from '../../../types/webview'
import { clampPrecision, formatPrecisionValue } from '../../../utils/precision'
import ListRow from '../../../components/ListRow.vue'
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
  <section v-if="summaries.length > 0" class="wd-list">
    <div class="border-b border-slate-800/80 px-4 py-2.5">
      <h3 class="text-sm font-medium text-slate-100">{{ t('operator.history.rangeStats') }}</h3>
    </div>

    <!-- Mobile / Compact Stat Rows (< lg) -->
    <div class="wd-rows lg:hidden">
      <ListRow v-for="row in summaryPag.paginatedItems.value" :key="row.id" :title="row.registerName">
        <template #lead>
          <span class="h-2.5 w-2.5 shrink-0 rounded-full" :style="{ backgroundColor: row.color }" />
        </template>
        <template #meta>
          <span class="truncate">{{ row.deviceName }}</span>
        </template>
        <template #aside>
          <span class="shrink-0 font-mono text-sm tabular-nums text-slate-100">{{ row.latest }}</span>
        </template>
        <dl class="wd-facts">
          <div>
            <dt>{{ t('operator.history.table.latest') }}</dt>
            <dd class="font-mono tabular-nums">{{ row.latest }}</dd>
          </div>
          <div>
            <dt>{{ t('operator.history.table.min') }}</dt>
            <dd class="font-mono tabular-nums">{{ row.min }}</dd>
          </div>
          <div>
            <dt>{{ t('operator.history.table.max') }}</dt>
            <dd class="font-mono tabular-nums">{{ row.max }}</dd>
          </div>
          <div>
            <dt>{{ t('operator.history.table.average') }}</dt>
            <dd class="font-mono tabular-nums">{{ row.avg }}</dd>
          </div>
          <div>
            <dt>{{ t('operator.history.table.samples') }}</dt>
            <dd class="font-mono tabular-nums">{{ row.pointsCount }}</dd>
          </div>
        </dl>
      </ListRow>
    </div>

    <!-- Desktop Table (lg+) -->
    <div class="hidden overflow-x-auto lg:block">
      <table class="w-full text-left text-xs">
        <thead class="wd-band">
          <tr>
            <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('operator.history.table.series') }}</th>
            <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('operator.history.table.latest') }}</th>
            <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('operator.history.table.min') }}</th>
            <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('operator.history.table.max') }}</th>
            <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('operator.history.table.average') }}</th>
            <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('operator.history.table.samples') }}</th>
          </tr>
        </thead>
        <tbody class="wd-rows">
          <tr v-for="row in summaryPag.paginatedItems.value" :key="row.id">
            <td class="max-w-[280px] px-4 py-2.5">
              <div class="flex items-start gap-2">
                <span class="mt-1 h-2.5 w-2.5 shrink-0 rounded-full" :style="{ backgroundColor: row.color }" />
                <div class="min-w-0">
                  <p class="truncate font-medium text-white" :title="row.registerName">{{ row.registerName }}</p>
                  <p v-if="row.deviceName" class="truncate text-[11px] text-slate-500" :title="row.deviceName">{{ row.deviceName }}</p>
                </div>
              </div>
            </td>
            <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-100">{{ row.latest }}</td>
            <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">{{ row.min }}</td>
            <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">{{ row.max }}</td>
            <td class="whitespace-nowrap px-4 py-2.5 text-right font-mono tabular-nums text-slate-300">{{ row.avg }}</td>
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
