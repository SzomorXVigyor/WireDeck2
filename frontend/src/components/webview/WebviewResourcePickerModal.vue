<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, ArrowRight, CheckSquare, Download, Search, Square, Upload, X } from 'lucide-vue-next'
import BaseModal from '../BaseModal.vue'
import CustomSelect, { type SelectOption } from '../CustomSelect.vue'
import {
  RESOURCE_CATEGORIES,
  type PickerDataset,
  type PickerItem,
  type PickerSelection,
  type ResourceCategory,
} from './pickerTypes'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    subtitle?: string
    dataset: PickerDataset | null
    initialTab?: ResourceCategory
    defaultSelectAll?: boolean
    loading?: boolean
    submitting?: boolean
    error?: string | null
    emptyCategoryText?: string
    confirmLabel?: string
    confirmIcon?: 'download' | 'upload' | 'arrow' | 'none'
    confirmDisabled?: boolean
    customView?: boolean
    maxWidth?: '2xl' | '3xl' | '4xl' | '5xl'
  }>(),
  {
    subtitle: '',
    initialTab: 'devices',
    defaultSelectAll: false,
    loading: false,
    submitting: false,
    error: null,
    emptyCategoryText: '',
    confirmLabel: '',
    confirmIcon: 'download',
    confirmDisabled: false,
    customView: false,
    maxWidth: '3xl',
  },
)

const emit = defineEmits<{
  close: []
  retry: []
  confirm: [selection: PickerSelection]
  selectionChange: [selection: PickerSelection, totalCount: number]
}>()

const { t } = useI18n()

const activeTab = ref<ResourceCategory>(props.initialTab)
const searchQuery = ref('')
const deviceFilter = ref('')

const manualSelected = ref<Record<ResourceCategory, Set<string>>>({
  devices: new Set(),
  mappings: new Set(),
  dashboards: new Set(),
  history: new Set(),
  alarms: new Set(),
})

function initSelection(ds: PickerDataset | null) {
  if (props.defaultSelectAll && ds) {
    manualSelected.value = {
      devices: new Set((ds.devices || []).map((x) => x.id)),
      mappings: new Set((ds.mappings || []).map((x) => x.id)),
      dashboards: new Set((ds.dashboards || []).map((x) => x.id)),
      history: new Set((ds.history || []).map((x) => x.id)),
      alarms: new Set((ds.alarms || []).map((x) => x.id)),
    }
    return
  }
  manualSelected.value = {
    devices: new Set(),
    mappings: new Set(),
    dashboards: new Set(),
    history: new Set(),
    alarms: new Set(),
  }
}

function resetSelections() {
  manualSelected.value = {
    devices: new Set(),
    mappings: new Set(),
    dashboards: new Set(),
    history: new Set(),
    alarms: new Set(),
  }
}

// Compute upward cascade dependencies reactively from manualSelected:
//   Dashboard -> Registers -> Devices
//   History / Alarm -> Register -> Device
//   Register -> Device
const cascade = computed(() => {
  const ds = props.dataset
  const autoMappings = new Map<string, Set<string>>()
  const autoDevices = new Map<string, Set<string>>()

  if (!ds) {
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

  const mapById = new Map((ds.mappings || []).map((m) => [m.id, m]))
  const devIds = new Set((ds.devices || []).map((dev) => dev.id))

  const addAutoMap = (mid: string, reason: string) => {
    if (!mapById.has(mid)) return
    let set = autoMappings.get(mid)
    if (!set) {
      set = new Set()
      autoMappings.set(mid, set)
    }
    set.add(reason)
  }
  const addAutoDev = (did: string | undefined, reason: string) => {
    if (!did || !devIds.has(did)) return
    let set = autoDevices.get(did)
    if (!set) {
      set = new Set()
      autoDevices.set(did, set)
    }
    set.add(reason)
  }

  for (const dashId of manualSelected.value.dashboards) {
    const dash = (ds.dashboards || []).find((x) => x.id === dashId)
    if (!dash) continue
    for (const mid of dash.registerIds || []) {
      addAutoMap(mid, dash.title)
      const m = mapById.get(mid)
      if (m) addAutoDev(m.deviceId, dash.title)
    }
  }
  for (const histId of manualSelected.value.history) {
    const h = (ds.history || []).find((x) => x.id === histId)
    if (!h) continue
    for (const mid of h.registerIds || []) {
      addAutoMap(mid, h.title)
      const m = mapById.get(mid)
      if (m) addAutoDev(m.deviceId, h.title)
    }
    if (h.deviceId) addAutoDev(h.deviceId, h.title)
  }
  for (const alarmId of manualSelected.value.alarms) {
    const a = (ds.alarms || []).find((x) => x.id === alarmId)
    if (!a) continue
    for (const mid of a.registerIds || []) {
      addAutoMap(mid, a.title)
      const m = mapById.get(mid)
      if (m) addAutoDev(m.deviceId, a.title)
    }
    if (a.deviceId) addAutoDev(a.deviceId, a.title)
  }
  for (const mapId of manualSelected.value.mappings) {
    const m = mapById.get(mapId)
    if (m) addAutoDev(m.deviceId, m.title)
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

const effectiveSelection = computed<PickerSelection>(() => {
  const eff = cascade.value.effective
  return {
    devices: Array.from(eff.devices),
    mappings: Array.from(eff.mappings),
    dashboards: Array.from(eff.dashboards),
    history: Array.from(eff.history),
    alarms: Array.from(eff.alarms),
  }
})

const totalSelectedCount = computed(() => {
  const eff = cascade.value.effective
  return eff.devices.size + eff.mappings.size + eff.dashboards.size + eff.history.size + eff.alarms.size
})

watch(
  [effectiveSelection, totalSelectedCount],
  ([sel, total]) => {
    emit('selectionChange', sel, total)
  },
  { immediate: true },
)

function rowsForTab(tab: ResourceCategory): PickerItem[] {
  return props.dataset?.[tab] || []
}

const tabItems = computed(() =>
  RESOURCE_CATEGORIES.map((key) => ({
    key,
    label: t(`siteAdmin.subSiteImport.tabs.${key}`),
    available: rowsForTab(key).length,
    selected: cascade.value.effective[key].size,
  })),
)

const activeRows = computed(() => rowsForTab(activeTab.value))

const deviceFilterOptions = computed<SelectOption<string>[]>(() => {
  if (!['mappings', 'history', 'alarms'].includes(activeTab.value)) return []
  const names = Array.from(new Set(activeRows.value.map((r) => r.deviceName || '').filter(Boolean))).sort()
  if (names.length <= 1) return []
  return [
    { value: '', label: t('siteAdmin.subSiteImport.allDevices') },
    ...names.map((n) => ({ value: n, label: n })),
  ]
})

const filteredRows = computed<PickerItem[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return activeRows.value.filter((r) => {
    if (deviceFilter.value && (r.deviceName || '') !== deviceFilter.value) return false
    if (!q) return true
    return r.searchText.includes(q)
  })
})

function autoReasonsFor(tab: ResourceCategory, id: string): string[] {
  const map = tab === 'devices' ? cascade.value.autoDevices : tab === 'mappings' ? cascade.value.autoMappings : null
  const set = map?.get(id)
  return set ? Array.from(set) : []
}

function isRowAutoOnly(tab: ResourceCategory, id: string): boolean {
  return !manualSelected.value[tab].has(id) && autoReasonsFor(tab, id).length > 0
}

function isRowChecked(tab: ResourceCategory, id: string): boolean {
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

function selectTab(tab: ResourceCategory) {
  activeTab.value = tab
  deviceFilter.value = ''
}

function handleClose() {
  if (props.submitting) return
  resetSelections()
  emit('close')
}

function handleConfirm() {
  if (totalSelectedCount.value === 0 || props.submitting || props.confirmDisabled) return
  emit('confirm', effectiveSelection.value)
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      activeTab.value = props.initialTab || 'devices'
      searchQuery.value = ''
      deviceFilter.value = ''
      initSelection(props.dataset)
    } else {
      resetSelections()
    }
  },
)

watch(
  () => props.dataset,
  (ds) => {
    if (props.open) {
      searchQuery.value = ''
      deviceFilter.value = ''
      initSelection(ds)
    }
  },
)

defineExpose({
  setActiveTab: selectTab,
  resetSelections,
  getEffectiveSelection: () => effectiveSelection.value,
})
</script>

<template>
  <BaseModal
    :open="open"
    :title="title"
    :busy="submitting"
    :max-width="maxWidth"
    @close="handleClose"
  >
    <template v-if="subtitle" #subtitle>
      <p class="mt-0.5 truncate text-xs text-slate-400">
        {{ subtitle }}
      </p>
    </template>

    <div class="flex min-h-0 flex-1 flex-col">
      <slot name="top-bar" />

      <template v-if="customView">
        <div class="flex min-h-0 flex-1 flex-col overflow-hidden">
          <slot name="custom" />
        </div>
        <slot name="custom-footer">
          <div class="flex shrink-0 items-center justify-between gap-3 border-t border-slate-800 bg-slate-950/50 px-5 py-3">
            <button
              type="button"
              :disabled="submitting"
              class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700/90 bg-slate-900/60 px-3.5 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:bg-slate-800 hover:text-white disabled:opacity-50 sm:h-9"
              @click="handleClose"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <div />
          </div>
        </slot>
      </template>

      <template v-else>
        <!-- Category Underline Tab Bar -->
        <div
          role="tablist"
          class="no-scrollbar flex shrink-0 items-center gap-1 overflow-x-auto border-b border-slate-800 bg-slate-950/40 px-5"
        >
          <button
            v-for="tab in tabItems"
            :key="tab.key"
            type="button"
            role="tab"
            :aria-selected="activeTab === tab.key"
            class="relative inline-flex h-10 shrink-0 items-center gap-2 px-3 text-[13px] font-medium transition"
            :class="
              activeTab === tab.key
                ? 'text-white'
                : 'text-slate-400 hover:text-slate-200'
            "
            @click="selectTab(tab.key)"
          >
            <span>{{ tab.label }}</span>
            <span
              class="font-mono text-[11px] tabular-nums"
              :class="tab.selected > 0 ? 'text-amber-400' : 'text-slate-500'"
            >
              {{ tab.selected > 0 ? `${tab.selected}/${tab.available}` : tab.available }}
            </span>
            <span
              v-if="activeTab === tab.key"
              class="absolute inset-x-1 bottom-0 h-0.5 rounded-full bg-amber-400"
              aria-hidden="true"
            />
          </button>
        </div>

        <!-- Search / Device Filter / Select All Toolbar -->
        <div class="flex shrink-0 flex-wrap items-center gap-2.5 border-b border-slate-800/80 px-5 py-2.5">
          <div class="relative min-w-[180px] flex-1">
            <Search
              class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500"
              aria-hidden="true"
            />
            <input
              v-model="searchQuery"
              type="text"
              :placeholder="t('siteAdmin.subSiteImport.searchPlaceholder')"
              :aria-label="t('siteAdmin.subSiteImport.searchAria')"
              class="h-10 w-full rounded-lg border border-slate-700/80 bg-slate-950 pl-8 pr-7 text-xs text-white placeholder-slate-500 transition focus:border-amber-500/80 focus:outline-none sm:h-9"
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

          <div v-if="deviceFilterOptions.length > 0" class="w-48 shrink-0">
            <CustomSelect
              v-model="deviceFilter"
              :options="deviceFilterOptions"
              :aria-label="t('siteAdmin.subSiteImport.deviceFilterAria')"
              trigger-class="min-h-10 py-1 text-xs sm:min-h-9"
            />
          </div>

          <button
            v-if="filteredRows.length > 0"
            type="button"
            :disabled="selectableVisibleRows.length === 0"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700/80 bg-slate-800/70 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 disabled:opacity-40 sm:h-9"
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

        <slot name="before-list" />

        <!-- Flat Hairline-Divided Scrollable List -->
        <div class="min-h-[280px] flex-1 overflow-y-auto">
          <div v-if="loading" class="divide-y divide-slate-800/60 px-5">
            <div v-for="idx in 6" :key="idx" class="flex items-center gap-3 py-3">
              <div class="h-4 w-4 animate-pulse rounded bg-slate-800" />
              <div class="h-3.5 w-44 animate-pulse rounded bg-slate-800" />
              <div class="ml-auto h-3 w-24 animate-pulse rounded bg-slate-800/70" />
            </div>
          </div>

          <div
            v-else-if="error"
            class="m-5 flex flex-col items-start justify-between gap-3 rounded-lg border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
          >
            <div class="flex items-start gap-2.5">
              <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" aria-hidden="true" />
              <span>{{ error }}</span>
            </div>
            <button
              type="button"
              class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3 text-xs font-medium text-rose-100 hover:bg-rose-500/30 sm:h-9"
              @click="emit('retry')"
            >
              {{ t('common.actions.retry') }}
            </button>
          </div>

          <div v-else-if="activeRows.length === 0" class="px-5 py-14 text-center text-xs text-slate-500">
            {{ emptyCategoryText || t('siteAdmin.subSiteImport.emptyCategory') }}
          </div>

          <div v-else-if="filteredRows.length === 0" class="px-5 py-14 text-center text-xs text-slate-400">
            <p>{{ t('siteAdmin.subSiteImport.emptyMatches') }}</p>
            <button
              type="button"
              class="mt-3 inline-flex h-10 items-center rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 hover:bg-slate-700 sm:h-9"
              @click="searchQuery = ''; deviceFilter = ''"
            >
              {{ t('common.actions.clearSearch') }}
            </button>
          </div>

          <div v-else class="divide-y divide-slate-700/80">
            <div
              v-for="row in filteredRows"
              :key="row.id"
              class="transition-colors"
              :class="
                manualSelected[activeTab].has(row.id)
                  ? 'bg-amber-500/[0.09]'
                  : isRowAutoOnly(activeTab, row.id)
                    ? 'bg-sky-500/[0.07]'
                    : 'odd:bg-slate-900/30 even:bg-slate-950/45 hover:bg-slate-800/55'
              "
            >
              <label
                class="grid grid-cols-[16px_minmax(0,1fr)_auto] items-center gap-3 px-5 py-2.5 text-xs"
                :class="isRowAutoOnly(activeTab, row.id) ? 'cursor-default' : 'cursor-pointer'"
              >
                <input
                  type="checkbox"
                  :checked="isRowChecked(activeTab, row.id)"
                  :disabled="isRowAutoOnly(activeTab, row.id)"
                  class="h-4 w-4 rounded border-slate-600"
                  :class="isRowAutoOnly(activeTab, row.id) ? 'accent-sky-400' : 'accent-amber-500'"
                  @change="toggleRow(row.id)"
                />
                <div class="flex min-w-0 items-baseline gap-2.5">
                  <span class="truncate font-medium text-slate-100" :title="row.title">{{ row.title }}</span>
                  <span
                    v-if="row.subtitle"
                    class="hidden truncate font-mono text-[11px] text-slate-400 sm:inline"
                    :title="row.subtitle"
                  >
                    {{ row.subtitle }}
                  </span>
                </div>
                <div class="flex shrink-0 items-center justify-end gap-2.5">
                  <span
                    v-if="autoReasonsFor(activeTab, row.id).length > 0"
                    class="max-w-[180px] truncate text-[11px] text-sky-300"
                    :title="autoRequiredLabel(autoReasonsFor(activeTab, row.id))"
                  >
                    {{ autoRequiredLabel(autoReasonsFor(activeTab, row.id)) }}
                  </span>
                  <slot
                    name="row-badges"
                    :tab="activeTab"
                    :item="row"
                    :checked="isRowChecked(activeTab, row.id)"
                    :auto-only="isRowAutoOnly(activeTab, row.id)"
                  />
                  <span
                    v-if="row.meta"
                    class="hidden max-w-[190px] truncate font-mono text-[11px] text-slate-500 md:inline"
                    :title="row.meta"
                  >
                    {{ row.meta }}
                  </span>
                </div>
              </label>

              <slot
                name="row-extra"
                :tab="activeTab"
                :item="row"
                :checked="isRowChecked(activeTab, row.id)"
                :auto-only="isRowAutoOnly(activeTab, row.id)"
              />
            </div>
          </div>
        </div>

        <!-- Footer: Cancel on left, secondary (Back/Change File) + Primary action grouped on right -->
        <div class="flex shrink-0 items-center justify-between gap-3 border-t border-slate-800 bg-slate-950/50 px-5 py-3">
          <button
            type="button"
            :disabled="submitting"
            class="inline-flex h-10 items-center justify-center rounded-lg border border-slate-700/90 bg-slate-900/60 px-3.5 text-xs font-medium text-slate-300 transition hover:border-slate-600 hover:bg-slate-800 hover:text-white disabled:opacity-50 sm:h-9"
            @click="handleClose"
          >
            {{ t('common.actions.cancel') }}
          </button>

          <div class="flex items-center gap-2">
            <slot name="footer-secondary" />
            <button
              type="button"
              :disabled="totalSelectedCount === 0 || submitting || confirmDisabled"
              class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40 sm:h-9"
              @click="handleConfirm"
            >
              <Download v-if="confirmIcon === 'download'" class="h-3.5 w-3.5" aria-hidden="true" />
              <Upload v-else-if="confirmIcon === 'upload'" class="h-3.5 w-3.5" aria-hidden="true" />
              <ArrowRight v-else-if="confirmIcon === 'arrow'" class="h-3.5 w-3.5" aria-hidden="true" />
              {{ confirmLabel || t('siteAdmin.subSiteImport.importCount', { count: totalSelectedCount }) }}
            </button>
          </div>
        </div>
      </template>
    </div>
  </BaseModal>
</template>
