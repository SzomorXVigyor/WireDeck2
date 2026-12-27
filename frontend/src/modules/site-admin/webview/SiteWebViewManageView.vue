<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Bell, Cpu, Database, Download, LayoutGrid, Sliders, Upload } from 'lucide-vue-next'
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
  WebviewWidget,
} from '../../../types/webview'
import { subnetPlaceholderIp } from '../../../utils/format'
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
const siteLimits = computed(() => site.value?.limits)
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
    const [dRes, mRes, dbRes, hRes, aRes] = await Promise.all([
      apiRequest<{ devices: WebviewDevice[] }>(`/api/v1/webview/sites/${siteId.value}/operator/devices`),
      apiRequest<{ mappings: RegisterMapping[] }>(`/api/v1/webview/sites/${siteId.value}/operator/mappings`),
      apiRequest<{ dashboards: WebviewDashboard[] }>(`/api/v1/webview/sites/${siteId.value}/operator/dashboards`),
      apiRequest<{ entries: HistoryEntry[] }>(`/api/v1/webview/sites/${siteId.value}/operator/history-entries`),
      apiRequest<{ rules: AlarmRule[] }>(`/api/v1/webview/sites/${siteId.value}/operator/alarm-rules`),
    ])
    devices.value = dRes.devices || []
    mappings.value = mRes.mappings || []
    dashboards.value = dbRes.dashboards || []
    historyEntries.value = hRes.entries || []
    alarmRules.value = aRes.rules || []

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
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div class="min-w-0">
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.webviewManage.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ isSubSite ? t('siteAdmin.webviewManage.subtitleSubSite') : t('siteAdmin.webviewManage.subtitle') }}
        </p>
      </div>
      <button
        v-if="isSubSite"
        type="button"
        class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 self-start rounded-lg bg-amber-500 px-3.5 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9 sm:self-auto"
        @click="openImportModal(activeTab)"
      >
        <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importFromParent') }}
      </button>
      <div v-else class="flex flex-wrap items-center gap-2 self-start sm:self-auto">
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800/80 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 hover:text-white sm:h-9"
          @click="vconfImportModalOpen = true"
        >
          <Upload class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.importConfig') }}
        </button>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-800/80 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-700 hover:text-white sm:h-9"
          @click="vconfExportModalOpen = true"
        >
          <Download class="h-3.5 w-3.5" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.exportConfig') }}
        </button>
      </div>
    </div>

    <!-- Tabs (horizontally scrollable strip with fade on mobile, wrapped on sm+) -->
    <div class="relative border-b border-slate-800">
      <div
        role="tablist"
        class="no-scrollbar -mx-4 flex items-center gap-1.5 overflow-x-auto px-4 pb-3 pr-8 sm:mx-0 sm:flex-wrap sm:gap-2 sm:px-0 sm:pr-0"
      >
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'devices'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'devices' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('devices')"
        >
          <Cpu class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.devices', { count: devices.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'mappings'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'mappings' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('mappings')"
        >
          <Sliders class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.mappings', { count: mappings.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'dashboards'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'dashboards' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('dashboards')"
        >
          <LayoutGrid class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.dashboards', { count: dashboards.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'history'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'history' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('history')"
        >
          <Database class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.history', { count: historyEntries.length }) }}
        </button>
        <button
          type="button"
          role="tab"
          :aria-selected="activeTab === 'alarms'"
          class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
          :class="activeTab === 'alarms' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
          @click="selectTab('alarms')"
        >
          <Bell class="h-3.5 w-3.5 shrink-0" aria-hidden="true" /> {{ t('siteAdmin.webviewManage.tabs.alarms', { count: alarmRules.length }) }}
        </button>
      </div>
      <div
        aria-hidden="true"
        class="pointer-events-none absolute inset-y-0 -right-4 bottom-3 w-8 bg-gradient-to-l from-slate-950 to-transparent sm:hidden"
      />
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
      <div class="divide-y divide-slate-800/70 overflow-hidden rounded-xl border border-slate-800 bg-slate-900/60">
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
      :on-reload="loadAll"
      @open-import="openImportModal"
      @request-delete="handleRequestDelete"
    />

    <RegistersTab
      v-else-if="activeTab === 'mappings'"
      :site-id="siteId"
      :is-sub-site="isSubSite"
      :devices="devices"
      :mappings="mappings"
      :device-map="deviceMap"
      :max-registers="siteLimits?.maxRegisters"
      :test-results="testResults"
      :on-reload="loadAll"
      :on-test-result="handleTestResult"
      @open-import="openImportModal"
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
      :min-history-poll-seconds="siteLimits?.minHistoryPollSeconds"
      :max-history-retention-days="siteLimits?.maxHistoryRetentionDays"
      :on-reload="loadAll"
      @open-import="openImportModal"
      @request-delete="handleRequestDelete"
    />

    <AlarmsTab
      v-else-if="activeTab === 'alarms'"
      :site-id="siteId"
      :is-sub-site="isSubSite"
      :alarm-rules="alarmRules"
      :has-mappings="mappings.length > 0"
      :on-reload="loadAll"
      @open-import="openImportModal"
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
