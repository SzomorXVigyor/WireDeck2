<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  ArrowLeft,
  Cpu,
  ExternalLink,
  Layers,
  RefreshCw,
  Settings,
  Share2,
  ShieldCheck,
  Users,
} from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useToastStore } from '../../stores/toast'
import type { Site, SiteRuntimeMetricsResponse } from '../../types/iam'
import type { AlarmSummary } from '../../types/webview'
import AdminSiteVpnPanel from '../../components/AdminSiteVpnPanel.vue'
import ConfirmActionModal, { type PendingConfirmAction } from '../../components/ConfirmActionModal.vue'
import LoadErrorBanner from '../../components/LoadErrorBanner.vue'
import PageActions from '../../components/PageActions.vue'
import StatusBadge from '../../components/StatusBadge.vue'
import MembersTab from './site/MembersTab.vue'
import MetricsTab from './site/MetricsTab.vue'
import ServicesTab from './site/ServicesTab.vue'
import SettingsTab from './site/SettingsTab.vue'
import SubSitesTab from './site/SubSitesTab.vue'
import WireguardTab from './site/WireguardTab.vue'

const { t } = useI18n()

type SiteTab = 'metrics' | 'services' | 'wireguard' | 'sub-sites' | 'members' | 'settings'

const tabs = computed<{ id: SiteTab; label: string; icon: typeof Activity }[]>(() => [
  { id: 'metrics', label: t('platformAdmin.siteDetail.tabs.metrics'), icon: Activity },
  { id: 'services', label: t('platformAdmin.siteDetail.tabs.services'), icon: Layers },
  { id: 'wireguard', label: t('platformAdmin.siteDetail.tabs.wireguard'), icon: ShieldCheck },
  { id: 'sub-sites', label: t('platformAdmin.siteDetail.tabs.subSites'), icon: Share2 },
  { id: 'members', label: t('platformAdmin.siteDetail.tabs.members'), icon: Users },
  { id: 'settings', label: t('platformAdmin.siteDetail.tabs.settings'), icon: Settings },
])

const route = useRoute()
const router = useRouter()
const toast = useToastStore()

const siteId = computed(() => String(route.params.siteId || ''))

function parseTab(val: unknown): SiteTab {
  const s = typeof val === 'string' ? val : ''
  if (s === 'services' || s === 'wireguard' || s === 'sub-sites' || s === 'members' || s === 'settings') return s
  return 'metrics'
}

const activeTab = ref<SiteTab>(parseTab(route.query.tab))

function setTab(tab: SiteTab) {
  activeTab.value = tab
  void router.replace({ query: { ...route.query, tab } })
  if (tab === 'metrics') {
    void loadMetrics(true)
    startPolling()
  } else {
    stopPolling()
  }
}

watch(
  () => route.query.tab,
  (q) => {
    const next = parseTab(q)
    if (next !== activeTab.value) activeTab.value = next
  },
)

// Core site + live runtime metrics state
const siteFull = ref<Site | null>(null)
const data = ref<SiteRuntimeMetricsResponse | null>(null)
const alarmSummary = ref<AlarmSummary>({
  activeCount: 0,
  activeCritical: 0,
  activeWarning: 0,
  activeInfo: 0,
  unacknowledgedCount: 0,
  unacknowledgedCritical: 0,
  unacknowledgedWarning: 0,
  unacknowledgedInfo: 0,
})
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref<string | null>(null)

/** Held while the name or a service switch is saved: both requests carry all of them. */
const savingSettings = ref(false)

const pendingConfirm = ref<PendingConfirmAction | null>(null)
const confirmingAction = ref(false)

async function executePendingConfirm() {
  if (!pendingConfirm.value || confirmingAction.value) return
  const action = pendingConfirm.value
  confirmingAction.value = true
  try {
    await action.run()
    pendingConfirm.value = null
  } finally {
    confirmingAction.value = false
  }
}

let pollTimer: number | null = null

const site = computed<Site | null>(() => {
  if (!data.value && !siteFull.value) return null
  if (siteFull.value && data.value?.site) {
    return {
      ...siteFull.value,
      ...data.value.site,
      wireguard: siteFull.value.wireguard ?? data.value.site.wireguard,
    }
  }
  return siteFull.value ?? data.value?.site ?? null
})

function applySite(updated: Site) {
  siteFull.value = updated
  if (data.value) {
    data.value = { ...data.value, site: { ...data.value.site, ...updated } }
  }
}

async function loadSiteRecord() {
  if (!siteId.value) return
  try {
    siteFull.value = await apiRequest<Site>(`/api/v1/iam/sites/${siteId.value}`)
  } catch (err) {
    if (!data.value) {
      loadError.value = err instanceof Error ? err.message : t('platformAdmin.siteDetail.toast.loadSiteFailed')
    }
  }
}

async function loadMetrics(silent = false) {
  if (!siteId.value) return
  if (silent) {
    refreshing.value = true
  } else {
    loading.value = true
  }
  try {
    const res = await apiRequest<SiteRuntimeMetricsResponse>(`/api/v1/iam/admin/sites/${siteId.value}/metrics`)
    data.value = res
    loadError.value = null

    if (res.site.webviewEnabled) {
      try {
        const aRes = await apiRequest<{ summary: AlarmSummary }>(
          `/api/v1/webview/sites/${siteId.value}/alarms?state=ACTIVE&limit=1`,
        )
        alarmSummary.value = aRes.summary || {
          activeCount: 0,
          activeCritical: 0,
          activeWarning: 0,
          activeInfo: 0,
          unacknowledgedCount: 0,
          unacknowledgedCritical: 0,
          unacknowledgedWarning: 0,
          unacknowledgedInfo: 0,
        }
      } catch {
        // Keep last summary on transient error
      }
    } else {
      alarmSummary.value = {
        activeCount: 0,
        activeCritical: 0,
        activeWarning: 0,
        activeInfo: 0,
        unacknowledgedCount: 0,
        unacknowledgedCritical: 0,
        unacknowledgedWarning: 0,
        unacknowledgedInfo: 0,
      }
    }
  } catch (err) {
    const msg = err instanceof Error ? err.message : t('platformAdmin.siteDetail.toast.loadMetricsFailed')
    loadError.value = msg
    if (!silent) {
      toast.error(err, t('platformAdmin.siteDetail.toast.loadMetricsFailed'))
    }
  } finally {
    loading.value = false
    refreshing.value = false
  }
}

async function loadAll() {
  await Promise.all([loadSiteRecord(), loadMetrics(false)])
}

function startPolling() {
  stopPolling()
  if (activeTab.value !== 'metrics') return
  pollTimer = window.setInterval(() => {
    if (!document.hidden && !refreshing.value && activeTab.value === 'metrics') {
      void loadMetrics(true)
    }
  }, 5000)
}

function stopPolling() {
  if (pollTimer !== null) {
    window.clearInterval(pollTimer)
    pollTimer = null
  }
}

watch(siteId, () => {
  siteFull.value = null
  data.value = null
  // The tab that held it is gone and can no longer release it.
  savingSettings.value = false
  void loadAll()
})

onMounted(() => {
  void loadAll()
  startPolling()
})

onUnmounted(stopPolling)
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Top navigation & action bar -->
    <div class="wd-page-head">
      <div class="min-w-0 space-y-1.5">
        <div class="hidden flex-wrap items-center gap-2 text-xs text-slate-400 lg:flex">
          <RouterLink
            to="/admin/sites"
            class="inline-flex items-center gap-1 text-slate-400 transition hover:text-white"
          >
            <ArrowLeft class="h-3.5 w-3.5" />
            {{ t('platformAdmin.sites.title') }}
          </RouterLink>
          <span class="text-slate-600">/</span>
          <span class="truncate font-mono text-slate-300">{{ site?.slug || siteId }}</span>
        </div>

        <div class="flex flex-wrap items-baseline gap-x-3 gap-y-1">
          <h1 class="truncate text-lg font-semibold tracking-tight text-white sm:text-xl">
            {{ site?.name || t('platformAdmin.siteDetail.defaultTitle') }}
          </h1>
          <StatusBadge v-if="site" :status="site.status" class="max-lg:hidden" />
          <span
            v-if="site"
            class="hidden text-xs text-slate-300 lg:inline"
          >
            {{ site.isActive ? t('common.status.ACTIVE') : t('common.status.STOPPED') }}
          </span>
          <span
            v-if="site?.webviewEnabled"
            class="hidden text-xs text-sky-300 lg:inline-flex"
          >
            WebView
          </span>
          <span
            v-if="site?.vncEnabled"
            class="hidden text-xs text-emerald-300 lg:inline-flex"
          >
            WebVNC
          </span>
        </div>
      </div>

      <PageActions :title="site?.name" :status="site?.status">
        <RouterLink
          :to="`/admin/runners/${siteId}`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25 sm:h-9"
        >
          <Cpu class="h-3.5 w-3.5" aria-hidden="true" />
          <span>{{ t('platformAdmin.siteDetail.tunnelMetrics') }}</span>
        </RouterLink>
        <RouterLink
          v-if="site"
          :to="`/sites/${site.id}/overview`"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-9"
        >
          <ExternalLink class="h-3.5 w-3.5" aria-hidden="true" />
          <span>{{ t('platformAdmin.subSiteDetail.operatorView') }}</span>
        </RouterLink>
        <template v-if="activeTab === 'metrics'">
          <button
            type="button"
            class="hidden h-9 items-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 lg:inline-flex"
            :disabled="refreshing"
            @click="loadMetrics(true)"
          >
            <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': refreshing }" aria-hidden="true" />
            <span>{{ t('common.actions.refresh') }}</span>
          </button>
        </template>
      </PageActions>
    </div>

    <!-- Common Site Sub-Page Tabs -->
    <div role="tablist" :aria-label="t('platformAdmin.siteDetail.tabsAria')" v-active-tab class="wd-tabs wd-page-tabs">
      <button
        v-for="tab in tabs"
        :key="tab.id"
        type="button"
        role="tab"
        :aria-selected="activeTab === tab.id"
        class="wd-tab"
        @click="setTab(tab.id)"
      >
        {{ tab.label }}
      </button>
    </div>

    <!-- Loading skeleton -->
    <div v-if="loading && !site" aria-busy="true" class="space-y-4">
      <div class="h-24 animate-pulse wd-panel" />
      <div class="h-44 animate-pulse wd-panel" />
    </div>

    <!-- Load error -->
    <LoadErrorBanner v-else-if="loadError && !site" :title="t('platformAdmin.siteDetail.unableToLoad')" :message="loadError" @retry="loadAll" />

    <template v-else-if="site">
      <MetricsTab v-if="activeTab === 'metrics'" :site="site" :data="data" :alarm-summary="alarmSummary" />

      <AdminSiteVpnPanel
        v-if="activeTab === 'wireguard' && site.vpnMode === 'MANAGED'"
        :site-id="site.id"
        :site-limits="site.limits"
      />

      <!-- Unsaved input, loaded lists and running requests survive a change of tab. -->
      <KeepAlive>
        <ServicesTab
          v-if="activeTab === 'services'"
          v-model:saving="savingSettings"
          :site="site"
          @updated="applySite"
          @confirm="pendingConfirm = $event"
        />
        <WireguardTab
          v-else-if="activeTab === 'wireguard' && site.vpnMode !== 'MANAGED'"
          :site="site"
          @updated="applySite"
          @refresh="loadMetrics(true)"
        />
        <SubSitesTab v-else-if="activeTab === 'sub-sites'" :site="site" />
        <MembersTab v-else-if="activeTab === 'members'" :site-id="site.id" />
        <SettingsTab
          v-else-if="activeTab === 'settings'"
          v-model:saving="savingSettings"
          :site="site"
          @updated="applySite"
          @refresh="loadMetrics(true)"
          @confirm="pendingConfirm = $event"
        />
      </KeepAlive>
    </template>

    <ConfirmActionModal
      :open="pendingConfirm !== null"
      :title="pendingConfirm?.title || ''"
      :item-name="pendingConfirm?.itemName"
      :description="pendingConfirm?.description || ''"
      :confirm-label="pendingConfirm?.confirmLabel"
      :tone="pendingConfirm?.tone"
      :busy="confirmingAction"
      @close="pendingConfirm = null"
      @confirm="executePendingConfirm"
    />
  </div>
</template>
