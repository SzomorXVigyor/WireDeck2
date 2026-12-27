<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, CheckSquare, Download, Search, Square, X } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { PortalImportResult, PortalImportableResponse } from '../../types/webview'

export type ImportEntityType = 'devices' | 'mappings' | 'history' | 'alarms'

const props = defineProps<{
  open: boolean
  siteId: string
  entityType: ImportEntityType
}>()

const emit = defineEmits<{
  close: []
  imported: []
}>()

const toast = useToastStore()
const { t } = useI18n()

const loading = ref(false)
const submitting = ref(false)
const loadError = ref<string | null>(null)
const data = ref<PortalImportableResponse | null>(null)
const searchQuery = ref('')
const selectedIds = ref<Set<string>>(new Set())

interface DisplayRow {
  id: string
  title: string
  subtitle: string
  meta: string
  searchText: string
}

const meta = computed(() => {
  const key = `siteAdmin.subSiteImport.types.${props.entityType}`
  return {
    title: t(`${key}.title`),
    dependencyHint: t(`${key}.dependencyHint`),
    searchPlaceholder: t(`${key}.searchPlaceholder`),
    searchAria: t(`${key}.searchAria`),
    emptyEligible: t(`${key}.emptyEligible`),
    emptyEligibleHint: t(`${key}.emptyEligibleHint`),
    emptyMatches: t(`${key}.emptyMatches`),
    importedToastKey: `${key}.importedToast`,
  }
})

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

const allRows = computed<DisplayRow[]>(() => {
  const d = data.value
  if (!d) return []
  switch (props.entityType) {
    case 'devices':
      return (d.devices || []).map((dev) => ({
        id: dev.id,
        title: dev.name,
        subtitle: `${dev.host}:${dev.port}`,
        meta: dev.protocol,
        searchText: `${dev.name} ${dev.host} ${dev.port} ${dev.protocol}`.toLowerCase(),
      }))
    case 'mappings':
      return (d.mappings || []).map((m) => {
        const a = m.protocolAttributes
        const detail = `unit ${a?.slaveAddress ?? 1} | ${a?.functionCode ?? ''} @ ${a?.registerAddress ?? 0} [${a?.dataType ?? ''}]`
        return {
          id: m.id,
          title: m.name,
          subtitle: `${m.deviceName} (${m.deviceHost})`,
          meta: detail,
          searchText: `${m.name} ${m.deviceName} ${m.deviceHost} ${detail}`.toLowerCase(),
        }
      })
    case 'history':
      return (d.historyEntries || []).map((h) => ({
        id: h.id,
        title: h.registerName || h.registerMappingId,
        subtitle: `${h.deviceName} (${h.deviceHost})`,
        meta: t('siteAdmin.subSiteImport.pollMeta', {
          poll: formatPoll(h.pollIntervalSeconds),
          days: h.retentionDays,
        }),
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
          searchText: `${r.name} ${r.registerName} ${r.deviceName} ${r.severity} ${sevLabel} ${cond}`.toLowerCase(),
        }
      })
  }
})

const filteredRows = computed<DisplayRow[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return allRows.value
  return allRows.value.filter((r) => r.searchText.includes(q))
})

const allVisibleSelected = computed(
  () => filteredRows.value.length > 0 && filteredRows.value.every((r) => selectedIds.value.has(r.id)),
)

const selectedCount = computed(() => selectedIds.value.size)

function toggleRow(id: string) {
  const next = new Set(selectedIds.value)
  if (next.has(id)) {
    next.delete(id)
  } else {
    next.add(id)
  }
  selectedIds.value = next
}

function toggleSelectAllVisible() {
  const next = new Set(selectedIds.value)
  if (allVisibleSelected.value) {
    for (const r of filteredRows.value) next.delete(r.id)
  } else {
    for (const r of filteredRows.value) next.add(r.id)
  }
  selectedIds.value = next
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
  if (selectedIds.value.size === 0 || submitting.value) return
  submitting.value = true
  const ids = Array.from(selectedIds.value)
  const body: Record<string, string[]> = {}
  switch (props.entityType) {
    case 'devices':
      body.deviceIds = ids
      break
    case 'mappings':
      body.registerMappingIds = ids
      break
    case 'history':
      body.historyEntryIds = ids
      break
    case 'alarms':
      body.alarmRuleIds = ids
      break
  }
  try {
    const res = await apiRequest<PortalImportResult>(
      `/api/v1/webview/sites/${props.siteId}/operator/import`,
      {
        method: 'POST',
        body: JSON.stringify(body),
      },
    )
    const count =
      props.entityType === 'devices'
        ? res.importedDevices
        : props.entityType === 'mappings'
          ? res.importedMappings
          : props.entityType === 'history'
            ? res.importedHistoryEntries
            : res.importedAlarmRules
    toast.success(t(meta.value.importedToastKey, { count }))
    emit('imported')
    emit('close')
  } catch (err) {
    toast.error(err, t('siteAdmin.subSiteImport.importFailed'))
  } finally {
    submitting.value = false
  }
}

watch(
  () => [props.open, props.entityType, props.siteId] as const,
  ([isOpen]) => {
    if (isOpen) {
      searchQuery.value = ''
      selectedIds.value = new Set()
      void loadImportable()
    }
  },
)

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape' && props.open) {
    e.stopPropagation()
    emit('close')
  }
}

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
})
onUnmounted(() => {
  document.removeEventListener('keydown', onKeydown)
})
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      role="dialog"
      aria-modal="true"
      :aria-label="meta.title"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 p-4 backdrop-blur-xs"
      @click.self="emit('close')"
    >
      <div class="flex max-h-[90dvh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl">
        <!-- Header -->
        <div class="flex items-start justify-between gap-3 border-b border-slate-800 px-5 py-4">
          <div class="min-w-0">
            <h3 class="text-sm font-semibold text-white">{{ meta.title }}</h3>
            <p class="mt-0.5 text-xs text-slate-400">{{ meta.dependencyHint }}</p>
          </div>
          <button
            type="button"
            :aria-label="t('common.actions.closeModal')"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <!-- Search & Select All Bar -->
        <div class="flex flex-col gap-2.5 border-b border-slate-800/80 px-5 py-3 sm:flex-row sm:items-center sm:justify-between">
          <div class="relative flex-1">
            <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
            <input
              v-model="searchQuery"
              type="text"
              :placeholder="meta.searchPlaceholder"
              :aria-label="meta.searchAria"
              class="h-9 w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-8 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
            />
            <button
              v-if="searchQuery"
              type="button"
              :aria-label="t('common.actions.clearSearch')"
              class="absolute right-1.5 top-1/2 flex h-6 w-6 -translate-y-1/2 items-center justify-center rounded text-slate-400 hover:text-white"
              @click="searchQuery = ''"
            >
              <X class="h-3.5 w-3.5" />
            </button>
          </div>

          <button
            v-if="filteredRows.length > 0"
            type="button"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700"
            @click="toggleSelectAllVisible"
          >
            <CheckSquare v-if="allVisibleSelected" class="h-3.5 w-3.5 text-amber-400" />
            <Square v-else class="h-3.5 w-3.5 text-slate-400" />
            {{
              allVisibleSelected
                ? t('siteAdmin.subSiteImport.deselectAll')
                : t('siteAdmin.subSiteImport.selectAllCount', { count: filteredRows.length })
            }}
          </button>
        </div>

        <!-- Body -->
        <div class="flex-1 overflow-y-auto px-5 py-3">
          <div v-if="loading" class="space-y-2 py-2">
            <div v-for="idx in 4" :key="idx" class="h-14 animate-pulse rounded-lg border border-slate-800 bg-slate-950/60" />
          </div>

          <div
            v-else-if="loadError"
            class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
          >
            <div class="flex items-start gap-2">
              <AlertTriangle class="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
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

          <div v-else-if="allRows.length === 0" class="py-10 text-center text-xs text-slate-400">
            <p class="font-medium text-slate-300">{{ meta.emptyEligible }}</p>
            <p class="mt-1 text-slate-500">
              {{ meta.emptyEligibleHint }}
            </p>
          </div>

          <div v-else-if="filteredRows.length === 0" class="py-10 text-center text-xs text-slate-400">
            <p class="font-medium text-slate-300">{{ meta.emptyMatches }}</p>
            <button
              type="button"
              class="mt-3 inline-flex h-8 items-center rounded-lg border border-slate-700 bg-slate-800 px-3 text-xs font-medium text-slate-200 hover:bg-slate-700"
              @click="searchQuery = ''"
            >
              {{ t('common.actions.clearSearch') }}
            </button>
          </div>

          <div v-else class="space-y-1.5">
            <label
              v-for="row in filteredRows"
              :key="row.id"
              class="flex cursor-pointer items-start gap-3 rounded-lg border px-3 py-2.5 text-xs transition"
              :class="
                selectedIds.has(row.id)
                  ? 'border-amber-500/50 bg-amber-500/10'
                  : 'border-slate-800 bg-slate-950/60 hover:border-slate-700 hover:bg-slate-800/40'
              "
            >
              <input
                type="checkbox"
                :checked="selectedIds.has(row.id)"
                class="mt-0.5 h-4 w-4 shrink-0 rounded border-slate-600 accent-amber-500"
                @change="toggleRow(row.id)"
              />
              <div class="min-w-0 flex-1">
                <div class="flex flex-wrap items-baseline justify-between gap-2">
                  <p class="truncate font-medium text-white">{{ row.title }}</p>
                  <span class="shrink-0 font-mono text-[10px] text-slate-400">{{ row.meta }}</span>
                </div>
                <p class="mt-0.5 truncate font-mono text-[11px] text-slate-400">{{ row.subtitle }}</p>
              </div>
            </label>
          </div>
        </div>

        <!-- Footer -->
        <div class="flex items-center justify-between gap-3 border-t border-slate-800 px-5 py-3.5">
          <span class="font-mono text-[11px] tabular-nums text-slate-400">
            {{ t('siteAdmin.subSiteImport.selectedCount', { count: selectedCount }) }}
          </span>
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="inline-flex h-9 items-center justify-center rounded-lg border border-slate-700 px-3.5 text-xs font-medium text-slate-300 transition hover:bg-slate-800"
              @click="emit('close')"
            >
              {{ t('common.actions.cancel') }}
            </button>
            <button
              type="button"
              :disabled="selectedCount === 0 || submitting"
              class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-40"
              @click="submitImport"
            >
              <Download class="h-3.5 w-3.5" />
              {{
                submitting
                  ? t('siteAdmin.subSiteImport.importing')
                  : t('siteAdmin.subSiteImport.importSelected', { count: selectedCount })
              }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>
