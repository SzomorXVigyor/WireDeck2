<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { Download, Edit3, Mail, Plus, Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { AlarmCondition, AlarmRule, AlarmSeverity } from '../../../types/webview'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'
import type { WebviewDeleteRequest } from './types'

const props = defineProps<{
  siteId: string
  isSubSite: boolean
  alarmRules: AlarmRule[]
  hasMappings: boolean
  onReload?: () => void | Promise<void>
}>()

const emit = defineEmits<{
  'open-import': [entity: 'alarms']
  'request-delete': [req: WebviewDeleteRequest]
}>()

const toast = useToastStore()
const { t } = useI18n()

const alarmsPag = usePagination(() => props.alarmRules)

function alarmConditionSymbol(c: AlarmCondition): string {
  switch (c) {
    case 'GT':
      return '>'
    case 'GTE':
      return '>='
    case 'LT':
      return '<'
    case 'LTE':
      return '<='
    case 'EQ':
      return '=='
    case 'NEQ':
      return '!='
    default:
      return c
  }
}

function alarmSeverityBadgeClass(sev: AlarmSeverity): string {
  switch (sev) {
    case 'CRITICAL':
      return 'border-rose-500/40 bg-rose-500/15 text-rose-300'
    case 'WARNING':
      return 'border-amber-500/40 bg-amber-500/15 text-amber-300'
    default:
      return 'border-sky-500/40 bg-sky-500/15 text-sky-300'
  }
}

function alarmRuntimeLabel(r: AlarmRule): string {
  const key = r.isActive ? r.runtimeStatus : 'PAUSED'
  if (key === 'ACTIVE' || key === 'PENDING' || key === 'NORMAL' || key === 'PAUSED') {
    return t(`siteAdmin.webviewManage.alarms.runtime.${key}`)
  }
  return key
}

function alarmSeverityLabel(sev: AlarmSeverity): string {
  return t(`operator.alarms.severity.${sev}`)
}

function alarmRuntimeBadgeClass(r: AlarmRule): string {
  if (!r.isActive) return 'border-slate-700 bg-slate-800/80 text-slate-400'
  switch (r.runtimeStatus) {
    case 'ACTIVE':
      return 'border-rose-500/40 bg-rose-500/20 text-rose-200'
    case 'PENDING':
      return 'border-amber-500/40 bg-amber-500/20 text-amber-200'
    default:
      return 'border-emerald-500/30 bg-emerald-500/15 text-emerald-300'
  }
}

function confirmDeleteAlarmRule(r: AlarmRule) {
  const title = props.isSubSite
    ? t('siteAdmin.webviewManage.alarms.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.alarms.deleteModal.siteTitle')
  const description = props.isSubSite
    ? t('siteAdmin.webviewManage.alarms.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.alarms.deleteModal.siteDesc')
  emit('request-delete', {
    title,
    itemName: r.name,
    description,
    onConfirm: async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/alarm-rules/${r.id}`, { method: 'DELETE' })
        toast.success(
          props.isSubSite
            ? t('siteAdmin.webviewManage.alarms.toasts.removedSubSite', { name: r.name })
            : t('siteAdmin.webviewManage.alarms.toasts.deleted', { name: r.name }),
        )
        void props.onReload?.()
      } catch (err) {
        toast.error(
          err,
          props.isSubSite
            ? t('siteAdmin.webviewManage.alarms.toasts.removeFailed')
            : t('siteAdmin.webviewManage.alarms.toasts.deleteFailed'),
        )
      }
    },
  })
}
</script>

<template>
  <div class="space-y-4">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="min-w-0">
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.alarms.title') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.webviewManage.alarms.subtitle') }}
        </p>
      </div>
      <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
        <button
          v-if="isSubSite"
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
          @click="emit('open-import', 'alarms')"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
        </button>
        <RouterLink
          v-if="hasMappings"
          :to="`/sites/${siteId}/manage/webview/alarms/new`"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
        >
          <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.alarms.addButton') }}
        </RouterLink>
        <button
          v-else
          type="button"
          disabled
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 opacity-40 sm:h-9"
        >
          <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.alarms.addButton') }}
        </button>
      </div>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile / Tablet Cards (< xl) -->
      <div class="divide-y divide-slate-800/70 xl:hidden">
        <div v-for="r in alarmsPag.paginatedItems.value" :key="r.id" class="p-4 text-xs">
          <div class="flex flex-col gap-3 md:flex-row md:items-center md:justify-between md:gap-4">
            <div class="min-w-0 flex-1 space-y-2">
              <div class="flex items-start justify-between gap-2">
                <div class="min-w-0">
                  <p class="truncate text-sm font-semibold text-white" :title="r.name">{{ r.name }}</p>
                  <p class="truncate text-[11px] text-slate-400">
                    {{ r.registerName || r.registerMappingId }}
                    <span v-if="r.deviceName"> ({{ r.deviceName }})</span>
                  </p>
                </div>
                <span
                  class="shrink-0 rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                  :class="alarmSeverityBadgeClass(r.severity)"
                >
                  {{ alarmSeverityLabel(r.severity) }}
                </span>
              </div>

              <div class="flex flex-wrap items-center gap-2">
                <span
                  class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                  :class="alarmRuntimeBadgeClass(r)"
                >
                  {{ alarmRuntimeLabel(r) }}
                </span>
                <span class="font-mono text-[11px] text-slate-200">
                  {{ alarmConditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}
                </span>
                <span v-if="r.clearDeadband > 0" class="font-mono text-[10px] text-slate-400">
                  {{ t('siteAdmin.webviewManage.alarms.deadbandParen', { value: r.clearDeadband }) }}
                </span>
              </div>

              <div class="flex flex-wrap items-center justify-between gap-2 text-[11px] text-slate-400">
                <span class="font-mono">
                  {{ t('siteAdmin.webviewManage.alarms.holdPollMobile', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}
                </span>
                <span v-if="r.notifyEmails.length > 0" class="inline-flex items-center gap-1 text-sky-300">
                  <Mail class="h-3.5 w-3.5" aria-hidden="true" /> {{ r.notifyEmails.length }}
                </span>
              </div>
            </div>

            <div class="flex shrink-0 items-center gap-2">
              <RouterLink
                :to="`/sites/${siteId}/manage/webview/alarms/${r.id}`"
                class="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 md:h-8 md:flex-initial"
              >
                <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
              </RouterLink>
              <button
                type="button"
                :aria-label="t('siteAdmin.webviewManage.alarms.deleteAria')"
                class="inline-flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 md:h-8 md:w-8"
                @click="confirmDeleteAlarmRule(r)"
              >
                <Trash2 class="h-4 w-4 md:h-3.5 md:w-3.5" />
              </button>
            </div>
          </div>
        </div>
        <div v-if="alarmRules.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ t('siteAdmin.webviewManage.alarms.empty') }}
        </div>
      </div>

      <!-- Desktop Table (xl+) -->
      <div class="hidden overflow-x-auto xl:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.rule') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.register') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.condition') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.holdPoll') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.severity') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.state') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.notify') }}</th>
              <th class="whitespace-nowrap px-3.5 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.alarms.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="r in alarmsPag.paginatedItems.value" :key="r.id" class="hover:bg-slate-800/30">
              <td class="max-w-[200px] px-3.5 py-3 font-medium text-white">
                <span class="block truncate" :title="r.name">{{ r.name }}</span>
              </td>
              <td class="max-w-[200px] px-3.5 py-3 text-slate-300">
                <p class="truncate" :title="r.registerName || r.registerMappingId">{{ r.registerName || r.registerMappingId }}</p>
                <p v-if="r.deviceName" class="truncate text-[11px] text-slate-500" :title="r.deviceName">{{ r.deviceName }}</p>
              </td>
              <td class="whitespace-nowrap px-3.5 py-3 font-mono text-slate-200">
                <span>{{ alarmConditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}</span>
                <span v-if="r.clearDeadband > 0" class="block text-[10px] text-slate-400">
                  {{
                    t('siteAdmin.webviewManage.alarms.deadbandLabel', {
                      value: `${r.clearDeadband}${r.unit ? ` ${r.unit}` : ''}`,
                    })
                  }}
                </span>
              </td>
              <td class="whitespace-nowrap px-3.5 py-3 font-mono text-slate-300">
                {{ t('siteAdmin.webviewManage.alarms.holdPollDesktop', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}
              </td>
              <td class="whitespace-nowrap px-3.5 py-3">
                <span
                  class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                  :class="alarmSeverityBadgeClass(r.severity)"
                >
                  {{ alarmSeverityLabel(r.severity) }}
                </span>
              </td>
              <td class="whitespace-nowrap px-3.5 py-3">
                <span
                  class="inline-flex items-center rounded-full border px-2 py-0.5 text-[10px] font-semibold uppercase"
                  :class="alarmRuntimeBadgeClass(r)"
                >
                  {{ alarmRuntimeLabel(r) }}
                </span>
              </td>
              <td class="whitespace-nowrap px-3.5 py-3 text-slate-300">
                <span
                  v-if="r.notifyEmails.length > 0"
                  class="inline-flex items-center gap-1 text-[11px]"
                  :title="r.notifyEmails.join(', ')"
                >
                  <Mail class="h-3.5 w-3.5 text-sky-400" aria-hidden="true" />
                  {{ r.notifyEmails.length }}
                </span>
                <span v-else class="text-slate-500">-</span>
              </td>
              <td class="whitespace-nowrap px-3.5 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <RouterLink
                    :to="`/sites/${siteId}/manage/webview/alarms/${r.id}`"
                    class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                  >
                    <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                  </RouterLink>
                  <button
                    type="button"
                    :aria-label="t('siteAdmin.webviewManage.alarms.deleteAria')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
                    @click="confirmDeleteAlarmRule(r)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="alarmRules.length === 0">
              <td colspan="8" class="px-4 py-8 text-center text-slate-500">
                {{ t('siteAdmin.webviewManage.alarms.empty') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="alarmsPag.page.value"
        v-model:page-size="alarmsPag.pageSize.value"
        :total-items="alarmsPag.totalItems.value"
      />
    </div>
  </div>
</template>
