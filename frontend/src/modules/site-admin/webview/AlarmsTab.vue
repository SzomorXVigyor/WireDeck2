<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Edit3, Mail, Plus, Trash2 } from '@lucide/vue'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { AlarmRule, AlarmSeverity, RegisterMapping, WebviewDevice } from '../../../types/webview'
import { conditionSymbol } from '../../../components/webview/pickerTypes'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import ListRow from '../../../components/ListRow.vue'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'
import type { WebviewDeleteRequest } from './types'

const props = defineProps<{
  siteId: string
  isSubSite: boolean
  devices: WebviewDevice[]
  mappingMap: Record<string, RegisterMapping>
  alarmRules: AlarmRule[]
  hasMappings: boolean
  atLimit: boolean
  onReload?: () => void | Promise<void>
}>()

const emit = defineEmits<{
  'request-delete': [req: WebviewDeleteRequest]
}>()

const toast = useToastStore()
const { t } = useI18n()

const deviceFilter = ref('')
const deviceFilterOptions = computed<SelectOption<string>[]>(() => [
  { value: '', label: t('siteAdmin.webviewManage.deviceFilter.all') },
  ...props.devices.map((d) => ({ value: d.id, label: d.name })),
])

const filteredAlarmRules = computed(() => {
  if (!deviceFilter.value) return props.alarmRules
  return props.alarmRules.filter((r) => props.mappingMap[r.registerMappingId]?.deviceId === deviceFilter.value)
})

const alarmsPag = usePagination(() => filteredAlarmRules.value)

watch(deviceFilter, () => {
  alarmsPag.resetPage()
})
watch(
  () => props.siteId,
  () => {
    deviceFilter.value = ''
  },
)
watch(
  () => props.devices,
  (list) => {
    if (deviceFilter.value && !list.some((d) => d.id === deviceFilter.value)) {
      deviceFilter.value = ''
    }
  },
)

function alarmSeverityBadgeClass(sev: AlarmSeverity): string {
  switch (sev) {
    case 'CRITICAL':
      return 'text-rose-300'
    case 'WARNING':
      return 'text-amber-300'
    default:
      return 'text-sky-300'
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
  if (!r.isActive) return 'text-slate-400'
  switch (r.runtimeStatus) {
    case 'ACTIVE':
      return 'text-rose-200'
    case 'PENDING':
      return 'text-amber-200'
    default:
      return 'text-emerald-300'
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
    <div class="wd-list">
      <div v-if="!isSubSite || devices.length > 0" class="wd-toolbar">
        <div class="flex min-w-0 flex-1 flex-wrap items-center gap-2.5">
          <CustomSelect
            v-if="devices.length > 0"
            v-model="deviceFilter"
            :options="deviceFilterOptions"
            :aria-label="t('siteAdmin.webviewManage.deviceFilter.aria')"
            class="w-full sm:w-56"
          />
          <p v-if="!isSubSite" class="hidden min-w-0 flex-1 text-xs text-slate-400 xl:block">
            {{ t('siteAdmin.webviewManage.alarms.subtitle') }}
          </p>
        </div>
        <template v-if="!isSubSite">
          <RouterLink
            v-if="hasMappings && !atLimit"
            :to="`/sites/${siteId}/manage/webview/alarms/new`"
            class="ml-auto inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.alarms.addButton') }}
          </RouterLink>
          <button
            v-else
            type="button"
            disabled
            class="ml-auto inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 opacity-40 sm:h-9"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.alarms.addButton') }}
          </button>
        </template>
      </div>

      <!-- Phone / tablet rows (< xl) -->
      <div class="wd-rows xl:hidden">
        <ListRow v-for="r in alarmsPag.paginatedItems.value" :key="r.id" :title="r.name">
          <template #meta>
            <span class="truncate">{{ r.registerName || r.registerMappingId }}</span>
            <span class="shrink-0 font-mono text-slate-300">{{ conditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}</span>
          </template>
          <template #aside>
            <span class="wd-state shrink-0" :class="alarmRuntimeBadgeClass(r)">{{ alarmRuntimeLabel(r) }}</span>
          </template>
          <dl class="wd-facts">
            <div>
              <dt>{{ t('siteAdmin.webviewManage.alarms.table.register') }}</dt>
              <dd>{{ r.registerName || r.registerMappingId }}<template v-if="r.deviceName"> ({{ r.deviceName }})</template></dd>
            </div>
            <div>
              <dt>{{ t('siteAdmin.webviewManage.alarms.table.condition') }}</dt>
              <dd class="font-mono">
                {{ conditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}
                <span v-if="r.clearDeadband > 0" class="text-slate-400">
                  {{ t('siteAdmin.webviewManage.alarms.deadbandParen', { value: r.clearDeadband }) }}
                </span>
              </dd>
            </div>
            <div>
              <dt>{{ t('siteAdmin.webviewManage.alarms.table.holdPoll') }}</dt>
              <dd class="font-mono">{{ t('siteAdmin.webviewManage.alarms.holdPollDesktop', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}</dd>
            </div>
            <div>
              <dt>{{ t('siteAdmin.webviewManage.alarms.table.severity') }}</dt>
              <dd><span class="wd-state" :class="alarmSeverityBadgeClass(r.severity)">{{ alarmSeverityLabel(r.severity) }}</span></dd>
            </div>
            <div v-if="r.notifyEmails.length > 0">
              <dt>{{ t('siteAdmin.webviewManage.alarms.table.notify') }}</dt>
              <dd class="break-all">{{ r.notifyEmails.join(', ') }}</dd>
            </div>
          </dl>
          <template #actions>
            <RouterLink class="wd-sheet-btn" v-if="!isSubSite" :to="`/sites/${siteId}/manage/webview/alarms/${r.id}`">
              <Edit3 class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
            </RouterLink>
            <button type="button" class="wd-sheet-btn wd-sheet-btn-danger" @click="confirmDeleteAlarmRule(r)">
              <Trash2 class="h-4 w-4" aria-hidden="true" /> {{ t('common.actions.delete') }}
            </button>
          </template>
        </ListRow>
        <p v-if="filteredAlarmRules.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ deviceFilter ? t('siteAdmin.webviewManage.alarms.emptyFiltered') : t('siteAdmin.webviewManage.alarms.empty') }}
        </p>
      </div>

      <!-- Desktop Table (xl+) -->
      <div class="hidden overflow-x-auto xl:block">
        <table class="w-full text-left text-xs">
          <thead class="wd-band">
            <tr>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.rule') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.register') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.condition') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.holdPoll') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.severity') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.state') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.alarms.table.notify') }}</th>
              <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('siteAdmin.webviewManage.alarms.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="wd-rows">
            <tr v-for="r in alarmsPag.paginatedItems.value" :key="r.id">
              <td class="max-w-[200px] px-4 py-3 font-medium text-white">
                <span class="block truncate" :title="r.name">{{ r.name }}</span>
              </td>
              <td class="max-w-[200px] px-4 py-3 text-slate-300">
                <p class="truncate" :title="r.registerName || r.registerMappingId">{{ r.registerName || r.registerMappingId }}</p>
                <p v-if="r.deviceName" class="truncate text-[11px] text-slate-500" :title="r.deviceName">{{ r.deviceName }}</p>
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-200">
                <span>{{ conditionSymbol(r.condition) }} {{ r.threshold }}{{ r.unit ? ` ${r.unit}` : '' }}</span>
                <span v-if="r.clearDeadband > 0" class="block text-[10px] text-slate-400">
                  {{
                    t('siteAdmin.webviewManage.alarms.deadbandLabel', {
                      value: `${r.clearDeadband}${r.unit ? ` ${r.unit}` : ''}`,
                    })
                  }}
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                {{ t('siteAdmin.webviewManage.alarms.holdPollDesktop', { hold: r.holdSeconds, poll: r.pollIntervalSeconds }) }}
              </td>
              <td class="whitespace-nowrap px-4 py-3">
                <span
                  class="wd-state"
                  :class="alarmSeverityBadgeClass(r.severity)"
                >
                  {{ alarmSeverityLabel(r.severity) }}
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-3">
                <span
                  class="wd-state"
                  :class="alarmRuntimeBadgeClass(r)"
                >
                  {{ alarmRuntimeLabel(r) }}
                </span>
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-slate-300">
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
              <td class="whitespace-nowrap px-4 py-3 text-right">
                <div class="wd-actions">
                  <RouterLink
                    v-if="!isSubSite"
                    :to="`/sites/${siteId}/manage/webview/alarms/${r.id}`"
                    class="wd-act"
                  >
                    <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                  </RouterLink>
                  <button
                    type="button"
                    :aria-label="t('siteAdmin.webviewManage.alarms.deleteAria')"
                    class="wd-act wd-act-danger"
                    @click="confirmDeleteAlarmRule(r)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="filteredAlarmRules.length === 0">
              <td colspan="8" class="px-4 py-8 text-center text-slate-500">
                {{ deviceFilter ? t('siteAdmin.webviewManage.alarms.emptyFiltered') : t('siteAdmin.webviewManage.alarms.empty') }}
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
