<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Download, Upload } from '@lucide/vue'
import { apiRequest } from '../../../services/api'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type {
  AlarmRule,
  HistoryEntry,
  RegisterMapping,
  TelemetrySample,
  WebviewDashboard,
  WebviewDevice,
  WebviewLimits,
  WebviewWidget,
} from '../../../types/webview'
import { subnetPlaceholderIp } from '../../../utils/format'
import PageActions from '../../../components/PageActions.vue'
import DeleteConfirmModal from '../../../components/DeleteConfirmModal.vue'
import SubSiteImportModal, { type ImportEntityType } from '../../../components/webview/SubSiteImportModal.vue'
import SiteVConfExportModal from '../../../components/webview/SiteVConfExportModal.vue'
import SiteVConfImportModal from '../../../components/webview/SiteVConfImportModal.vue'
import DevicesTab from './DevicesTab.vue'
import RegistersTab from './RegistersTab.vue'
import DashboardsTab from './DashboardsTab.vue'
import HistoryTab from './HistoryTab.vue'
import AlarmsTab from './AlarmsTab.vue'
import type { WebviewDeleteRequest } from './types'

const route = useRoute()
const router = useRouter()
const siteStore = useSiteStore()
const toast = useToastStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const isSubSite = computed(() => site.value?.scopeType === 'PORTAL')
const deviceHostPlaceholder = computed(() =>
  subnetPlaceholderIp(site.value?.wireguard?.lanSubnets ?? site.value?.lanSubnets),
)

type TabKey = 'devices' | 'mappings' | 'dashboards' | 'history' | 'alarms'
const VALID_TABS: TabKey[] = ['devices', 'mappings', 'dashboards', 'history', 'alarms']

function resolveRouteTab(): TabKey {
  const q = typeof route.query.tab === 'string' ? route.query.tab : ''
  return (VALID_TABS as string[]).includes(q) ? (q as TabKey) : 'devices'
}

const activeTab = ref<TabKey>(resolveRouteTab())
const initialLoading = ref(true)
const selectedDashId = ref('')

function selectTab(tab: TabKey) {
  activeTab.value = tab
  if (route.query.tab !== tab) {
    void router.replace({ query: { ...route.query, tab } })
  }
}

const devices = ref<WebviewDevice[]>([])
const mappings = ref<RegisterMapping[]>([])
const dashboards = ref<WebviewDashboard[]>([])
const historyEntries = ref<HistoryEntry[]>([])
const alarmRules = ref<AlarmRule[]>([])
const limits = ref<WebviewLimits | null>(null)
// A full list disables its add buttons. Only history keys show a counter, the other numbers are on the Metrics page.
const atLimit = computed(() => {
  const l = limits.value
  return {
    devices: l !== null && devices.value.length >= l.maxDevices,
    mappings: l !== null && mappings.value.length >= l.maxRegisters,
    dashboards: l !== null && dashboards.value.length >= l.maxDashboards,
    history: l !== null && historyEntries.value.length >= l.maxHistoryEntries,
    alarms: l !== null && alarmRules.value.length >= l.maxAlarmRules,
  }
})
const tabs = computed<{ id: TabKey; label: string; count: number }[]>(() => [
  { id: 'devices', label: t('siteAdmin.webviewManage.tabs.devices'), count: devices.value.length },
  { id: 'mappings', label: t('siteAdmin.webviewManage.tabs.mappings'), count: mappings.value.length },
  { id: 'dashboards', label: t('siteAdmin.webviewManage.tabs.dashboards'), count: dashboards.value.length },
  { id: 'history', label: t('siteAdmin.webviewManage.tabs.history'), count: historyEntries.value.length },
  { id: 'alarms', label: t('siteAdmin.webviewManage.tabs.alarms'), count: alarmRules.value.length },
])
const testResults = ref<Record<string, TelemetrySample>>({})

function handleTestResult(mappingId: string, sample: TelemetrySample) {
  testResults.value = { ...testResults.value, [mappingId]: sample }
}

function handleSelectDashId(id: string) {
  selectedDashId.value = id
}

function handleDashboardsReordered(ordered: WebviewDashboard[]) {
  dashboards.value = ordered
}

function handleDashboardWidgetsUpdated(dashId: string, widgets: WebviewWidget[]) {
  dashboards.value = dashboards.value.map((d) => (d.id === dashId ? { ...d, widgets } : d))
}

const deviceMap = computed<Record<string, WebviewDevice>>(() => {
  const m: Record<string, WebviewDevice> = {}
  for (const d of devices.value) m[d.id] = d
  return m
})

const mappingMap = computed<Record<string, RegisterMapping>>(() => {
  const m: Record<string, RegisterMapping> = {}
  for (const r of mappings.value) m[r.id] = r
  return m
})

const importModalOpen = ref(false)
const importModalEntity = ref<ImportEntityType>('devices')
const vconfExportModalOpen = ref(false)
const vconfImportModalOpen = ref(false)

function openImportModal(entity: ImportEntityType) {
  importModalEntity.value = entity
  importModalOpen.value = true
}

const deleteModal = ref<{
  open: boolean
  title: string
  itemName: string
  description: string
  onConfirm: (() => Promise<void>) | null
}>({
  open: false,
  title: '',
  itemName: '',
  description: '',
  onConfirm: null,
})

function handleRequestDelete(req: WebviewDeleteRequest) {
  deleteModal.value = {
    open: true,
    title: req.title,
    itemName: req.itemName,
    description: req.description,
    onConfirm: req.onConfirm,
  }
}

async function runDeleteConfirm() {
  const fn = deleteModal.value.onConfirm
  deleteModal.value.open = false
  if (fn) await fn()
}

async function loadAll() {
  try {
    const [dRes, mRes, dbRes, hRes, aRes, lRes] = await Promise.all([
      apiRequest<{ devices: WebviewDevice[] }>(`/api/v1/webview/sites/${siteId.value}/operator/devices`),
      apiRequest<{ mappings: RegisterMapping[] }>(`/api/v1/webview/sites/${siteId.value}/operator/mappings`),
      apiRequest<{ dashboards: WebviewDashboard[] }>(`/api/v1/webview/sites/${siteId.value}/operator/dashboards`),
      apiRequest<{ entries: HistoryEntry[] }>(`/api/v1/webview/sites/${siteId.value}/operator/history-entries`),
      apiRequest<{ rules: AlarmRule[] }>(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`),
      // Without the limits the buttons stay enabled and the server decides. Sub-sites are read-only and have none.
      isSubSite.value
        ? null
        : apiRequest<WebviewLimits>(`/api/v1/webview/sites/${siteId.value}/operator/limits`).catch(() => null),
    ])
    devices.value = dRes.devices || []
    mappings.value = mRes.mappings || []
    dashboards.value = dbRes.dashboards || []
    historyEntries.value = hRes.entries || []
    alarmRules.value = aRes.rules || []
    limits.value = lRes

    const queryDashId = typeof route.query.dashboard === 'string' ? route.query.dashboard : ''
    if (!selectedDashId.value && queryDashId && dashboards.value.some((d) => d.id === queryDashId)) {
      selectedDashId.value = queryDashId
    } else if (dashboards.value.length > 0 && !dashboards.value.some((d) => d.id === selectedDashId.value)) {
      selectedDashId.value = dashboards.value[0].id
    }
  } catch (err) {
    toast.error(err, t('siteAdmin.webviewManage.toasts.loadFailed'))
  } finally {
    initialLoading.value = false
  }
}

onMounted(() => {
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  void loadAll()
})

watch(siteId, () => {
  testResults.value = {}
  void loadAll()
})
watch(
  () => [route.query.tab, route.query.dashboard] as const,
  ([tabParam, dashParam]) => {
    if (typeof tabParam === 'string' && (VALID_TABS as string[]).includes(tabParam)) {
      activeTab.value = tabParam as TabKey
    }
    if (typeof dashParam === 'string' && dashParam && dashboards.value.some((d) => d.id === dashParam)) {
      selectedDashId.value = dashParam
    }
  },
)
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <div class="wd-page-head">
      <div class="min-w-0">
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.webviewManage.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ isSubSite ? t('siteAdmin.webviewManage.subtitleSubSite') : t('siteAdmin.webviewManage.subtitle') }}
        </p>
      </div>
      <PageActions>
        <button
          v-if="isSubSite"
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
          @click="openImportModal(activeTab)"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" /> <span>{{ t('siteAdmin.webviewManage.importFromParent') }}</span>
        </button>
        <template v-else>
          <button type="button" class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700/90 bg-slate-900/60 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 hover:text-white sm:h-9" @click="vconfImportModalOpen = true">
            <Upload class="h-3.5 w-3.5" aria-hidden="true" /> <span>{{ t('siteAdmin.webviewManage.importConfig') }}</span>
          </button>
          <button type="button" class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700/90 bg-slate-900/60 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 hover:text-white sm:h-9" @click="vconfExportModalOpen = true">
            <Download class="h-3.5 w-3.5" aria-hidden="true" /> <span>{{ t('siteAdmin.webviewManage.exportConfig') }}</span>
          </button>
        </template>
      </PageActions>
    </div>

    <div role="tablist" v-active-tab class="wd-tabs wd-page-tabs">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="activeTab === tab.id"
        class="wd-tab"
        @click="selectTab(tab.id)"
      >
        {{ tab.label }}
        <span class="font-mono text-[11px] tabular-nums text-slate-500">{{ tab.count }}</span>
      </button>
    </div>

    <!-- Initial Loading Skeleton -->
    <div
      v-if="initialLoading"
      aria-busy="true"
      :aria-label="t('siteAdmin.webviewManage.loadingAria')"
      class="space-y-4"
    >
      <div class="flex items-center justify-between gap-3">
        <div class="space-y-2">
          <div class="h-4 w-36 animate-pulse rounded bg-slate-800" />
          <div class="h-3 w-64 max-w-full animate-pulse rounded bg-slate-800/70" />
        </div>
        <div class="h-9 w-28 animate-pulse rounded-lg bg-slate-800" />
      </div>
      <div class="divide-y divide-slate-800/70 wd-list">
        <div v-for="idx in 4" :key="idx" class="flex animate-pulse items-center justify-between gap-4 p-4">
          <div class="min-w-0 flex-1 space-y-2">
            <div class="h-4 w-40 rounded bg-slate-800" />
            <div class="h-3 w-56 max-w-full rounded bg-slate-800/70" />
          </div>
          <div class="h-7 w-20 shrink-0 rounded bg-slate-800" />
        </div>
      </div>
    </div>

    <DevicesTab
      v-else-if="activeTab === 'devices'"
      :site-id="siteId"
      :is-sub-site="isSubSite"
      :devices="devices"
      :host-placeholder="deviceHostPlaceholder"
      :at-limit="atLimit.devices"
      :on-reload="loadAll"
      @request-delete="handleRequestDelete"
    />

    <RegistersTab
      v-else-if="activeTab === 'mappings'"
      :site-id="siteId"
      :is-sub-site="isSubSite"
      :devices="devices"
      :mappings="mappings"
      :device-map="deviceMap"
      :test-results="testResults"
      :at-limit="atLimit.mappings"
      :on-reload="loadAll"
      :on-test-result="handleTestResult"
      @request-delete="handleRequestDelete"
    />

    <DashboardsTab
      v-else-if="activeTab === 'dashboards'"
      :selected-dash-id="selectedDashId"
      :site-id="siteId"
      :is-sub-site="isSubSite"
      :devices="devices"
      :mappings="mappings"
      :dashboards="dashboards"
      :mapping-map="mappingMap"
      :at-limit="atLimit.dashboards"
      :max-tiles="limits?.maxWidgetsPerDashboard"
      :on-reload="loadAll"
      :on-select-dash-id="handleSelectDashId"
      :on-dashboards-reordered="handleDashboardsReordered"
      :on-dashboard-widgets-updated="handleDashboardWidgetsUpdated"
      @open-import="openImportModal"
      @request-delete="handleRequestDelete"
    />

    <HistoryTab
      v-else-if="activeTab === 'history'"
      :site-id="siteId"
      :is-sub-site="isSubSite"
      :devices="devices"
      :mappings="mappings"
      :history-entries="historyEntries"
      :device-map="deviceMap"
      :mapping-map="mappingMap"
      :at-limit="atLimit.history"
      :max-history-entries="limits?.maxHistoryEntries"
      :min-history-poll-seconds="limits?.minHistoryPollSeconds"
      :max-history-retention-days="limits?.maxHistoryRetentionDays"
      :on-reload="loadAll"
      @request-delete="handleRequestDelete"
    />

    <AlarmsTab
      v-else-if="activeTab === 'alarms'"
      :site-id="siteId"
      :is-sub-site="isSubSite"
      :devices="devices"
      :mapping-map="mappingMap"
      :alarm-rules="alarmRules"
      :has-mappings="mappings.length > 0"
      :at-limit="atLimit.alarms"
      :on-reload="loadAll"
      @request-delete="handleRequestDelete"
    />

    <!-- Sub-Site Import from Parent Modal -->
    <SubSiteImportModal
      :open="importModalOpen"
      :site-id="siteId"
      :initial-tab="importModalEntity"
      :on-imported="loadAll"
      @close="importModalOpen = false"
    />

    <!-- Physical Site .vconf Export / Import Modals -->
    <SiteVConfExportModal
      v-if="!isSubSite"
      :open="vconfExportModalOpen"
      :site-id="siteId"
      :devices="devices"
      :mappings="mappings"
      :dashboards="dashboards"
      :history-entries="historyEntries"
      :alarm-rules="alarmRules"
      :initial-tab="activeTab"
      @close="vconfExportModalOpen = false"
    />
    <SiteVConfImportModal
      v-if="!isSubSite"
      :open="vconfImportModalOpen"
      :site-id="siteId"
      :initial-tab="activeTab"
      :on-imported="loadAll"
      @close="vconfImportModalOpen = false"
    />

    <!-- Delete Confirmation Modal -->
    <DeleteConfirmModal
      :open="deleteModal.open"
      :title="deleteModal.title"
      :item-name="deleteModal.itemName"
      :description="deleteModal.description"
      @close="deleteModal.open = false"
      @confirm="runDeleteConfirm"
    />
  </div>
</template>
