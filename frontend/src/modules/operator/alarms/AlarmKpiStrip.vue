<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertOctagon, AlertTriangle, CheckCircle2, Info } from 'lucide-vue-next'
import type { AlarmSummary } from '../../../types/webview'

const props = defineProps<{
  summary: AlarmSummary
}>()

const { t } = useI18n()

const unackedKpiStyle = computed(() => {
  if (props.summary.unacknowledgedCount <= 0) {
    return {
      card: 'border-slate-800 bg-slate-900/50',
      label: 'text-slate-400',
      icon: 'text-slate-500',
      value: 'text-slate-300',
    }
  }
  if (props.summary.unacknowledgedCritical > 0) {
    return {
      card: 'border-rose-500/40 bg-rose-500/10',
      label: 'text-rose-200',
      icon: 'text-rose-400',
      value: 'text-white',
    }
  }
  if (props.summary.unacknowledgedWarning > 0) {
    return {
      card: 'border-amber-500/40 bg-amber-500/10',
      label: 'text-amber-200',
      icon: 'text-amber-400',
      value: 'text-white',
    }
  }
  return {
    card: 'border-sky-500/40 bg-sky-500/10',
    label: 'text-sky-200',
    icon: 'text-sky-400',
    value: 'text-white',
  }
})
</script>

<template>
  <!-- Summary KPI Strip (2x2 on mobile, 4-up on desktop) -->
  <div class="grid grid-cols-2 gap-2.5 sm:gap-3.5 lg:grid-cols-4">
    <div
      class="flex flex-col justify-between gap-1.5 rounded-xl border p-3 sm:p-4"
      :class="
        summary.activeCritical > 0
          ? 'border-rose-500/35 bg-rose-500/10'
          : 'border-slate-800 bg-slate-900/50'
      "
    >
      <div class="flex items-start justify-between gap-2">
        <span
          class="text-xs font-medium leading-snug"
          :class="summary.activeCritical > 0 ? 'text-rose-200' : 'text-slate-400'"
        >
          {{ t('operator.alarms.kpi.activeCritical') }}
        </span>
        <AlertOctagon
          class="h-4 w-4 shrink-0"
          :class="summary.activeCritical > 0 ? 'text-rose-400' : 'text-rose-400/50'"
        />
      </div>
      <p
        class="text-xl font-bold leading-none tabular-nums sm:text-2xl"
        :class="summary.activeCritical > 0 ? 'text-white' : 'text-slate-400'"
      >
        {{ summary.activeCritical }}
      </p>
    </div>

    <div
      class="flex flex-col justify-between gap-1.5 rounded-xl border p-3 sm:p-4"
      :class="
        summary.activeWarning > 0
          ? 'border-amber-500/35 bg-amber-500/10'
          : 'border-slate-800 bg-slate-900/50'
      "
    >
      <div class="flex items-start justify-between gap-2">
        <span
          class="text-xs font-medium leading-snug"
          :class="summary.activeWarning > 0 ? 'text-amber-200' : 'text-slate-400'"
        >
          {{ t('operator.alarms.kpi.activeWarning') }}
        </span>
        <AlertTriangle
          class="h-4 w-4 shrink-0"
          :class="summary.activeWarning > 0 ? 'text-amber-400' : 'text-amber-400/50'"
        />
      </div>
      <p
        class="text-xl font-bold leading-none tabular-nums sm:text-2xl"
        :class="summary.activeWarning > 0 ? 'text-white' : 'text-slate-400'"
      >
        {{ summary.activeWarning }}
      </p>
    </div>

    <div
      class="flex flex-col justify-between gap-1.5 rounded-xl border p-3 sm:p-4"
      :class="
        summary.activeInfo > 0
          ? 'border-sky-500/35 bg-sky-500/10'
          : 'border-slate-800 bg-slate-900/50'
      "
    >
      <div class="flex items-start justify-between gap-2">
        <span
          class="text-xs font-medium leading-snug"
          :class="summary.activeInfo > 0 ? 'text-sky-200' : 'text-slate-400'"
        >
          {{ t('operator.alarms.kpi.activeInfo') }}
        </span>
        <Info
          class="h-4 w-4 shrink-0"
          :class="summary.activeInfo > 0 ? 'text-sky-400' : 'text-sky-400/50'"
        />
      </div>
      <p
        class="text-xl font-bold leading-none tabular-nums sm:text-2xl"
        :class="summary.activeInfo > 0 ? 'text-white' : 'text-slate-400'"
      >
        {{ summary.activeInfo }}
      </p>
    </div>

    <div
      class="flex flex-col justify-between gap-1.5 rounded-xl border p-3 sm:p-4"
      :class="unackedKpiStyle.card"
    >
      <div class="flex items-start justify-between gap-2">
        <span class="text-xs font-medium leading-snug" :class="unackedKpiStyle.label">
          {{ t('operator.alarms.kpi.unackedActive') }}
        </span>
        <CheckCircle2 class="h-4 w-4 shrink-0" :class="unackedKpiStyle.icon" />
      </div>
      <p
        class="text-xl font-bold leading-none tabular-nums sm:text-2xl"
        :class="unackedKpiStyle.value"
      >
        {{ summary.unacknowledgedCount }}
      </p>
    </div>
  </div>
</template>
