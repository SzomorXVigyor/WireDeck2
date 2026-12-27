<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, CheckSquare, Download, Search, Square, X } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { PortalImportResult, PortalImportableResponse } from '../../types/webview'
import BaseModal from '../BaseModal.vue'
import CustomSelect, { type SelectOption } from '../CustomSelect.vue'

export type ImportEntityType = 'devices' | 'mappings' | 'dashboards' | 'history' | 'alarms'

const TAB_KEYS: ImportEntityType[] = ['devices', 'mappings', 'dashboards', 'history', 'alarms']

const props = defineProps<{
  open: boolean
  siteId: string
  initialTab?: ImportEntityType
  onImported?: () => void | Promise<void>
}>()

const emit = defineEmits<{
  close: []
}>()

const toast = useToastStore()
const { t } = useI18n()

const activeTab = ref<ImportEntityType>('devices')
const loading = ref(false)
const submitting = ref(false)
const loadError = ref<string | null>(null)
const data = ref<PortalImportableResponse | null>(null)
const searchQuery = ref('')
const deviceFilter = ref('')

const manualSelected = ref<Record<ImportEntityType, Set<string>>>({
  devices: new Set(),
  mappings: new Set(),
  dashboards: new Set(),
  history: new Set(),
  alarms: new Set(),
})

function resetSelections() {
  manualSelected.value = {
    devices: new Set(),
    mappings: new Set(),
    dashboards: new Set(),
    history: new Set(),
    alarms: new Set(),
  }
}

function conditionSymbol(c: string): string {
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

function formatPoll(sec: number): string {
  if (sec < 60) return t('siteAdmin.subSiteImport.pollSec', { n: sec })
  if (sec < 3600) return t('siteAdmin.subSiteImport.pollMin', { n: Math.round(sec / 60) })
  return t('siteAdmin.subSiteImport.pollHour', { n: Math.round(sec / 3600) })
}

// Compute upward cascade dependencies reactively from manualSelected:
//   Dashboard -> Registers -> Devices
//   History / Alarm -> Register -> Device
//   Register -> Device
const cascade = computed(() => {
  const d = data.value
  const autoMappings = new Map<string, Set<string>>()
  const autoDevices = new Map<string, Set<string>>()

  if (!d) {
    return {
      autoMappings,
      autoDevices,
      effective: {
        devices: new Set<string>(),
        mappings: new Set<string>(),
        dashboards: new Set<string>(),
        history: new Set<string>(),
        alarms: new Set<string>(),
      },
    }
  }

  const unlinkedMapById = new Map(d.mappings.map((m) => [m.id, m]))
  const unlinkedDevIds = new Set(d.devices.map((dev) => dev.id))

  const addAutoMap = (mid: string, reason: string) => {
    if (!unlinkedMapById.has(mid)) return
    let set = autoMappings.get(mid)
    if (!set) {
      set = new Set()
      autoMappings.set(mid, set)
    }
    set.add(reason)
  }
  const addAutoDev = (did: string | undefined, reason: string) => {
    if (!did || !unlinkedDevIds.has(did)) return
    let set = autoDevices.get(did)
    if (!set) {
      set = new Set()
      autoDevices.set(did, set)
    }
    set.add(reason)
  }

  for (const dashId of manualSelected.value.dashboards) {
    const dash = d.dashboards.find((x) => x.id === dashId)
    if (!dash) continue
    for (const mid of dash.registerMappingIds || []) {
      addAutoMap(mid, dash.name)
      const m = unlinkedMapById.get(mid)
      if (m) addAutoDev(m.deviceId, dash.name)
    }
  }
  for (const histId of manualSelected.value.history) {
    const h = d.historyEntries.find((x) => x.id === histId)
    if (!h) continue
    const label = h.registerName || h.registerMappingId
    addAutoMap(h.registerMappingId, label)
    addAutoDev(h.deviceId, label)
  }
  for (const alarmId of manualSelected.value.alarms) {
    const a = d.alarmRules.find((x) => x.id === alarmId)
    if (!a) continue
    addAutoMap(a.registerMappingId, a.name)
    addAutoDev(a.deviceId, a.name)
  }
  for (const mapId of manualSelected.value.mappings) {
    const m = unlinkedMapById.get(mapId)
    if (m) addAutoDev(m.deviceId, m.name)
  }

  return {
    autoMappings,
    autoDevices,
    effective: {
      devices: new Set([...manualSelected.value.devices, ...autoDevices.keys()]),
      mappings: new Set([...manualSelected.value.mappings, ...autoMappings.keys()]),
      dashboards: new Set([...manualSelected.value.dashboards]),
      history: new Set([...manualSelected.value.history]),
      alarms: new Set([...manualSelected.value.alarms]),
    },
  }
})

const totalSelectedCount = computed(() => {
  const eff = cascade.value.effective
  return eff.devices.size + eff.mappings.size + eff.dashboards.size + eff.history.size + eff.alarms.size
})

interface DisplayRow {
  id: string
  title: string
  subtitle: string
  meta: string
  deviceName: string
  searchText: string
}

function rowsForTab(tab: ImportEntityType): DisplayRow[] {
  const d = data.value
  if (!d) return []
  switch (tab) {
    case 'devices':
      return (d.devices || []).map((dev) => ({
        id: dev.id,
        title: dev.name,
        subtitle: `${dev.host}:${dev.port}`,
        meta: dev.protocol,
        deviceName: dev.name,
        searchText: `${dev.name} ${dev.host} ${dev.port} ${dev.protocol}`.toLowerCase(),
      }))
    case 'mappings':
      return (d.mappings || []).map((m) => {
        const a = m.protocolAttributes
        const detail = `unit ${a?.slaveAddress ?? 1} | ${a?.functionCode ?? ''} @ ${a?.registerAddress ?? 0} [${a?.dataType ?? ''}]`
        return {
          id: m.id,
          title: m.name,
          subtitle: m.deviceName,
          meta: detail,
          deviceName: m.deviceName,
          searchText: `${m.name} ${m.deviceName} ${m.deviceHost} ${detail}`.toLowerCase(),
        }
      })
    case 'dashboards':
      return (d.dashboards || []).map((dash) => {
        const pollSec = Math.max(1, Math.round(dash.pollIntervalMs / 1000))
        const tileLabel = t('siteAdmin.subSiteImport.tileCount', { count: dash.widgetCount })
        const pollLabel = t('siteAdmin.subSiteImport.pollSec', { n: pollSec })
        return {
          id: dash.id,
          title: dash.name,
          subtitle: tileLabel,
          meta: pollLabel,
          deviceName: '',
          searchText: `${dash.name} ${tileLabel} ${pollLabel}`.toLowerCase(),
        }
      })
    case 'history':
      return (d.historyEntries || []).map((h) => ({
        id: h.id,
        title: h.registerName || h.registerMappingId,
        subtitle: h.deviceName,
        meta: t('siteAdmin.subSiteImport.pollMeta', {
          poll: formatPoll(h.pollIntervalSeconds),
          days: h.retentionDays,
        }),
        deviceName: h.deviceName,
        searchText: `${h.registerName} ${h.deviceName} ${h.deviceHost}`.toLowerCase(),
      }))
    case 'alarms':
      return (d.alarmRules || []).map((r) => {
        const cond = `${conditionSymbol(r.condition)} ${r.threshold}${r.unit ? ` ${r.unit}` : ''}`
        const sevLabel = t(`operator.alarms.severity.${r.severity}`)
        return {
          id: r.id,
          title: r.name,
          subtitle: `${r.registerName} (${r.deviceName})`,
          meta: `${cond} | ${sevLabel}`,
          deviceName: r.deviceName,
          searchText: `${r.name} ${r.registerName} ${r.deviceName} ${r.severity} ${sevLabel} ${cond}`.toLowerCase(),
        }
      })
  }
}

const tabItems = computed(() =>
  TAB_KEYS.map((key) => ({
    key,
    label: t(`siteAdmin.subSiteImport.tabs.${key}`),
    available: rowsForTab(key).length,
    selected: cascade.value.effective[key].size,
  })),
)

const activeRows = computed(() => rowsForTab(activeTab.value))

const deviceFilterOptions = computed<SelectOption<string>[]>(() => {
  if (!['mappings', 'history', 'alarms'].includes(activeTab.value)) return []
  const names = Array.from(new Set(activeRows.value.map((r) => r.deviceName).filter(Boolean))).sort()
  if (names.length <= 1) return []
  return [
    { value: '', label: t('siteAdmin.subSiteImport.allDevices') },
    ...names.map((n) => ({ value: n, label: n })),
  ]
})

const filteredRows = computed<DisplayRow[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return activeRows.value.filter((r) => {
    if (deviceFilter.value && r.deviceName !== deviceFilter.value) return false
    if (!q) return true
    return r.searchText.includes(q)
  })
})

function autoReasonsFor(tab: ImportEntityType, id: string): string[] {
  const map = tab === 'devices' ? cascade.value.autoDevices : tab === 'mappings' ? cascade.value.autoMappings : null
  const set = map?.get(id)
  return set ? Array.from(set) : []
}

function isRowAutoOnly(tab: ImportEntityType, id: string): boolean {
  return !manualSelected.value[tab].has(id) && autoReasonsFor(tab, id).length > 0
}

function isRowChecked(tab: ImportEntityType, id: string): boolean {
  return manualSelected.value[tab].has(id) || autoReasonsFor(tab, id).length > 0
}

function autoRequiredLabel(reasons: string[]): string {
  if (reasons.length === 1) {
    return t('siteAdmin.subSiteImport.requiredByOne', { name: reasons[0] })
  }
  return t('siteAdmin.subSiteImport.requiredByMany', { count: reasons.length })
}

const selectableVisibleRows = computed(() =>
  filteredRows.value.filter((r) => !isRowAutoOnly(activeTab.value, r.id)),
)

const allVisibleSelected = computed(
  () =>
    selectableVisibleRows.value.length > 0 &&
    selectableVisibleRows.value.every((r) => manualSelected.value[activeTab.value].has(r.id)),
)

function toggleRow(id: string) {
  const tab = activeTab.value
  if (isRowAutoOnly(tab, id)) return
  const nextSet = new Set(manualSelected.value[tab])
  if (nextSet.has(id)) {
    nextSet.delete(id)
  } else {
    nextSet.add(id)
  }
  manualSelected.value = { ...manualSelected.value, [tab]: nextSet }
}

function toggleSelectAllVisible() {
  const tab = activeTab.value
  const nextSet = new Set(manualSelected.value[tab])
  if (allVisibleSelected.value) {
    for (const r of selectableVisibleRows.value) nextSet.delete(r.id)
  } else {
    for (const r of selectableVisibleRows.value) nextSet.add(r.id)
  }
  manualSelected.value = { ...manualSelected.value, [tab]: nextSet }
}

function selectTab(tab: ImportEntityType) {
  activeTab.value = tab
  deviceFilter.value = ''
}

function handleClose() {
  if (submitting.value) return
  resetSelections()
  emit('close')
}

async function loadImportable() {
  if (!props.siteId) return
  loading.value = true
  loadError.value = null
  try {
    data.value = await apiRequest<PortalImportableResponse>(
      `/api/v1/webview/sites/${props.siteId}/operator/importable`,
    )
  } catch (err) {
    loadError.value = err instanceof Error ? err.message : t('siteAdmin.subSiteImport.loadFailed')
  } finally {
    loading.value = false
  }
}

async function submitImport() {
  if (totalSelectedCount.value === 0 || submitting.value) return
  submitting.value = true
  const eff = cascade.value.effective
  const body: Record<string, string[]> = {}
  if (eff.devices.size > 0) body.deviceIds = Array.from(eff.devices)
  if (eff.mappings.size > 0) body.registerMappingIds = Array.from(eff.mappings)
  if (eff.dashboards.size > 0) body.dashboardIds = Array.from(eff.dashboards)
  if (eff.history.size > 0) body.historyEntryIds = Array.from(eff.history)
  if (eff.alarms.size > 0) body.alarmRuleIds = Array.from(eff.alarms)

  try {
    const res = await apiRequest<PortalImportResult>(
      `/api/v1/webview/sites/${props.siteId}/operator/import`,
      {
        method: 'POST',
        body: JSON.stringify(body),
      },
    )
    const total =
      res.importedDevices +
      res.importedMappings +
      res.importedDashboards +
      res.importedHistoryEntries +
      res.importedAlarmRules
    toast.success(t('siteAdmin.subSiteImport.importedSummaryToast', { count: total }))
    resetSelections()
    void props.onImported?.()
    emit('close')
  } catch (err) {
    toast.error(err, t('siteAdmin.subSiteImport.importFailed'))
  } finally {
    submitting.value = false
  }
}

watch(
  () => [props.open, props.siteId] as const,
  ([isOpen]) => {
    if (isOpen) {
      activeTab.value = props.initialTab || 'devices'
      searchQuery.value = ''
      deviceFilter.value = ''
      resetSelections()
      void loadImportable()
    }
  },
)
</script>

<template>
  <BaseModal
    :open="open"
    :title="t('siteAdmin.subSiteImport.title')"
    :busy="submitting"
    max-width="2xl"
    @close="handleClose"
  >
    <template #subtitle>
      <p class="mt-0.5 text-[11px] text-slate-400">
        {{ t('siteAdmin.subSiteImport.subtitle') }}
      </p>
    </template>

    <div class="flex min-h-0 flex-1 flex-col">
      <!-- Category Tabs -->
      <div
        role="tablist"
        class="no-scrollbar flex shrink-0 items-center gap-1 overflow-x-auto border-b border-slate-800 bg-slate-950/50 px-4 py-1.5"
      >
        <button
          v-for="tab in tabItems"
          :key="tab.key"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.key"
          class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition"
          :class="
            activeTab === tab.key
              ? 'border-amber-500/45 bg-amber-500/15 text-amber-200'
              : 'border-transparent text-slate-400 hover:bg-slate-800 hover:text-white'
          "
          @click="selectTab(tab.key)"
        >
          <span>{{ tab.label }}</span>
          <span
            class="font-mono text-[10px] tabular-nums"
            :class="activeTab === tab.key ? 'text-amber-200/80' : 'text-slate-500'"
          >
            {{ tab.available }}
          </span>
          <span
            v-if="tab.selected > 0"
            class="rounded-full bg-amber-500 px-1.5 font-mono text-[10px] font-semibold leading-4 tabular-nums text-slate-950"
          >
            +{{ tab.selected }}
          </span>
        </button>
      </div>

      <!-- Compact Search / Device Filter / Select All -->
      <div class="flex shrink-0 flex-wrap items-center gap-2 border-b border-slate-800/80 px-4 py-2">
        <div class="relative min-w-[160px] flex-1">
          <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
          <input
            v-model="searchQuery"
            type="text"
            :placeholder="t('siteAdmin.subSiteImport.searchPlaceholder')"
            :aria-label="t('siteAdmin.subSiteImport.searchAria')"
            class="h-8 w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-7 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
          />
          <button
            v-if="searchQuery"
            type="button"
            :aria-label="t('common.actions.clearSearch')"
            class="absolute right-1 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded text-slate-400 hover:text-white"
            @click="searchQuery = ''"
          >
            <X class="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </div>

        <div v-if="deviceFilterOptions.length > 0" class="w-44 shrink-0">
          <CustomSelect
            v-model="deviceFilter"
            :options="deviceFilterOptions"
            :aria-label="t('siteAdmin.subSiteImport.deviceFilterAria')"
            trigger-class="min-h-[32px] py-1 text-xs"
          />
        </div>

        <button
          v-if="filteredRows.length > 0"
          type="button"
          :disabled="selectableVisibleRows.length === 0"
          class="inline-flex h-8 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-2.5 text-[11px] font-medium text-slate-200 transition hover:bg-slate-700 disabled:opacity-40"
          @click="toggleSelectAllVisible"
        >
          <CheckSquare v-if="allVisibleSelected" class="h-3.5 w-3.5 text-amber-400" aria-hidden="true" />
          <Square v-else class="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
          {{
            allVisibleSelected
              ? t('siteAdmin.subSiteImport.deselectAll')
              : t('siteAdmin.subSiteImport.selectAllCount', { count: filteredRows.length })
          }}
        </button>
      </div>

      <!-- Compact Scrollable List Body -->
      <div class="min-h-[240px] flex-1 overflow-y-auto px-4 py-2">
        <div v-if="loading" class="space-y-1.5 py-1">
          <div v-for="idx in 5" :key="idx" class="h-9 animate-pulse rounded-lg border border-slate-800 bg-slate-950/60" />
        </div>

        <div
          v-else-if="loadError"
          class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-3.5 text-xs text-rose-200 sm:flex-row sm:items-center"
        >
          <div class="flex items-start gap-2">
            <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
            <span>{{ loadError }}</span>
          </div>
          <button
            type="button"
            class="inline-flex h-8 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3 text-xs font-medium text-rose-100 hover:bg-rose-500/30"
            @click="loadImportable"
          >
            {{ t('common.actions.retry') }}
          </button>
        </div>

        <div v-else-if="activeRows.length === 0" class="py-10 text-center text-xs text-slate-500">
          {{ t('siteAdmin.subSiteImport.emptyCategory') }}
        </div>

        <div v-else-if="filteredRows.length === 0" class="py-10 text-center text-xs text-slate-400">
          <p>{{ t('siteAdmin.subSiteImport.emptyMatches') }}</p>
          <button
            type="button"
            class="mt-2.5 inline-flex h-8 items-center rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 hover:bg-slate-700"
            @click="searchQuery = ''; deviceFilter = ''"
          >
            {{ t('common.actions.clearSearch') }}
          </button>
        </div>

        <div v-else class="space-y-1">
          <label
            v-for="row in filteredRows"
            :key="row.id"
            class="flex items-center gap-2.5 rounded-lg border px-2.5 py-1.5 text-xs transition"
            :class="
              manualSelected[activeTab].has(row.id)
                ? 'cursor-pointer border-amber-500/45 bg-amber-500/12'
                : isRowAutoOnly(activeTab, row.id)
                  ? 'cursor-default border-sky-500/35 bg-sky-500/10'
                  : 'cursor-pointer border-slate-800 bg-slate-950/55 hover:border-slate-700 hover:bg-slate-800/40'
            "
          >
            <input
              type="checkbox"
              :checked="isRowChecked(activeTab, row.id)"
              :disabled="isRowAutoOnly(activeTab, row.id)"
              class="h-4 w-4 shrink-0 rounded border-slate-600"
              :class="isRowAutoOnly(activeTab, row.id) ? 'accent-sky-400' : 'accent-amber-500'"
              @change="toggleRow(row.id)"
            />
            <div class="flex min-w-0 flex-1 flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5">
              <div class="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5">
                <span class="truncate font-medium text-white">{{ row.title }}</span>
                <span v-if="row.subtitle" class="truncate font-mono text-[11px] text-slate-400">{{ row.subtitle }}</span>
                <span
                  v-if="autoReasonsFor(activeTab, row.id).length > 0"
                  class="shrink-0 rounded border border-sky-500/35 bg-sky-500/15 px-1.5 py-0.5 font-mono text-[10px] text-sky-200"
                >
                  {{ autoRequiredLabel(autoReasonsFor(activeTab, row.id)) }}
                </span>
              </div>
              <span v-if="row.meta" class="shrink-0 font-mono text-[10px] text-slate-500">{{ row.meta }}</span>
            </div>
          </label>
        </div>
      </div>

      <!-- Minimal Footer: Cancel clears & closes, Import submits -->
      <div class="flex shrink-0 items-center justify-end gap-2 border-t border-slate-800 bg-slate-950/40 px-4 py-2.5">
        <button
          type="button"
          :disabled="submitting"
          class="inline-flex h-8 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800 disabled:opacity-50"
          @click="handleClose"
        >
          {{ t('common.actions.cancel') }}
        </button>
        <button
          type="button"
          :disabled="totalSelectedCount === 0 || submitting"
          class="inline-flex h-8 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40"
          @click="submitImport"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" />
          {{
            submitting
              ? t('siteAdmin.subSiteImport.importing')
              : t('siteAdmin.subSiteImport.importCount', { count: totalSelectedCount })
          }}
        </button>
      </div>
    </div>
  </BaseModal>
</template>
