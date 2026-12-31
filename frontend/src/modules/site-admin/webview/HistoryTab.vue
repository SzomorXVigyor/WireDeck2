<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { Edit3, Plus, Trash2 } from '@lucide/vue'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { HistoryEntry, RegisterMapping, WebviewDevice } from '../../../types/webview'
import { formatPollInterval, formatRetention, POLL_INTERVALS, RETENTION_DAYS } from '../../../utils/format'
import ListRow from '../../../components/ListRow.vue'
import BaseModal from '../../../components/BaseModal.vue'
import CustomSelect, { type SelectOption } from '../../../components/CustomSelect.vue'
import RegisterPicker from '../../../components/RegisterPicker.vue'
import StatusBadge from '../../../components/StatusBadge.vue'
import TablePagination from '../../../components/TablePagination.vue'
import { usePagination } from '../../../composables/usePagination'
import type { WebviewDeleteRequest } from './types'

const props = defineProps<{
  siteId: string
  isSubSite: boolean
  devices: WebviewDevice[]
  mappings: RegisterMapping[]
  historyEntries: HistoryEntry[]
  deviceMap: Record<string, WebviewDevice>
  mappingMap: Record<string, RegisterMapping>
  maxHistoryPerDevice?: number
  minHistoryPollSeconds?: number
  maxHistoryRetentionDays?: number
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

const filteredHistoryEntries = computed(() => {
  if (!deviceFilter.value) return props.historyEntries
  return props.historyEntries.filter((he) => props.mappingMap[he.registerMappingId]?.deviceId === deviceFilter.value)
})

const historyPag = usePagination(() => filteredHistoryEntries.value)

watch(deviceFilter, () => {
  historyPag.resetPage()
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

const DEFAULT_MAX_HISTORY_PER_DEVICE = 20

const effectiveMaxHistoryPerDevice = computed(() =>
  props.maxHistoryPerDevice !== undefined ? props.maxHistoryPerDevice : DEFAULT_MAX_HISTORY_PER_DEVICE,
)

const historyCountByDevice = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {}
  for (const he of props.historyEntries) {
    const devId = props.mappingMap[he.registerMappingId]?.deviceId
    if (devId) {
      counts[devId] = (counts[devId] ?? 0) + 1
    }
  }
  return counts
})

const filteredDeviceHistoryUsed = computed(() =>
  deviceFilter.value ? (historyCountByDevice.value[deviceFilter.value] ?? 0) : props.historyEntries.length,
)

const totalHistoryCapacity = computed(() => props.devices.length * effectiveMaxHistoryPerDevice.value)

const isFilteredDeviceFull = computed(
  () => Boolean(deviceFilter.value) && filteredDeviceHistoryUsed.value >= effectiveMaxHistoryPerDevice.value,
)

const isHistoryLimitReached = computed(() => {
  const limit = effectiveMaxHistoryPerDevice.value
  if (deviceFilter.value) {
    return filteredDeviceHistoryUsed.value >= limit
  }
  if (props.devices.length === 0) return false
  return limit === 0 || props.devices.every((d) => (historyCountByDevice.value[d.id] ?? 0) >= limit)
})

const availableHistoryMappings = computed(() => {
  const used = new Set(props.historyEntries.map((e) => e.registerMappingId))
  const limit = effectiveMaxHistoryPerDevice.value
  return props.mappings.filter((m) => {
    if (used.has(m.id)) return false
    if (!m.deviceId) return true
    return (historyCountByDevice.value[m.deviceId] ?? 0) < limit
  })
})

const HIST_POLL_OPTIONS = computed<SelectOption<number>[]>(() => {
  const min = props.minHistoryPollSeconds || 0
  const allowed = POLL_INTERVALS.filter((sec) => sec >= min)
  return (allowed.length > 0 ? allowed : [min]).map((value) => ({ value, label: formatPollInterval(value) }))
})

const HIST_RETENTION_OPTIONS = computed<SelectOption<number>[]>(() => {
  const max = props.maxHistoryRetentionDays || Infinity
  const allowed = RETENTION_DAYS.filter((days) => days <= max)
  return (allowed.length > 0 ? allowed : [max]).map((value) => ({ value, label: formatRetention(value) }))
})

function registerKeyLabel(m: RegisterMapping): string {
  const dev = m.deviceId ? props.deviceMap[m.deviceId] : undefined
  const a = m.protocolAttributes
  const devPart = dev ? `${dev.name} (${dev.protocol})` : t('siteAdmin.webviewManage.devices.fallbackLabel')
  return `${devPart} / ${m.name} [${t('siteAdmin.webviewManage.registers.unitTag', { id: a?.slaveAddress ?? 1 })} ${a?.functionCode ?? ''}@${a?.registerAddress ?? 0}]`
}

function registerMetaLabel(m: RegisterMapping): string {
  const dev = m.deviceId ? props.deviceMap[m.deviceId] : undefined
  const a = m.protocolAttributes
  const devPart = dev ? `${dev.name} (${dev.protocol})` : t('siteAdmin.webviewManage.devices.fallbackLabel')
  return `${devPart} | ${t('siteAdmin.webviewManage.registers.unitTag', { id: a?.slaveAddress ?? 1 })} ${a?.functionCode ?? ''}@${a?.registerAddress ?? 0}`
}

const histModalOpen = ref(false)
const editingHistId = ref<string | null>(null)
const histMappingId = ref('')
const histPollSec = ref(60)
const histRetentionDays = ref(30)
const histActive = ref(true)

function openCreateHistoryEntry() {
  editingHistId.value = null
  const preferredMapping = deviceFilter.value
    ? availableHistoryMappings.value.find((m) => m.deviceId === deviceFilter.value)
    : undefined
  histMappingId.value = preferredMapping?.id || availableHistoryMappings.value[0]?.id || ''
  const minPoll = props.minHistoryPollSeconds ?? 1
  const maxDays = props.maxHistoryRetentionDays ?? 365
  const pollOpts = HIST_POLL_OPTIONS.value
  const defaultPoll = pollOpts.find((o) => o.value >= Math.max(60, minPoll))?.value ?? pollOpts[0]?.value ?? Math.max(60, minPoll)
  const retOpts = HIST_RETENTION_OPTIONS.value
  const defaultRet =
    retOpts.find((o) => o.value === Math.min(30, maxDays))?.value ??
    retOpts[retOpts.length - 1]?.value ??
    Math.min(30, maxDays)
  histPollSec.value = defaultPoll
  histRetentionDays.value = defaultRet
  histActive.value = true
  histModalOpen.value = true
}

function openEditHistoryEntry(he: HistoryEntry) {
  editingHistId.value = he.id
  histMappingId.value = he.registerMappingId
  histPollSec.value = he.pollIntervalSeconds
  histRetentionDays.value = he.retentionDays
  histActive.value = he.isActive
  histModalOpen.value = true
}

async function saveHistoryEntry() {
  try {
    if (editingHistId.value) {
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/history-entries/${editingHistId.value}`, {
        method: 'PATCH',
        body: JSON.stringify({
          pollIntervalSeconds: Number(histPollSec.value),
          retentionDays: Number(histRetentionDays.value),
          isActive: histActive.value,
        }),
      })
      toast.success(t('siteAdmin.webviewManage.history.toasts.updated'))
    } else {
      if (!histMappingId.value) {
        toast.error(
          t('siteAdmin.webviewManage.history.modal.selectRegisterError'),
          t('siteAdmin.members.validationErrorTitle'),
        )
        return
      }
      await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/history-entries`, {
        method: 'POST',
        body: JSON.stringify({
          registerMappingId: histMappingId.value,
          pollIntervalSeconds: Number(histPollSec.value),
          retentionDays: Number(histRetentionDays.value),
        }),
      })
      toast.success(t('siteAdmin.webviewManage.history.toasts.added'))
    }
    histModalOpen.value = false
    void props.onReload?.()
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.history.toasts.saveFailed'))
  }
}

function confirmDeleteHistoryEntry(he: HistoryEntry) {
  const m = props.mappingMap[he.registerMappingId]
  const title = props.isSubSite
    ? t('siteAdmin.webviewManage.history.deleteModal.subSiteTitle')
    : t('siteAdmin.webviewManage.history.deleteModal.siteTitle')
  const description = props.isSubSite
    ? t('siteAdmin.webviewManage.history.deleteModal.subSiteDesc')
    : t('siteAdmin.webviewManage.history.deleteModal.siteDesc')
  emit('request-delete', {
    title,
    itemName: m ? registerKeyLabel(m) : he.registerMappingId,
    description,
    onConfirm: async () => {
      try {
        await apiRequest(`/api/v1/webview/sites/${props.siteId}/operator/history-entries/${he.id}`, { method: 'DELETE' })
        toast.success(
          props.isSubSite
            ? t('siteAdmin.webviewManage.history.toasts.removedSubSite')
            : t('siteAdmin.webviewManage.history.toasts.removed'),
        )
        void props.onReload?.()
      } catch (err) {
        toast.error(err, t('siteAdmin.webviewManage.history.toasts.removeFailed'))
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
            {{ t('siteAdmin.webviewManage.history.subtitle') }}
          </p>
        </div>
        <div v-if="!isSubSite" class="flex w-full shrink-0 flex-wrap items-center justify-between gap-2 sm:w-auto sm:justify-end">
          <span
            v-if="devices.length > 0"
            class="font-mono text-xs tabular-nums"
            :class="isHistoryLimitReached ? 'text-amber-200' : 'text-slate-400'"
          >
            {{
              deviceFilter
                ? t('siteAdmin.webviewManage.history.limitBadgeDevice', {
                    used: filteredDeviceHistoryUsed,
                    max: effectiveMaxHistoryPerDevice,
                  })
                : t('siteAdmin.webviewManage.history.limitBadgeAll', {
                    used: historyEntries.length,
                    max: totalHistoryCapacity,
                    perDevice: effectiveMaxHistoryPerDevice,
                  })
            }}
          </span>
          <button
            type="button"
            :disabled="availableHistoryMappings.length === 0 || isFilteredDeviceFull"
            class="ml-auto inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:ml-0 sm:h-9"
            @click="openCreateHistoryEntry"
          >
            <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.history.addKeyButton') }}
          </button>
        </div>
      </div>

      <!-- Phone / tablet rows (< lg) -->
      <div class="wd-rows lg:hidden">
        <ListRow v-for="he in historyPag.paginatedItems.value" :key="he.id" :title="mappingMap[he.registerMappingId]?.name || he.registerMappingId">
          <template #meta>
            <span class="truncate">{{ t('siteAdmin.webviewManage.history.pollPrefix', { value: formatPollInterval(he.pollIntervalSeconds) }) }}</span>
            <span class="truncate">{{ t('siteAdmin.webviewManage.history.keepPrefix', { value: formatRetention(he.retentionDays) }) }}</span>
          </template>
          <template #aside>
            <StatusBadge v-if="!he.isActive" status="DISABLED" />
          </template>
          <dl class="wd-facts">
            <div v-if="mappingMap[he.registerMappingId]">
              <dt>{{ t('siteAdmin.webviewManage.history.table.registerKey') }}</dt>
              <dd class="font-mono text-xs">{{ registerMetaLabel(mappingMap[he.registerMappingId]) }}</dd>
            </div>
            <div>
              <dt>{{ t('siteAdmin.webviewManage.history.table.pollInterval') }}</dt>
              <dd>{{ formatPollInterval(he.pollIntervalSeconds) }}</dd>
            </div>
            <div>
              <dt>{{ t('siteAdmin.webviewManage.history.table.retention') }}</dt>
              <dd>{{ formatRetention(he.retentionDays) }}</dd>
            </div>
            <div>
              <dt>{{ t('siteAdmin.webviewManage.history.table.status') }}</dt>
              <dd><StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" /></dd>
            </div>
          </dl>
          <template #actions>
            <button type="button" class="wd-sheet-btn" v-if="!isSubSite" @click="openEditHistoryEntry(he)">
              <Edit3 class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
            </button>
            <button type="button" class="wd-sheet-btn wd-sheet-btn-danger" @click="confirmDeleteHistoryEntry(he)">
              <Trash2 class="h-4 w-4" aria-hidden="true" /> {{ t('common.actions.delete') }}
            </button>
          </template>
        </ListRow>
        <p v-if="filteredHistoryEntries.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ deviceFilter ? t('siteAdmin.webviewManage.history.emptyFiltered') : t('siteAdmin.webviewManage.history.empty') }}
        </p>
      </div>

      <!-- Desktop Table (lg+) -->
      <div class="hidden overflow-x-auto lg:block">
        <table class="w-full text-left text-xs">
          <thead class="wd-band">
            <tr>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.history.table.registerKey') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.history.table.pollInterval') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.history.table.retention') }}</th>
              <th class="whitespace-nowrap px-4 py-2 font-medium">{{ t('siteAdmin.webviewManage.history.table.status') }}</th>
              <th class="whitespace-nowrap px-4 py-2 text-right font-medium">{{ t('siteAdmin.webviewManage.history.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="wd-rows">
            <tr v-for="he in historyPag.paginatedItems.value" :key="he.id">
              <td class="max-w-[360px] px-4 py-3">
                <p class="truncate font-medium text-white" :title="mappingMap[he.registerMappingId]?.name || he.registerMappingId">
                  {{ mappingMap[he.registerMappingId]?.name || he.registerMappingId }}
                </p>
                <p
                  v-if="mappingMap[he.registerMappingId]"
                  class="truncate font-mono text-[11px] text-slate-400"
                  :title="registerMetaLabel(mappingMap[he.registerMappingId])"
                >
                  {{ registerMetaLabel(mappingMap[he.registerMappingId]) }}
                </p>
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                {{ formatPollInterval(he.pollIntervalSeconds) }}
              </td>
              <td class="whitespace-nowrap px-4 py-3 font-mono text-slate-300">
                {{ formatRetention(he.retentionDays) }}
              </td>
              <td class="whitespace-nowrap px-4 py-3">
                <StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" />
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right">
                <div class="wd-actions">
                  <button
                    v-if="!isSubSite"
                    type="button"
                    class="wd-act"
                    @click="openEditHistoryEntry(he)"
                  >
                    <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                  </button>
                  <button
                    type="button"
                    :aria-label="t('siteAdmin.webviewManage.history.removeAria')"
                    class="wd-act wd-act-danger"
                    @click="confirmDeleteHistoryEntry(he)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="filteredHistoryEntries.length === 0">
              <td colspan="5" class="px-4 py-8 text-center text-slate-500">
                {{ deviceFilter ? t('siteAdmin.webviewManage.history.emptyFiltered') : t('siteAdmin.webviewManage.history.empty') }}
              </td>
            </tr>
          </tbody>
        </table>
      </div>
      <TablePagination
        v-model:page="historyPag.page.value"
        v-model:page-size="historyPag.pageSize.value"
        :total-items="historyPag.totalItems.value"
      />
    </div>

    <!-- MODAL: ADD / EDIT HISTORY KEY -->
    <BaseModal
      :open="histModalOpen"
      :title="editingHistId ? t('siteAdmin.webviewManage.history.modal.editTitle') : t('siteAdmin.webviewManage.history.modal.addTitle')"
      max-width="lg"
      @close="histModalOpen = false"
    >
      <form class="flex min-h-0 flex-1 flex-col" @submit.prevent="saveHistoryEntry">
        <div class="min-h-0 flex-1 space-y-4 overflow-y-auto px-5 py-4">
          <RegisterPicker
            v-if="!editingHistId"
            v-model="histMappingId"
            :devices="devices"
            :mappings="availableHistoryMappings"
            :register-label="t('siteAdmin.webviewManage.history.modal.registerKeyLabel')"
            :placeholder="t('siteAdmin.webviewManage.history.modal.searchPlaceholder')"
          />
          <div v-else class="rounded-lg border border-slate-800 bg-slate-950/60 px-3 py-2.5">
            <p class="text-[11px] text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.registerKeyLabel') }}</p>
            <p class="mt-0.5 break-words font-mono text-xs text-slate-200">
              {{ mappingMap[histMappingId] ? registerKeyLabel(mappingMap[histMappingId]) : histMappingId }}
            </p>
          </div>

          <div class="grid items-end gap-3 sm:grid-cols-2">
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.pollIntervalLabel') }}</label>
              <CustomSelect
                v-model="histPollSec"
                :options="HIST_POLL_OPTIONS"
                :aria-label="t('siteAdmin.webviewManage.history.modal.pollIntervalAria')"
                trigger-class="min-h-[40px] sm:min-h-[36px]"
              />
            </div>
            <div>
              <label class="mb-1 block text-xs text-slate-400">{{ t('siteAdmin.webviewManage.history.modal.retentionLabel') }}</label>
              <CustomSelect
                v-model="histRetentionDays"
                :options="HIST_RETENTION_OPTIONS"
                :aria-label="t('siteAdmin.webviewManage.history.modal.retentionAria')"
                trigger-class="min-h-[40px] sm:min-h-[36px]"
              />
            </div>
          </div>

          <p class="px-0.5 text-[11px] leading-relaxed text-slate-500">
            <template v-if="histRetentionDays > 30 && histPollSec < 60">
              {{
                t('siteAdmin.webviewManage.history.modal.resolutionReduced', {
                  poll: formatPollInterval(histPollSec),
                  retention: formatRetention(histRetentionDays),
                })
              }}
            </template>
            <template v-else>
              {{
                t('siteAdmin.webviewManage.history.modal.resolutionFull', {
                  poll: formatPollInterval(histPollSec),
                  retention: formatRetention(histRetentionDays),
                })
              }}
            </template>
          </p>

          <label v-if="editingHistId" class="inline-flex min-h-[36px] items-center gap-2 text-xs text-slate-300 sm:min-h-0">
            <input v-model="histActive" type="checkbox" /> {{ t('siteAdmin.webviewManage.active') }}
          </label>
        </div>

        <div class="flex shrink-0 justify-end gap-2 border-t border-slate-800 px-5 py-3.5">
          <button
            type="button"
            class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 sm:h-9"
            @click="histModalOpen = false"
          >
            {{ t('common.actions.cancel') }}
          </button>
          <button
            type="submit"
            :disabled="!editingHistId && !histMappingId"
            class="inline-flex h-10 items-center justify-center rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
          >
            {{ editingHistId ? t('siteAdmin.webviewManage.saveChanges') : t('siteAdmin.webviewManage.history.addKeyButton') }}
          </button>
        </div>
      </form>
    </BaseModal>
  </div>
</template>
