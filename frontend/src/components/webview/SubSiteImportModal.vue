<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { PortalImportResult, PortalImportableResponse } from '../../types/webview'
import WebviewResourcePickerModal from './WebviewResourcePickerModal.vue'
import {
  conditionSymbol,
  formatPollShort,
  type PickerDataset,
  type PickerSelection,
  type ResourceCategory,
} from './pickerTypes'

export type ImportEntityType = ResourceCategory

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

const loading = ref(false)
const submitting = ref(false)
const loadError = ref<string | null>(null)
const data = ref<PortalImportableResponse | null>(null)
const selectedCount = ref(0)

const dataset = computed<PickerDataset | null>(() => {
  const d = data.value
  if (!d) return null
  return {
    devices: (d.devices || []).map((dev) => ({
      id: dev.id,
      title: dev.name,
      subtitle: `${dev.host}:${dev.port}`,
      meta: dev.protocol,
      deviceName: dev.name,
      searchText: `${dev.name} ${dev.host} ${dev.port} ${dev.protocol}`.toLowerCase(),
    })),
    mappings: (d.mappings || []).map((m) => {
      const a = m.protocolAttributes
      const detail = `unit ${a?.slaveAddress ?? 1} | ${a?.functionCode ?? ''} @ ${a?.registerAddress ?? 0} [${a?.dataType ?? ''}]`
      return {
        id: m.id,
        title: m.name,
        subtitle: m.deviceName,
        meta: detail,
        deviceName: m.deviceName,
        deviceId: m.deviceId,
        searchText: `${m.name} ${m.deviceName} ${m.deviceHost} ${detail}`.toLowerCase(),
      }
    }),
    dashboards: (d.dashboards || []).map((dash) => {
      const pollSec = Math.max(1, Math.round(dash.pollIntervalMs / 1000))
      const tileLabel = t('siteAdmin.subSiteImport.tileCount', { count: dash.widgetCount })
      const pollLabel = t('siteAdmin.subSiteImport.pollSec', { n: pollSec })
      return {
        id: dash.id,
        title: dash.name,
        subtitle: tileLabel,
        meta: pollLabel,
        registerIds: dash.registerMappingIds || [],
        searchText: `${dash.name} ${tileLabel} ${pollLabel}`.toLowerCase(),
      }
    }),
    history: (d.historyEntries || []).map((h) => ({
      id: h.id,
      title: h.registerName || h.registerMappingId,
      subtitle: h.deviceName,
      meta: t('siteAdmin.subSiteImport.pollMeta', {
        poll: formatPollShort(h.pollIntervalSeconds, t),
        days: h.retentionDays,
      }),
      deviceName: h.deviceName,
      deviceId: h.deviceId,
      registerIds: [h.registerMappingId],
      searchText: `${h.registerName} ${h.deviceName} ${h.deviceHost}`.toLowerCase(),
    })),
    alarms: (d.alarmRules || []).map((r) => {
      const cond = `${conditionSymbol(r.condition)} ${r.threshold}${r.unit ? ` ${r.unit}` : ''}`
      const sevLabel = t(`operator.alarms.severity.${r.severity}`)
      return {
        id: r.id,
        title: r.name,
        subtitle: `${r.registerName} (${r.deviceName})`,
        meta: `${cond} | ${sevLabel}`,
        deviceName: r.deviceName,
        deviceId: r.deviceId,
        registerIds: [r.registerMappingId],
        searchText: `${r.name} ${r.registerName} ${r.deviceName} ${r.severity} ${sevLabel} ${cond}`.toLowerCase(),
      }
    }),
  }
})

const confirmLabel = computed(() =>
  submitting.value
    ? t('siteAdmin.subSiteImport.importing')
    : t('siteAdmin.subSiteImport.importCount', { count: selectedCount.value }),
)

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

async function submitImport(sel: PickerSelection) {
  if (submitting.value) return
  submitting.value = true
  const body: Record<string, string[]> = {}
  if (sel.devices.length > 0) body.deviceIds = sel.devices
  if (sel.mappings.length > 0) body.registerMappingIds = sel.mappings
  if (sel.dashboards.length > 0) body.dashboardIds = sel.dashboards
  if (sel.history.length > 0) body.historyEntryIds = sel.history
  if (sel.alarms.length > 0) body.alarmRuleIds = sel.alarms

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
      data.value = null
      void loadImportable()
    }
  },
)
</script>

<template>
  <WebviewResourcePickerModal
    :open="open"
    :title="t('siteAdmin.subSiteImport.title')"
    :subtitle="t('siteAdmin.subSiteImport.subtitle')"
    :dataset="dataset"
    :initial-tab="initialTab"
    :loading="loading"
    :submitting="submitting"
    :error="loadError"
    :confirm-label="confirmLabel"
    confirm-icon="download"
    @close="emit('close')"
    @retry="loadImportable"
    @selection-change="(_sel, total) => (selectedCount = total)"
    @confirm="submitImport"
  />
</template>
