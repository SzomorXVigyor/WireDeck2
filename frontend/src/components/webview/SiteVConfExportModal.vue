<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type {
  AlarmRule,
  HistoryEntry,
  RegisterMapping,
  VConfExportResult,
  WebviewDashboard,
  WebviewDevice,
} from '../../types/webview'
import WebviewResourcePickerModal from './WebviewResourcePickerModal.vue'
import {
  conditionSymbol,
  formatPollShort,
  type PickerDataset,
  type PickerSelection,
  type ResourceCategory,
} from './pickerTypes'

const props = defineProps<{
  open: boolean
  siteId: string
  devices: WebviewDevice[]
  mappings: RegisterMapping[]
  dashboards: WebviewDashboard[]
  historyEntries: HistoryEntry[]
  alarmRules: AlarmRule[]
  initialTab?: ResourceCategory
}>()

const emit = defineEmits<{
  close: []
}>()

const toast = useToastStore()
const { t } = useI18n()

const submitting = ref(false)
const selectedCount = ref(0)

function dashboardRegisterIds(dash: WebviewDashboard): string[] {
  const ids = new Set<string>()
  for (const w of dash.widgets || []) {
    if (w.registerMappingId) ids.add(w.registerMappingId)
    const series = (w.extra as { series?: Array<{ registerMappingId?: string; mappingId?: string }> } | undefined)
      ?.series
    if (Array.isArray(series)) {
      for (const s of series) {
        const rid = s?.registerMappingId || s?.mappingId
        if (rid) ids.add(rid)
      }
    }
  }
  return Array.from(ids)
}

const dataset = computed<PickerDataset>(() => {
  const devById = new Map(props.devices.map((d) => [d.id, d]))
  const mapById = new Map(props.mappings.map((m) => [m.id, m]))

  return {
    devices: (props.devices || []).map((dev) => ({
      id: dev.id,
      title: dev.name,
      subtitle: `${dev.host}:${dev.port}`,
      meta: dev.protocol,
      deviceName: dev.name,
      searchText: `${dev.name} ${dev.host} ${dev.port} ${dev.protocol}`.toLowerCase(),
    })),
    mappings: (props.mappings || []).map((m) => {
      const dev = m.deviceId ? devById.get(m.deviceId) : undefined
      const devName = dev?.name || ''
      const a = m.protocolAttributes
      const detail = `unit ${a?.slaveAddress ?? 1} | ${a?.functionCode ?? ''} @ ${a?.registerAddress ?? 0} [${a?.dataType ?? ''}]`
      return {
        id: m.id,
        title: m.name,
        subtitle: devName,
        meta: detail,
        deviceName: devName,
        deviceId: m.deviceId,
        searchText: `${m.name} ${devName} ${dev?.host ?? ''} ${detail}`.toLowerCase(),
      }
    }),
    dashboards: (props.dashboards || []).map((dash) => {
      const pollSec = Math.max(1, Math.round(dash.pollIntervalMs / 1000))
      const tileLabel = t('siteAdmin.subSiteImport.tileCount', { count: dash.widgets?.length || 0 })
      const pollLabel = t('siteAdmin.subSiteImport.pollSec', { n: pollSec })
      return {
        id: dash.id,
        title: dash.name,
        subtitle: tileLabel,
        meta: pollLabel,
        registerIds: dashboardRegisterIds(dash),
        searchText: `${dash.name} ${tileLabel} ${pollLabel}`.toLowerCase(),
      }
    }),
    history: (props.historyEntries || []).map((h) => {
      const m = mapById.get(h.registerMappingId)
      const dev = m?.deviceId ? devById.get(m.deviceId) : undefined
      const regName = m?.name || h.registerMappingId
      const devName = dev?.name || ''
      return {
        id: h.id,
        title: regName,
        subtitle: devName,
        meta: t('siteAdmin.subSiteImport.pollMeta', {
          poll: formatPollShort(h.pollIntervalSeconds, t),
          days: h.retentionDays,
        }),
        deviceName: devName,
        deviceId: m?.deviceId,
        registerIds: [h.registerMappingId],
        searchText: `${regName} ${devName} ${dev?.host ?? ''}`.toLowerCase(),
      }
    }),
    alarms: (props.alarmRules || []).map((r) => {
      const m = mapById.get(r.registerMappingId)
      const devName = r.deviceName || (m?.deviceId ? devById.get(m.deviceId)?.name : '') || ''
      const regName = r.registerName || m?.name || r.registerMappingId
      const cond = `${conditionSymbol(r.condition)} ${r.threshold}${r.unit ? ` ${r.unit}` : ''}`
      const sevLabel = t(`operator.alarms.severity.${r.severity}`)
      return {
        id: r.id,
        title: r.name,
        subtitle: devName ? `${regName} (${devName})` : regName,
        meta: `${cond} | ${sevLabel}`,
        deviceName: devName,
        deviceId: m?.deviceId,
        registerIds: [r.registerMappingId],
        searchText: `${r.name} ${regName} ${devName} ${r.severity} ${sevLabel} ${cond}`.toLowerCase(),
      }
    }),
  }
})

const confirmLabel = computed(() =>
  submitting.value
    ? t('siteAdmin.vconfExport.exporting')
    : t('siteAdmin.vconfExport.exportCount', { count: selectedCount.value }),
)

async function submitExport(sel: PickerSelection) {
  if (submitting.value) return
  submitting.value = true
  const body: Record<string, string[]> = {}
  if (sel.devices.length > 0) body.deviceIds = sel.devices
  if (sel.mappings.length > 0) body.registerMappingIds = sel.mappings
  if (sel.dashboards.length > 0) body.dashboardIds = sel.dashboards
  if (sel.history.length > 0) body.historyEntryIds = sel.history
  if (sel.alarms.length > 0) body.alarmRuleIds = sel.alarms

  try {
    const res = await apiRequest<VConfExportResult>(
      `/api/v1/webview/sites/${props.siteId}/operator/vconf/export`,
      {
        method: 'POST',
        body: JSON.stringify(body),
      },
    )
    const json = JSON.stringify(res.document, null, 2)
    const blob = new Blob([json], { type: 'application/json' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = res.filename || 'site-webview.vconf'
    document.body.appendChild(a)
    a.click()
    document.body.removeChild(a)
    URL.revokeObjectURL(url)
    toast.success(t('siteAdmin.vconfExport.exportedToast', { filename: a.download }))
    emit('close')
  } catch (err) {
    toast.error(err, t('siteAdmin.vconfExport.exportFailed'))
  } finally {
    submitting.value = false
  }
}
</script>

<template>
  <WebviewResourcePickerModal
    :open="open"
    :title="t('siteAdmin.vconfExport.title')"
    :subtitle="t('siteAdmin.vconfExport.subtitle')"
    :dataset="dataset"
    :initial-tab="initialTab"
    :default-select-all="true"
    :submitting="submitting"
    :empty-category-text="t('siteAdmin.vconfExport.emptyCategory')"
    :confirm-label="confirmLabel"
    confirm-icon="download"
    @close="emit('close')"
    @selection-change="(_sel, total) => (selectedCount = total)"
    @confirm="submitExport"
  />
</template>
