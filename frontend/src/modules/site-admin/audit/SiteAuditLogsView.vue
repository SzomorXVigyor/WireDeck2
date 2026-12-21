<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { useI18n } from 'vue-i18n'
import { AlertTriangle, Monitor, RefreshCw, Search, Sliders } from 'lucide-vue-next'
import { apiRequest } from '../../../services/api'
import { useSiteStore } from '../../../stores/sites'
import { useToastStore } from '../../../stores/toast'
import type { VncSession, VncSessionsResponse } from '../../../types/vnc'
import type { WebviewWriteAudit, WebviewWriteAuditsResponse } from '../../../types/webview'
import CustomSelect from '../../../components/CustomSelect.vue'
import VncSessionsTable from './VncSessionsTable.vue'
import WebviewWriteAuditsTable from './WebviewWriteAuditsTable.vue'

type AuditTab = 'webview' | 'vnc'
type RoleFilter = 'ALL' | 'SITE_MEMBER' | 'SITE_OPERATOR'

const PAGE_LIMIT = 100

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
const vncUsersResolved = ref(true)
const vncHasMore = ref(false)
const vncNextBefore = ref<string | null>(null)
const vncError = ref<string | null>(null)
const vncLoadingMore = ref(false)

const writeAudits = ref<WebviewWriteAudit[]>([])
const webviewUsersResolved = ref(true)
const webviewHasMore = ref(false)
const webviewNextBefore = ref<string | null>(null)
const webviewError = ref<string | null>(null)
const webviewLoadingMore = ref(false)

const loading = ref(true)
const refreshing = ref(false)
let loadSeq = 0
let searchDebounce: number | null = null

const searchQuery = ref('')
const activeSearchQuery = ref('')
const roleFilter = ref<RoleFilter>('ALL')

const vncCountLabel = computed(() => (vncHasMore.value ? `${vncSessions.value.length}+` : String(vncSessions.value.length)))
const webviewCountLabel = computed(() =>
  webviewHasMore.value ? `${writeAudits.value.length}+` : String(writeAudits.value.length),
)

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

const activeTabError = computed(() => (activeTab.value === 'vnc' ? vncError.value : webviewError.value))
const activeTabHasRows = computed(() =>
  activeTab.value === 'vnc' ? vncSessions.value.length > 0 : writeAudits.value.length > 0,
)
const activeUsersResolved = computed(() =>
  activeTab.value === 'vnc' ? vncUsersResolved.value : webviewUsersResolved.value,
)

function buildQueryParams(before?: string | null): string {
  const params = new URLSearchParams()
  params.set('limit', String(PAGE_LIMIT))
  if (roleFilter.value !== 'ALL') {
    params.set('role', roleFilter.value)
  }
  const q = activeSearchQuery.value
  if (q.length >= 2) {
    params.set('q', q)
  }
  if (before) {
    params.set('before', before)
  }
  return params.toString()
}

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
  vncError.value = null
  webviewError.value = null

  if (!site.value || site.value.id !== targetSiteId) {
    await siteStore.fetchSingleSite(targetSiteId)
    if (isStale()) return
  }

  const s = siteStore.byId(targetSiteId)
  if (activeTab.value === 'webview' && !s?.webviewEnabled && s?.vncEnabled) {
    activeTab.value = 'vnc'
  } else if (activeTab.value === 'vnc' && !s?.vncEnabled && s?.webviewEnabled) {
    activeTab.value = 'webview'
  }

  const qs = buildQueryParams()
  const tasks: Promise<void>[] = []
  let firstErr: unknown = null

  if (s?.vncEnabled) {
    tasks.push(
      apiRequest<VncSessionsResponse>(`/api/v1/vnc/sites/${targetSiteId}/operator/sessions?${qs}`)
        .then((res) => {
          if (isStale()) return
          vncSessions.value = res.sessions || []
          vncUsersResolved.value = res.usersResolved !== false
          vncHasMore.value = Boolean(res.hasMore)
          vncNextBefore.value = res.nextBefore ?? null
          vncError.value = null
        })
        .catch((err) => {
          if (isStale()) return
          vncError.value = err instanceof Error ? err.message : t('siteAdmin.auditLogs.toasts.loadFailed')
          firstErr = firstErr ?? err
        }),
    )
  } else {
    vncSessions.value = []
    vncHasMore.value = false
    vncNextBefore.value = null
  }

  if (s?.webviewEnabled) {
    tasks.push(
      apiRequest<WebviewWriteAuditsResponse>(`/api/v1/webview/sites/${targetSiteId}/operator/write-audits?${qs}`)
        .then((res) => {
          if (isStale()) return
          writeAudits.value = res.entries || []
          webviewUsersResolved.value = res.usersResolved !== false
          webviewHasMore.value = Boolean(res.hasMore)
          webviewNextBefore.value = res.nextBefore ?? null
          webviewError.value = null
        })
        .catch((err) => {
          if (isStale()) return
          webviewError.value = err instanceof Error ? err.message : t('siteAdmin.auditLogs.toasts.loadFailed')
          firstErr = firstErr ?? err
        }),
    )
  } else {
    writeAudits.value = []
    webviewHasMore.value = false
    webviewNextBefore.value = null
  }

  await Promise.all(tasks)
  if (isStale()) return

  if (firstErr) {
    toast.error(firstErr, t('siteAdmin.auditLogs.toasts.loadFailed'))
  }

  loading.value = false
  refreshing.value = false
}

async function loadMoreVnc() {
  if (!vncHasMore.value || !vncNextBefore.value || vncLoadingMore.value) return
  const targetSiteId = siteId.value
  const seq = loadSeq
  vncLoadingMore.value = true
  try {
    const qs = buildQueryParams(vncNextBefore.value)
    const res = await apiRequest<VncSessionsResponse>(`/api/v1/vnc/sites/${targetSiteId}/operator/sessions?${qs}`)
    if (seq !== loadSeq || targetSiteId !== siteId.value) return
    const existing = new Set(vncSessions.value.map((s) => s.id))
    const nextRows = (res.sessions || []).filter((s) => !existing.has(s.id))
    vncSessions.value = [...vncSessions.value, ...nextRows]
    if (res.usersResolved === false) vncUsersResolved.value = false
    vncHasMore.value = Boolean(res.hasMore)
    vncNextBefore.value = res.nextBefore ?? null
  } catch (err) {
    toast.error(err, t('siteAdmin.auditLogs.toasts.loadFailed'))
  } finally {
    vncLoadingMore.value = false
  }
}

async function loadMoreWebview() {
  if (!webviewHasMore.value || !webviewNextBefore.value || webviewLoadingMore.value) return
  const targetSiteId = siteId.value
  const seq = loadSeq
  webviewLoadingMore.value = true
  try {
    const qs = buildQueryParams(webviewNextBefore.value)
    const res = await apiRequest<WebviewWriteAuditsResponse>(
      `/api/v1/webview/sites/${targetSiteId}/operator/write-audits?${qs}`,
    )
    if (seq !== loadSeq || targetSiteId !== siteId.value) return
    const existing = new Set(writeAudits.value.map((e) => e.id))
    const nextRows = (res.entries || []).filter((e) => !existing.has(e.id))
    writeAudits.value = [...writeAudits.value, ...nextRows]
    if (res.usersResolved === false) webviewUsersResolved.value = false
    webviewHasMore.value = Boolean(res.hasMore)
    webviewNextBefore.value = res.nextBefore ?? null
  } catch (err) {
    toast.error(err, t('siteAdmin.auditLogs.toasts.loadFailed'))
  } finally {
    webviewLoadingMore.value = false
  }
}

onMounted(() => {
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
  activeTab.value = resolveInitialTab()
  void loadAuditLogs(false)
})

onBeforeUnmount(() => {
  if (searchDebounce !== null) {
    window.clearTimeout(searchDebounce)
  }
})

watch(siteId, () => {
  vncSessions.value = []
  writeAudits.value = []
  vncHasMore.value = false
  webviewHasMore.value = false
  vncNextBefore.value = null
  webviewNextBefore.value = null
  vncError.value = null
  webviewError.value = null
  searchQuery.value = ''
  activeSearchQuery.value = ''
  roleFilter.value = 'ALL'
  void loadAuditLogs(false)
})

watch(roleFilter, () => {
  void loadAuditLogs(true)
})

watch(searchQuery, (val) => {
  if (searchDebounce !== null) {
    window.clearTimeout(searchDebounce)
    searchDebounce = null
  }
  const trimmed = val.trim()
  // Require at least 2 characters before firing a server search; clearing resets immediately.
  const nextQuery = trimmed.length >= 2 ? trimmed : ''
  if (nextQuery === activeSearchQuery.value) {
    return
  }
  const delay = nextQuery === '' ? 150 : 500
  searchDebounce = window.setTimeout(() => {
    activeSearchQuery.value = nextQuery
    void loadAuditLogs(true)
  }, delay)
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
            {{ t('siteAdmin.auditLogs.tabs.vnc', { count: vncCountLabel }) }}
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
            {{ t('siteAdmin.auditLogs.tabs.webview', { count: webviewCountLabel }) }}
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
        v-if="!loading && !activeTabError && !activeUsersResolved"
        role="status"
        class="flex items-center gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3.5 py-2.5 text-xs text-amber-200"
      >
        <AlertTriangle class="h-3.5 w-3.5 shrink-0 text-amber-300" aria-hidden="true" />
        <span>{{ t('siteAdmin.auditLogs.usersUnresolvedNotice') }}</span>
      </div>

      <div
        v-if="activeTabError && !activeTabHasRows"
        role="alert"
        class="flex flex-col items-start justify-between gap-3 rounded-xl border border-rose-500/30 bg-rose-500/10 p-4 text-xs text-rose-200 sm:flex-row sm:items-center"
      >
        <span>{{ activeTabError }}</span>
        <button
          type="button"
          class="inline-flex h-10 shrink-0 items-center rounded-lg border border-rose-500/40 bg-rose-500/20 px-3.5 text-xs font-medium text-rose-100 transition hover:bg-rose-500/30 sm:h-8"
          @click="loadAuditLogs(false)"
        >
          {{ t('common.actions.retry') }}
        </button>
      </div>

      <div v-else-if="loading && !activeTabHasRows" aria-busy="true" class="space-y-3">
        <div class="h-44 animate-pulse rounded-xl border border-slate-800 bg-slate-900/60" />
      </div>

      <template v-else>
        <VncSessionsTable
          v-if="activeTab === 'vnc' && vncEnabled"
          :sessions="vncSessions"
          :users-resolved="vncUsersResolved"
          :has-more="vncHasMore"
          :loading-more="vncLoadingMore"
          @load-more="loadMoreVnc"
        />
        <WebviewWriteAuditsTable
          v-else-if="activeTab === 'webview' && webviewEnabled"
          :entries="writeAudits"
          :is-sub-site="isSubSite"
          :users-resolved="webviewUsersResolved"
          :has-more="webviewHasMore"
          :loading-more="webviewLoadingMore"
          @load-more="loadMoreWebview"
        />
      </template>
    </template>
  </div>
</template>
