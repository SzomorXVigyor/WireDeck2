<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { Database, Download, Edit3, Plus, Trash2 } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useToastStore } from '../../../stores/toast'
import type { HistoryEntry, RegisterMapping, WebviewDevice } from '../../../types/webview'
import { formatBytes } from '../../../utils/format'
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
  minHistoryPollSeconds?: number
  maxHistoryRetentionDays?: number
  onReload?: () => void | Promise<void>
}>()

const emit = defineEmits<{
  'open-import': [entity: 'history']
  'request-delete': [req: WebviewDeleteRequest]
}>()

const toast = useToastStore()
const { t } = useI18n()

const historyPag = usePagination(() => props.historyEntries)

const availableHistoryMappings = computed(() => {
  const used = new Set(props.historyEntries.map((e) => e.registerMappingId))
  return props.mappings.filter((m) => !used.has(m.id))
})

function formatPollInterval(sec: number): string {
  switch (sec) {
    case 5:
      return t('siteAdmin.webviewManage.options.poll5s')
    case 10:
      return t('siteAdmin.webviewManage.options.poll10s')
    case 15:
      return t('siteAdmin.webviewManage.options.poll15s')
    case 30:
      return t('siteAdmin.webviewManage.options.poll30s')
    case 60:
      return t('siteAdmin.webviewManage.options.poll1m')
    case 300:
      return t('siteAdmin.webviewManage.options.poll5m')
    case 900:
      return t('siteAdmin.webviewManage.options.poll15m')
    case 3600:
      return t('siteAdmin.webviewManage.options.poll1h')
    default:
      return t('siteAdmin.webviewManage.options.pollSecFallback', { sec })
  }
}

function formatRetention(days: number): string {
  switch (days) {
    case 1:
      return t('siteAdmin.webviewManage.options.retention1d')
    case 7:
      return t('siteAdmin.webviewManage.options.retention7d')
    case 30:
      return t('siteAdmin.webviewManage.options.retention30d')
    case 90:
      return t('siteAdmin.webviewManage.options.retention90d')
    case 365:
      return t('siteAdmin.webviewManage.options.retention365d')
    default:
      return t('siteAdmin.webviewManage.options.retentionDaysFallback', { days })
  }
}

const HIST_POLL_OPTIONS = computed<SelectOption<number>[]>(() => {
  const all: SelectOption<number>[] = [
    { value: 5, label: t('siteAdmin.webviewManage.options.poll5s') },
    { value: 10, label: t('siteAdmin.webviewManage.options.poll10s') },
    { value: 15, label: t('siteAdmin.webviewManage.options.poll15s') },
    { value: 30, label: t('siteAdmin.webviewManage.options.poll30s') },
    { value: 60, label: t('siteAdmin.webviewManage.options.poll1m') },
    { value: 300, label: t('siteAdmin.webviewManage.options.poll5m') },
    { value: 900, label: t('siteAdmin.webviewManage.options.poll15m') },
    { value: 3600, label: t('siteAdmin.webviewManage.options.poll1h') },
  ]
  const minPoll = props.minHistoryPollSeconds
  if (!minPoll) return all
  const filtered = all.filter((opt) => opt.value >= minPoll)
  if (filtered.length === 0) {
    return [{ value: minPoll, label: formatPollInterval(minPoll) }]
  }
  return filtered
})

const HIST_RETENTION_OPTIONS = computed<SelectOption<number>[]>(() => {
  const all: SelectOption<number>[] = [
    { value: 1, label: t('siteAdmin.webviewManage.options.retention1d') },
    { value: 7, label: t('siteAdmin.webviewManage.options.retention7d') },
    { value: 30, label: t('siteAdmin.webviewManage.options.retention30d') },
    { value: 90, label: t('siteAdmin.webviewManage.options.retention90d') },
    { value: 365, label: t('siteAdmin.webviewManage.options.retention365d') },
  ]
  const maxDays = props.maxHistoryRetentionDays
  if (!maxDays) return all
  const filtered = all.filter((opt) => opt.value <= maxDays)
  if (filtered.length === 0) {
    return [{ value: maxDays, label: formatRetention(maxDays) }]
  }
  return filtered
})

function registerKeyLabel(m: RegisterMapping): string {
  const dev = m.deviceId ? props.deviceMap[m.deviceId] : undefined
  const a = m.protocolAttributes
  const devPart = dev ? `${dev.name} (${dev.protocol})` : t('siteAdmin.webviewManage.devices.fallbackLabel')
  return `${devPart} / ${m.name} [unit=${a?.slaveAddress ?? 1} ${a?.functionCode ?? ''}@${a?.registerAddress ?? 0}]`
}

function registerMetaLabel(m: RegisterMapping): string {
  const dev = m.deviceId ? props.deviceMap[m.deviceId] : undefined
  const a = m.protocolAttributes
  const devPart = dev ? `${dev.name} (${dev.protocol})` : t('siteAdmin.webviewManage.devices.fallbackLabel')
  return `${devPart} | unit ${a?.slaveAddress ?? 1} ${a?.functionCode ?? ''}@${a?.registerAddress ?? 0}`
}

const histModalOpen = ref(false)
const editingHistId = ref<string | null>(null)
const histMappingId = ref('')
const histPollSec = ref(60)
const histRetentionDays = ref(30)
const histActive = ref(true)

// Estimates steady-state TimescaleDB storage (raw + 1m/1h continuous aggregates, compressed after 7 days)
// for a single archived register key given its poll interval and retention period.
const histStorageEstimate = computed(() => {
  const pollSec = Math.max(1, Number(histPollSec.value) || 60)
  const retentionDays = Math.max(1, Number(histRetentionDays.value) || 30)
  const compressAfterDays = 7

  const rawDays = Math.min(retentionDays, 30)
  const rawSamplesPerDay = 86400 / pollSec
  const rawUncompDays = Math.min(rawDays, compressAfterDays)
  const rawCompDays = Math.max(0, rawDays - compressAfterDays)
  const rawBytes = Math.round(rawSamplesPerDay * (rawUncompDays * 170 + rawCompDays * 14))

  const agg1mPerDay = 86400 / Math.max(pollSec, 60)
  const agg1hPerDay = 86400 / Math.max(pollSec, 3600)
  const aggUncompDays = Math.min(retentionDays, compressAfterDays)
  const aggCompDays = Math.max(0, retentionDays - compressAfterDays)
  const aggBytes = Math.round(
    (agg1mPerDay + agg1hPerDay) * (aggUncompDays * 240 + aggCompDays * 22),
  )

  return {
    samplesPerDay: Math.round(rawSamplesPerDay),
    rawDays,
    rawBytes,
    aggBytes,
    totalBytes: rawBytes + aggBytes,
  }
})

function openCreateHistoryEntry() {
  editingHistId.value = null
  histMappingId.value = availableHistoryMappings.value[0]?.id || ''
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
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="min-w-0">
        <h2 class="text-sm font-semibold text-white">{{ t('siteAdmin.webviewManage.history.title') }}</h2>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('siteAdmin.webviewManage.history.subtitle') }}
        </p>
      </div>
      <div class="flex shrink-0 flex-wrap items-center gap-2 self-start sm:self-auto">
        <button
          v-if="isSubSite"
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3.5 text-xs font-semibold text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
          @click="emit('open-import', 'history')"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
        </button>
        <button
          type="button"
          :disabled="availableHistoryMappings.length === 0"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
          @click="openCreateHistoryEntry"
        >
          <Plus class="h-4 w-4" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.history.addKeyButton') }}
        </button>
      </div>
    </div>

    <div class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
      <!-- Mobile / Tablet Cards (< lg) -->
      <div class="divide-y divide-slate-800/70 lg:hidden">
        <div v-for="he in historyPag.paginatedItems.value" :key="he.id" class="space-y-2.5 p-4 text-xs">
          <div class="flex items-start justify-between gap-2">
            <div class="min-w-0">
              <p class="truncate text-sm font-semibold text-white">
                {{ mappingMap[he.registerMappingId]?.name || he.registerMappingId }}
              </p>
              <p v-if="mappingMap[he.registerMappingId]" class="mt-0.5 break-words font-mono text-[11px] text-slate-400">
                {{ registerMetaLabel(mappingMap[he.registerMappingId]) }}
              </p>
            </div>
            <StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
          </div>
          <div class="flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-slate-400">
            <span>{{ t('siteAdmin.webviewManage.history.pollPrefix', { value: formatPollInterval(he.pollIntervalSeconds) }) }}</span>
            <span aria-hidden="true">|</span>
            <span>{{ t('siteAdmin.webviewManage.history.keepPrefix', { value: formatRetention(he.retentionDays) }) }}</span>
          </div>
          <div class="flex items-center gap-2 pt-0.5">
            <button
              type="button"
              class="inline-flex h-10 flex-1 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 sm:h-9 sm:flex-initial"
              @click="openEditHistoryEntry(he)"
            >
              <Edit3 class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
            </button>
            <button
              type="button"
              :aria-label="t('siteAdmin.webviewManage.history.removeAria')"
              class="inline-flex h-10 w-10 items-center justify-center rounded-lg border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20 sm:h-9 sm:w-9"
              @click="confirmDeleteHistoryEntry(he)"
            >
              <Trash2 class="h-4 w-4 sm:h-3.5 sm:w-3.5" />
            </button>
          </div>
        </div>
        <div v-if="historyEntries.length === 0" class="px-4 py-8 text-center text-xs text-slate-500">
          {{ t('siteAdmin.webviewManage.history.empty') }}
        </div>
      </div>

      <!-- Desktop Table (lg+) -->
      <div class="hidden overflow-x-auto lg:block">
        <table class="w-full text-left text-xs">
          <thead class="border-b border-slate-800 text-slate-400">
            <tr>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.registerKey') }}</th>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.pollInterval') }}</th>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.retention') }}</th>
              <th class="whitespace-nowrap px-4 py-3 font-medium">{{ t('siteAdmin.webviewManage.history.table.status') }}</th>
              <th class="whitespace-nowrap px-4 py-3 text-right font-medium">{{ t('siteAdmin.webviewManage.history.table.actions') }}</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-800/70">
            <tr v-for="he in historyPag.paginatedItems.value" :key="he.id" class="hover:bg-slate-800/30">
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
                <StatusBadge :status="he.isActive ? 'ACTIVE' : 'DISABLED'" size="sm" />
              </td>
              <td class="whitespace-nowrap px-4 py-3 text-right">
                <div class="inline-flex items-center justify-end gap-1.5">
                  <button
                    type="button"
                    class="inline-flex h-7 items-center gap-1 rounded border border-slate-700 bg-slate-800 px-2.5 text-[11px] text-slate-200 transition hover:bg-slate-700"
                    @click="openEditHistoryEntry(he)"
                  >
                    <Edit3 class="h-3 w-3" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.edit') }}
                  </button>
                  <button
                    type="button"
                    :aria-label="t('siteAdmin.webviewManage.history.removeAria')"
                    class="inline-flex h-7 w-7 items-center justify-center rounded border border-rose-500/30 bg-rose-500/10 text-rose-300 transition hover:bg-rose-500/20"
                    @click="confirmDeleteHistoryEntry(he)"
                  >
                    <Trash2 class="h-3.5 w-3.5" />
                  </button>
                </div>
              </td>
            </tr>
            <tr v-if="historyEntries.length === 0">
              <td colspan="5" class="px-4 py-8 text-center text-slate-500">{{ t('siteAdmin.webviewManage.history.empty') }}</td>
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

          <div class="space-y-1.5">
            <div class="flex items-center justify-between gap-2 rounded-lg border border-slate-800 bg-slate-950/70 px-3.5 py-2.5 text-xs">
              <span class="inline-flex items-center gap-1.5 text-slate-400">
                <Database class="h-3.5 w-3.5 shrink-0 text-sky-400" aria-hidden="true" />
                {{ t('siteAdmin.webviewManage.history.modal.estimatedStorage') }}
              </span>
              <span class="shrink-0 font-mono text-sm font-semibold tabular-nums text-white">
                ~{{ formatBytes(histStorageEstimate.totalBytes) }}
              </span>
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
          </div>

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
