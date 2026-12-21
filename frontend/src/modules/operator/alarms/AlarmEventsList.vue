<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { CheckCircle2, Mail, MailWarning, WifiOff } from 'lucide-vue-next'
import { useLocaleStore } from '../../../stores/locale'
import type { AlarmEvent } from '../../../types/webview'
import { formatUserActor } from '../../../utils/userDisplay'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'
import {
  alarmSeverityClasses,
  eventCurrentValue,
  eventMaxDelta,
  formatAlarmDelta,
  formatAlarmNumber,
} from './formatters'

const props = withDefaults(
  defineProps<{
    events: AlarmEvent[]
    rawEventsCount: number
    loading: boolean
    isGlobal: boolean
    showNotifyColumn: boolean
    hasActiveFilters: boolean
    usersResolved?: boolean
    canAckEvent: (ev: AlarmEvent) => boolean
  }>(),
  {
    usersResolved: true,
  },
)

const emit = defineEmits<{
  ack: [ev: AlarmEvent]
  'reset-filters': []
}>()

const { t, te } = useI18n()
const localeStore = useLocaleStore()

function ackActorLabel(ev: AlarmEvent): string {
  if (ev.acknowledgedByEmail) return ev.acknowledgedByEmail
  if (ev.acknowledgedByUserId) return formatUserActor(null, ev.acknowledgedByUserId, t, props.usersResolved)
  return t('operator.alarms.acknowledged')
}

function isDeletedAckActor(ev: AlarmEvent): boolean {
  return !ev.acknowledgedByEmail && Boolean(ev.acknowledgedByUserId)
}

const eventsPag = usePagination(() => props.events)

defineExpose({
  resetPage: eventsPag.resetPage,
})

function severityLabel(sev: string): string {
  const key = `operator.alarms.severity.${sev}`
  return te(key) ? t(key) : sev
}

function stateLabel(st: string): string {
  const key = `common.status.${st}`
  return te(key) ? t(key) : st
}

function formatTime(iso?: string): string {
  if (!iso) return '-'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(localeStore.intlLocale)
}
</script>

<template>
  <!-- Loading Skeleton -->
  <div
    v-if="loading && rawEventsCount === 0"
    aria-busy="true"
    :aria-label="t('operator.alarms.loadingAria')"
    class="divide-y divide-slate-800/70"
  >
    <div
      v-for="idx in 4"
      :key="idx"
      class="flex animate-pulse items-center justify-between gap-4 p-4"
    >
      <div class="min-w-0 flex-1 space-y-2">
        <div class="flex items-center gap-2">
          <div class="h-4 w-16 rounded-full bg-slate-800" />
          <div class="h-4 w-14 rounded-full bg-slate-800" />
        </div>
        <div class="h-4 w-48 max-w-full rounded bg-slate-800" />
        <div class="h-3 w-32 rounded bg-slate-800/70" />
      </div>
      <div class="h-8 w-24 shrink-0 rounded-lg bg-slate-800" />
    </div>
  </div>

  <!-- Mobile & Tablet Alarm Feed (< xl) -->
  <div v-else class="divide-y divide-slate-800/70 xl:hidden">
    <article
      v-for="ev in eventsPag.paginatedItems.value"
      :key="ev.id"
      class="p-3.5 text-xs sm:p-4"
      :class="ev.state === 'ACTIVE' && !ev.acknowledgedAt ? 'bg-rose-500/[0.06]' : ''"
    >
      <div class="flex flex-col gap-3 md:flex-row md:items-start md:justify-between md:gap-5">
        <div class="min-w-0 flex-1 space-y-2">
          <!-- Badges + Email Notify -->
          <div class="flex flex-wrap items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-1.5">
              <span
                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide"
                :class="alarmSeverityClasses(ev.severity)"
              >
                {{ severityLabel(ev.severity) }}
              </span>
              <span
                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide"
                :class="
                  ev.state === 'ACTIVE'
                    ? 'border-rose-500/40 bg-rose-500/20 text-rose-200'
                    : 'border-emerald-500/30 bg-emerald-500/15 text-emerald-300'
                "
              >
                {{ stateLabel(ev.state) }}
              </span>
              <span
                v-if="ev.isStale"
                class="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold text-amber-200"
              >
                <WifiOff class="h-2.5 w-2.5" /> {{ t('operator.alarms.staleBadge') }}
              </span>
            </div>

            <span v-if="showNotifyColumn && ev.notifyFailed" class="inline-flex items-center gap-1 text-[11px] text-rose-300">
              <MailWarning class="h-3.5 w-3.5" /> {{ t('operator.alarms.notifyFailed') }}
            </span>
            <span v-else-if="showNotifyColumn && ev.notifiedAt" class="inline-flex items-center gap-1 text-[11px] text-emerald-300">
              <Mail class="h-3.5 w-3.5" /> {{ t('operator.alarms.notifySent') }}
            </span>
          </div>

          <!-- Rule & Register -->
          <div class="min-w-0">
            <p class="break-words text-sm font-semibold text-white">{{ ev.ruleName }}</p>
            <p class="mt-0.5 break-words text-[11px] text-slate-400">
              <RouterLink v-if="isGlobal" :to="`/sites/${ev.siteId}/alarms`" class="font-medium text-sky-300 hover:underline">
                {{ ev.siteName }}
              </RouterLink>
              <span v-if="isGlobal"> / </span>
              {{ ev.registerName }}
            </p>
          </div>

          <!-- Flattened Telemetry Strip -->
          <div class="grid grid-cols-3 gap-2 border-t border-slate-800/60 pt-2 font-mono text-[11px] tabular-nums">
            <div class="min-w-0">
              <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.alarms.triggered') }}</span>
              <span class="block truncate text-slate-200">{{ formatAlarmNumber(ev.triggeredValue, ev.unit) }}</span>
            </div>
            <div class="min-w-0">
              <template v-if="ev.state === 'ACTIVE'">
                <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.alarms.current') }}</span>
                <span class="block truncate font-semibold text-white">{{ formatAlarmNumber(eventCurrentValue(ev), ev.unit) }}</span>
              </template>
              <template v-else-if="ev.clearedValue !== undefined">
                <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.alarms.cleared') }}</span>
                <span class="block truncate text-emerald-300">{{ formatAlarmNumber(ev.clearedValue, ev.unit) }}</span>
              </template>
              <template v-else>
                <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.alarms.current') }}</span>
                <span class="block text-slate-500">-</span>
              </template>
            </div>
            <div class="min-w-0 text-right">
              <span class="block font-sans text-[10px] text-slate-500">{{ t('operator.alarms.maxDelta') }}</span>
              <span
                class="block truncate font-semibold"
                :class="ev.state === 'ACTIVE' ? 'text-rose-300' : 'text-slate-300'"
              >
                {{ formatAlarmDelta(eventMaxDelta(ev), ev.unit) }}
              </span>
            </div>
          </div>

          <!-- Timestamps -->
          <div class="flex flex-wrap items-center gap-x-4 gap-y-0.5 text-[11px] tabular-nums text-slate-400">
            <span>{{ t('operator.alarms.triggered') }}: {{ formatTime(ev.triggeredAt) }}</span>
            <span v-if="ev.clearedAt" class="text-slate-500">{{ t('operator.alarms.cleared') }}: {{ formatTime(ev.clearedAt) }}</span>
          </div>
        </div>

        <!-- Ack Status / Action -->
        <div class="shrink-0 md:w-52 md:text-right">
          <div v-if="ev.acknowledgedAt" class="space-y-0.5 text-[11px]">
            <span class="inline-flex max-w-full items-center gap-1 break-all font-medium text-emerald-300">
              <CheckCircle2 class="h-3.5 w-3.5 shrink-0" />
              <span :class="isDeletedAckActor(ev) ? 'italic text-slate-300' : ''">{{ ackActorLabel(ev) }}</span>
            </span>
            <p class="text-[10px] tabular-nums text-slate-500">{{ formatTime(ev.acknowledgedAt) }}</p>
            <p v-if="ev.ackNote" class="break-words text-slate-300">"{{ ev.ackNote }}"</p>
          </div>
          <button
            v-else-if="canAckEvent(ev)"
            type="button"
            class="inline-flex h-11 w-full items-center justify-center gap-1.5 rounded-lg border border-sky-500/40 bg-sky-500/15 px-3 text-xs font-medium text-sky-200 transition hover:bg-sky-500/25 md:h-9 md:w-auto"
            @click="emit('ack', ev)"
          >
            <CheckCircle2 class="h-3.5 w-3.5" />
            {{ t('operator.alarms.acknowledgeAlarm') }}
          </button>
          <span v-else class="text-[11px] text-slate-500">{{ t('operator.alarms.unacknowledged') }}</span>
        </div>
      </div>
    </article>

    <div v-if="!loading && events.length === 0" class="flex flex-col items-center px-4 py-10 text-center text-xs text-slate-500">
      <p>{{ t('operator.alarms.emptyMatches') }}</p>
      <button
        v-if="hasActiveFilters"
        type="button"
        class="mt-3 inline-flex h-10 items-center rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-8 sm:px-3"
        @click="emit('reset-filters')"
      >
        {{ t('operator.alarms.filters.reset') }}
      </button>
    </div>
  </div>

  <!-- Desktop Table (xl+) -->
  <div v-if="!(loading && rawEventsCount === 0)" class="hidden overflow-x-auto xl:block">
    <table class="w-full text-left text-xs">
      <thead class="sticky top-0 z-10 border-b border-slate-800 bg-slate-900/95 text-slate-400 backdrop-blur-xs">
        <tr>
          <th class="px-3.5 py-2.5 font-medium">{{ t('operator.alarms.table.status') }}</th>
          <th v-if="isGlobal" class="px-3.5 py-2.5 font-medium">{{ t('operator.alarms.table.site') }}</th>
          <th class="px-3.5 py-2.5 font-medium">{{ t('operator.alarms.table.ruleAndRegister') }}</th>
          <th class="px-3.5 py-2.5 font-medium">{{ t('operator.alarms.table.triggeredCurrent') }}</th>
          <th class="px-3.5 py-2.5 font-medium">{{ t('operator.alarms.table.maxDelta') }}</th>
          <th class="px-3.5 py-2.5 font-medium">{{ t('operator.alarms.table.time') }}</th>
          <th v-if="showNotifyColumn" class="px-3.5 py-2.5 font-medium">{{ t('operator.alarms.table.notify') }}</th>
          <th class="px-3.5 py-2.5 text-right font-medium">{{ t('operator.alarms.table.acknowledgement') }}</th>
        </tr>
      </thead>
      <tbody class="divide-y divide-slate-800/70">
        <tr
          v-for="ev in eventsPag.paginatedItems.value"
          :key="ev.id"
          class="hover:bg-slate-800/30"
          :class="ev.state === 'ACTIVE' && !ev.acknowledgedAt ? 'bg-rose-500/[0.06]' : ''"
        >
          <td class="px-3.5 py-3">
            <div class="flex flex-wrap items-center gap-1">
              <span
                class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide"
                :class="alarmSeverityClasses(ev.severity)"
              >
                {{ severityLabel(ev.severity) }}
              </span>
              <span
                class="inline-flex items-center rounded-full px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide"
                :class="
                  ev.state === 'ACTIVE'
                    ? 'border border-rose-500/40 bg-rose-500/20 text-rose-200'
                    : 'border border-emerald-500/30 bg-emerald-500/15 text-emerald-300'
                "
              >
                {{ stateLabel(ev.state) }}
              </span>
              <span
                v-if="ev.isStale"
                class="inline-flex items-center gap-1 rounded-full border border-amber-500/40 bg-amber-500/15 px-2 py-0.5 text-[10px] font-semibold text-amber-200"
                :title="t('operator.alarms.staleTooltip')"
              >
                <WifiOff class="h-2.5 w-2.5" /> {{ t('operator.alarms.staleBadge') }}
              </span>
            </div>
          </td>
          <td v-if="isGlobal" class="max-w-[160px] px-3.5 py-3">
            <RouterLink
              :to="`/sites/${ev.siteId}/alarms`"
              class="block truncate font-medium text-sky-300 hover:underline"
              :title="ev.siteName"
            >
              {{ ev.siteName }}
            </RouterLink>
          </td>
          <td class="max-w-[260px] px-3.5 py-3">
            <p class="break-words font-medium text-white">{{ ev.ruleName }}</p>
            <p class="break-words text-[11px] text-slate-400">{{ ev.registerName }}</p>
          </td>
          <td class="whitespace-nowrap px-3.5 py-3 font-mono text-[11px] tabular-nums">
            <p>
              <span class="font-sans text-[10px] text-slate-500">{{ t('operator.alarms.triggered') }}: </span>
              <span class="text-slate-200">{{ formatAlarmNumber(ev.triggeredValue, ev.unit) }}</span>
            </p>
            <p v-if="ev.state === 'ACTIVE'">
              <span class="font-sans text-[10px] text-slate-500">{{ t('operator.alarms.current') }}: </span>
              <span class="font-semibold text-white">{{ formatAlarmNumber(eventCurrentValue(ev), ev.unit) }}</span>
            </p>
            <p v-else-if="ev.clearedValue !== undefined">
              <span class="font-sans text-[10px] text-slate-500">{{ t('operator.alarms.cleared') }}: </span>
              <span class="text-emerald-300">{{ formatAlarmNumber(ev.clearedValue, ev.unit) }}</span>
            </p>
          </td>
          <td class="whitespace-nowrap px-3.5 py-3 font-mono text-[11px] tabular-nums">
            <span
              class="font-semibold"
              :class="ev.state === 'ACTIVE' ? 'text-rose-300' : 'text-slate-300'"
            >
              {{ formatAlarmDelta(eventMaxDelta(ev), ev.unit) }}
            </span>
          </td>
          <td class="whitespace-nowrap px-3.5 py-3 text-[11px] tabular-nums text-slate-300">
            <p>{{ formatTime(ev.triggeredAt) }}</p>
            <p v-if="ev.clearedAt" class="text-slate-500">{{ t('operator.alarms.cleared') }}: {{ formatTime(ev.clearedAt) }}</p>
          </td>
          <td v-if="showNotifyColumn" class="whitespace-nowrap px-3.5 py-3">
            <span
              v-if="ev.notifyFailed"
              class="inline-flex items-center gap-1 text-rose-300"
              :title="ev.notifyError || t('operator.alarms.notifyFailedTooltip')"
            >
              <MailWarning class="h-3.5 w-3.5" /> {{ t('operator.alarms.notifyFailed') }}
            </span>
            <span
              v-else-if="ev.notifiedAt"
              class="inline-flex items-center gap-1 text-emerald-300"
              :title="t('operator.alarms.notifySentAt', { time: formatTime(ev.notifiedAt) })"
            >
              <Mail class="h-3.5 w-3.5" /> {{ t('operator.alarms.notifySent') }}
            </span>
            <span v-else class="text-slate-500">-</span>
          </td>
          <td class="px-3.5 py-3 text-right">
            <div v-if="ev.acknowledgedAt" class="space-y-0.5 text-right">
              <span
                class="inline-flex max-w-[200px] items-center justify-end gap-1 text-[11px] font-medium text-emerald-300"
                :title="ackActorLabel(ev)"
              >
                <CheckCircle2 class="h-3.5 w-3.5 shrink-0" />
                <span class="truncate" :class="isDeletedAckActor(ev) ? 'italic text-slate-300' : ''">{{ ackActorLabel(ev) }}</span>
              </span>
              <p class="text-[10px] tabular-nums text-slate-500">{{ formatTime(ev.acknowledgedAt) }}</p>
              <p v-if="ev.ackNote" class="ml-auto max-w-[200px] truncate text-[11px] text-slate-300" :title="ev.ackNote">
                "{{ ev.ackNote }}"
              </p>
            </div>
            <button
              v-else-if="canAckEvent(ev)"
              type="button"
              class="inline-flex h-8 items-center gap-1 whitespace-nowrap rounded-lg border border-sky-500/40 bg-sky-500/15 px-2.5 text-[11px] font-medium text-sky-200 transition hover:bg-sky-500/25"
              @click="emit('ack', ev)"
            >
              <CheckCircle2 class="h-3.5 w-3.5" />
              {{ t('operator.alarms.acknowledge') }}
            </button>
            <span v-else class="text-[11px] text-slate-500">-</span>
          </td>
        </tr>
        <tr v-if="!loading && events.length === 0">
          <td :colspan="(isGlobal ? 7 : 6) + (showNotifyColumn ? 1 : 0)" class="px-4 py-10 text-center text-slate-500">
            <p>{{ t('operator.alarms.emptyMatches') }}</p>
            <button
              v-if="hasActiveFilters"
              type="button"
              class="mt-3 inline-flex h-8 items-center rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
              @click="emit('reset-filters')"
            >
              {{ t('operator.alarms.filters.reset') }}
            </button>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
  <TablePagination
    v-model:page="eventsPag.page.value"
    v-model:page-size="eventsPag.pageSize.value"
    :total-items="eventsPag.totalItems.value"
  />
</template>
