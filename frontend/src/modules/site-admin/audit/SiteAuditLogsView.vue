<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { Monitor, RefreshCw, Search, Sliders } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { VncSession } from '../../../types/vnc'
import type { WebviewWriteAudit } from '../../../types/webview'
import { formatUserActor } from '../../../utils/userDisplay'
import CustomSelect from '../../../components/CustomSelect.vue'
import VncSessionsTable from './VncSessionsTable.vue'
import WebviewWriteAuditsTable from './WebviewWriteAuditsTable.vue'

type AuditTab = 'webview' | 'vnc'
type RoleFilter = 'ALL' | 'SITE_MEMBER' | 'SITE_OPERATOR'

const route = useRoute()
const router = useRouter()
const siteStore = useSiteStore()
const toast = useToastStore()
const { t } = useI18n()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const isSubSite = computed(() => site.value?.scopeType === 'PORTAL')

const vncEnabled = computed(() => Boolean(site.value?.vncEnabled))
const webviewEnabled = computed(() => Boolean(site.value?.webviewEnabled))

const vncSessions = ref<VncSession[]>([])
const writeAudits = ref<WebviewWriteAudit[]>([])
const loading = ref(true)
const refreshing = ref(false)
const loadError = ref<string | null>(null)
let loadSeq = 0

const searchQuery = ref('')
const roleFilter = ref<RoleFilter>('ALL')

const roleOptions = computed(() => [
  { value: 'ALL', label: t('siteAdmin.auditLogs.filters.allRoles') },
  { value: 'SITE_MEMBER', label: t('siteAdmin.auditLogs.roles.member') },
  { value: 'SITE_OPERATOR', label: t('siteAdmin.auditLogs.roles.operator') },
])

function resolveInitialTab(): AuditTab {
  const q = typeof route.query.tab === 'string' ? route.query.tab : ''
  if (q === 'vnc' && vncEnabled.value) return 'vnc'
  if (q === 'webview' && webviewEnabled.value) return 'webview'
  if (vncEnabled.value) return 'vnc'
  if (webviewEnabled.value) return 'webview'
  return 'vnc'
}

const activeTab = ref<AuditTab>(resolveInitialTab())

function selectTab(tab: AuditTab) {
  activeTab.value = tab
  if (route.query.tab !== tab) {
    void router.replace({ query: { ...route.query, tab } })
  }
}

const filteredVncSessions = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const role = roleFilter.value
  return vncSessions.value.filter((s) => {
    if (role !== 'ALL' && s.userRole !== role) return false
    if (!q) return true
    return (
      formatUserActor(s.userEmail, s.userId, t).toLowerCase().includes(q) ||
      s.userId.toLowerCase().includes(q) ||
      (s.targetName || '').toLowerCase().includes(q) ||
      (s.portalName || '').toLowerCase().includes(q) ||
      (s.closeReason || '').toLowerCase().includes(q)
    )
  })
})

const filteredWriteAudits = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  const role = roleFilter.value
  return writeAudits.value.filter((a) => {
    if (role !== 'ALL' && a.userRole !== role) return false
    if (!q) return true
    return (
      formatUserActor(a.userEmail, a.userId, t).toLowerCase().includes(q) ||
      a.userId.toLowerCase().includes(q) ||
      (a.registerName || '').toLowerCase().includes(q) ||
      (a.deviceName || '').toLowerCase().includes(q) ||
      (a.portalName || '').toLowerCase().includes(q) ||
      (a.errorMessage || '').toLowerCase().includes(q)
    )
  })
})

async function loadAuditLogs(silent = false) {
  const targetSiteId = siteId.value
  if (!targetSiteId) return
  const seq = ++loadSeq
  const isStale = () => seq !== loadSeq || targetSiteId !== siteId.value

  if (silent) {
    refreshing.value = true
  } else {
    loading.value = true
  }
  loadError.value = null

  if (!site.value || site.value.id !== targetSiteId) {
    await siteStore.fetchSingleSite(targetSiteId)
    if (isStale()) return
  }

  const s = siteStore.byId(targetSiteId)
  // Keep active tab aligned with enabled services on the site.
  if (activeTab.value === 'webview' && !s?.webviewEnabled && s?.vncEnabled) {
    activeTab.value = 'vnc'
  } else if (activeTab.value === 'vnc' && !s?.vncEnabled && s?.webviewEnabled) {
    activeTab.value = 'webview'
  }

  const tasks: Promise<void>[] = []
  let firstErr: unknown = null

  if (s?.vncEnabled) {
    tasks.push(
      apiRequest<{ sessions: VncSession[] }>(`/api/v1/vnc/sites/${targetSiteId}/operator/sessions?limit=200`)
        .then((res) => {
          if (!isStale()) vncSessions.value = res.sessions || []
        })
        .catch((err) => {
          if (!isStale()) firstErr = firstErr ?? err
        }),
    )
  } else {
    vncSessions.value = []
  }

  if (s?.webviewEnabled) {
    tasks.push(
      apiRequest<{ entries: WebviewWriteAudit[] }>(`/api/v1/webview/sites/${targetSiteId}/operator/write-audits?limit=200`)
        .then((res) => {
          if (!isStale()) writeAudits.value = res.entries || []
        })
        .catch((err) => {
          if (!isStale()) firstErr = firstErr ?? err
        }),
    )
  } else {
    writeAudits.value = []
  }

  await Promise.all(tasks)
  if (isStale()) return

  if (firstErr) {
    loadError.value = firstErr instanceof Error ? firstErr.message : t('siteAdmin.auditLogs.toasts.loadFailed')
    toast.error(firstErr, t('siteAdmin.auditLogs.toasts.loadFailed'))
  }

  loading.value = false
  refreshing.value = false
}

onMounted(() => {
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  activeTab.value = resolveInitialTab()
  void loadAuditLogs(false)
})

watch(siteId, () => {
  vncSessions.value = []
  writeAudits.value = []
  searchQuery.value = ''
  roleFilter.value = 'ALL'
  void loadAuditLogs(false)
})

watch(
  () => route.query.tab,
  (tab) => {
    if (tab === 'vnc' && vncEnabled.value) activeTab.value = 'vnc'
    else if (tab === 'webview' && webviewEnabled.value) activeTab.value = 'webview'
  },
)
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('siteAdmin.auditLogs.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">{{ t('siteAdmin.auditLogs.subtitle') }}</p>
      </div>
      <button
        v-if="vncEnabled || webviewEnabled"
        type="button"
        :disabled="loading || refreshing"
        class="hidden h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 disabled:opacity-50 sm:inline-flex"
        @click="loadAuditLogs(true)"
      >
        <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': refreshing }" aria-hidden="true" />
        {{ t('siteAdmin.auditLogs.refresh') }}
      </button>
    </div>

    <div
      v-if="!loading && !vncEnabled && !webviewEnabled"
      class="rounded-xl border border-slate-800 bg-slate-900/60 p-6 text-center text-xs text-slate-400"
    >
      {{ t('siteAdmin.auditLogs.noServicesEnabled') }}
    </div>

    <template v-else>
      <!-- Tabs -->
      <div class="relative border-b border-slate-800">
        <div
          role="tablist"
          class="no-scrollbar -mx-4 flex items-center gap-1.5 overflow-x-auto px-4 pb-3 sm:mx-0 sm:flex-wrap sm:gap-2 sm:px-0"
        >
          <button
            v-if="vncEnabled"
            type="button"
            role="tab"
            :aria-selected="activeTab === 'vnc'"
            class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
            :class="activeTab === 'vnc' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
            @click="selectTab('vnc')"
          >
            <Monitor class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            {{ t('siteAdmin.auditLogs.tabs.vnc', { count: filteredVncSessions.length }) }}
          </button>
          <button
            v-if="webviewEnabled"
            type="button"
            role="tab"
            :aria-selected="activeTab === 'webview'"
            class="inline-flex h-10 shrink-0 items-center gap-1.5 rounded-lg px-3 text-xs font-medium transition sm:h-8"
            :class="activeTab === 'webview' ? 'bg-amber-500/20 text-amber-200' : 'text-slate-400 hover:bg-slate-800 hover:text-white'"
            @click="selectTab('webview')"
          >
            <Sliders class="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
            {{ t('siteAdmin.auditLogs.tabs.webview', { count: filteredWriteAudits.length }) }}
          </button>
        </div>
      </div>

      <!-- Filters -->
      <div class="flex flex-col gap-2.5 sm:flex-row sm:items-center">
        <div class="relative flex-1">
          <Search class="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
          <input
            v-model="searchQuery"
            type="search"
            :placeholder="t('siteAdmin.auditLogs.filters.searchPlaceholder')"
            :aria-label="t('siteAdmin.auditLogs.filters.searchPlaceholder')"
            class="h-10 w-full rounded-lg border border-slate-700 bg-slate-900 pr-3 pl-9 text-xs text-slate-100 placeholder-slate-500 transition focus:border-amber-500/60 focus:outline-none sm:h-9"
          />
        </div>
        <div class="w-full sm:w-48">
          <CustomSelect
            v-model="roleFilter"
            :options="roleOptions"
            :aria-label="t('siteAdmin.auditLogs.filters.roleAria')"
          />
        </div>
      </div>

      <div
        v-if="loadError && vncSessions.length === 0 && writeAudits.length === 0"
        role="alert"
        class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
      >
        <span>{{ loadError }}</span>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
          @click="loadAuditLogs(false)"
        >
          {{ t('common.actions.retry') }}
        </button>
      </div>

      <div v-else-if="loading && vncSessions.length === 0 && writeAudits.length === 0" aria-busy="true" class="space-y-3">
        <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      </div>

      <template v-else>
        <VncSessionsTable
          v-if="activeTab === 'vnc' && vncEnabled"
          :sessions="filteredVncSessions"
          :is-sub-site="isSubSite"
        />
        <WebviewWriteAuditsTable
          v-else-if="activeTab === 'webview' && webviewEnabled"
          :entries="filteredWriteAudits"
          :is-sub-site="isSubSite"
        />
      </template>
    </template>
  </div>
</template>
