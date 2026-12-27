<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AlarmSummary } from '../../../types/webview'

const props = defineProps<{
  summary: AlarmSummary
}>()

const { t } = useI18n()

const items = computed(() => {
  const s = props.summary
  const unackedTone =
    s.unacknowledgedCritical > 0 ? 'text-rose-300' : s.unacknowledgedWarning > 0 ? 'text-amber-300' : 'text-sky-300'
  return [
    { label: t('operator.alarms.kpi.activeCritical'), value: s.activeCritical, tone: 'text-rose-300' },
    { label: t('operator.alarms.kpi.activeWarning'), value: s.activeWarning, tone: 'text-amber-300' },
    { label: t('operator.alarms.kpi.activeInfo'), value: s.activeInfo, tone: 'text-sky-300' },
    { label: t('operator.alarms.kpi.unackedActive'), value: s.unacknowledgedCount, tone: unackedTone },
  ]
})
</script>

<template>
  <!-- One flat strip; a count takes its color only when it is above zero -->
  <dl class="wd-panel grid grid-cols-4 divide-x divide-slate-800">
    <div v-for="i in items" :key="i.label" class="flex flex-col-reverse items-center justify-end gap-1 px-2.5 py-3 text-center sm:flex-row-reverse sm:items-baseline sm:justify-center sm:gap-2.5 sm:px-4">
      <dt class="text-[11px] leading-tight text-slate-400 sm:text-xs">{{ i.label }}</dt>
      <dd class="text-xl font-semibold leading-none tabular-nums" :class="i.value > 0 ? i.tone : 'text-slate-500'">{{ i.value }}</dd>
    </div>
  </dl>
</template>
