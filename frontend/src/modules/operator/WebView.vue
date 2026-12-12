<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { LayoutGrid, Pencil } from 'lucide-vue-next'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import { useToastStore } from '../../stores/toast'
import { useWebviewStore } from '../../stores/webview'
import type { RegisterMapping, WebviewDashboard, WebviewWorkspace } from '../../types/webview'
import { extractWidgetMappingIds } from '../../utils/tiles'
import DashboardTileGrid from '../../components/webview/DashboardTileGrid.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const siteId = computed(() => String(route.params.siteId || ''))
const routeDashboardId = computed(() => (typeof route.params.dashboardId === 'string' ? route.params.dashboardId : ''))
const siteStore = useSiteStore()
const toast = useToastStore()
const webviewStore = useWebviewStore()

const workspace = ref<WebviewWorkspace | null>(null)
const loading = ref(false)

const canOperate = computed(() => siteStore.canOperateSite(siteId.value))
const isPortal = computed(() => siteStore.byId(siteId.value)?.scopeType === 'PORTAL')

const mappingsById = computed<Record<string, RegisterMapping>>(() => {
  const out: Record<string, RegisterMapping> = {}
  for (const m of workspace.value?.mappings || []) {
    out[m.id] = m
  }
  return out
})

const activeDashboard = computed<WebviewDashboard | null>(() => {
  const list = workspace.value?.dashboards || []
  if (list.length === 0) return null
  if (routeDashboardId.value) {
    const found = list.find((d) => d.id === routeDashboardId.value)
    if (found) return found
  }
  return list.find((d) => d.isDefault) ?? list[0]
})

const editDashboardRoute = computed(() => {
  const query: Record<string, string> = { tab: 'dashboards' }
  if (activeDashboard.value?.id) {
    query.dashboard = activeDashboard.value.id
  }
  return {
    path: `/sites/${siteId.value}/manage/webview`,
    query,
  }
})

function syncSubscriptions() {
  const dash = activeDashboard.value
  if (!dash || !siteId.value) {
    webviewStore.disconnect()
    return
  }
  const uniqueIds = new Set<string>()
  for (const w of dash.widgets) {
    for (const id of extractWidgetMappingIds(w)) {
      if (id && mappingsById.value[id]) {
        uniqueIds.add(id)
      }
    }
  }
  webviewStore.connect(siteId.value, Array.from(uniqueIds), dash.pollIntervalMs || 1000)
}

async function loadWorkspace() {
  if (!siteId.value) return
  loading.value = true
  try {
    const data = await apiRequest<WebviewWorkspace>(`/api/v1/webview/sites/${siteId.value}/workspace`)
    workspace.value = data
    if (data.dashboards.length > 0 && !routeDashboardId.value) {
      const target = data.dashboards.find((d) => d.isDefault) ?? data.dashboards[0]
      await router.replace(`/sites/${siteId.value}/webview/${target.id}`)
    }
    syncSubscriptions()
  } catch (err) {
    toast.error(err, t('operator.webview.loadError'))
  } finally {
    loading.value = false
  }
}

// On WebView, only surface errors (no noisy success toasts on routine control writes).
async function handleWrite(mappingId: string, value: number, pulseMs?: number) {
  try {
    await webviewStore.writeValue(siteId.value, mappingId, value, pulseMs)
  } catch (err) {
    const name = mappingsById.value[mappingId]?.name
    toast.error(
      err,
      name ? t('operator.webview.writeNamedFailed', { name }) : t('operator.webview.writeFailed'),
    )
  }
}

const reportedBadErrors = new Set<string>()

watch(
  () => webviewStore.samples,
  (samplesMap) => {
    const dash = activeDashboard.value
    if (!dash || !samplesMap) return
    const activeIds = new Set<string>()
    for (const w of dash.widgets) {
      for (const id of extractWidgetMappingIds(w)) {
        activeIds.add(id)
      }
    }
    const currentBadKeys = new Set<string>()
    for (const id of activeIds) {
      const sample = samplesMap[id]
      if (!sample) continue
      if (sample.quality === 'BAD') {
        const msg = sample.error?.trim() || t('operator.webview.telemetryReadFailed')
        const mapping = mappingsById.value[id]
        const key = `${mapping?.deviceId || id}:${msg}`
        currentBadKeys.add(key)
        if (!reportedBadErrors.has(key)) {
          reportedBadErrors.add(key)
          toast.error(msg, t('operator.webview.connectionProblem'))
        }
      }
    }
    for (const key of Array.from(reportedBadErrors)) {
      if (!currentBadKeys.has(key)) {
        reportedBadErrors.delete(key)
      }
    }
  },
)

onMounted(loadWorkspace)
watch(siteId, () => {
  reportedBadErrors.clear()
  void loadWorkspace()
})
watch(routeDashboardId, () => {
  reportedBadErrors.clear()
  syncSubscriptions()
})
onUnmounted(() => {
  webviewStore.disconnect()
})
</script>

<template>
  <div class="w-full space-y-4 sm:space-y-5">
    <!-- Loading Skeleton -->
    <div
      v-if="loading && !workspace"
      aria-busy="true"
      :aria-label="t('operator.webview.loadingAria')"
      class="space-y-4 sm:space-y-5"
    >
      <div class="flex items-center justify-between gap-3 border-b border-slate-800/80 pb-3">
        <div class="flex items-center gap-2">
          <div class="h-10 w-28 animate-pulse rounded-lg bg-slate-900 sm:h-9" />
          <div class="h-10 w-32 animate-pulse rounded-lg bg-slate-900/70 sm:h-9" />
        </div>
        <div v-if="canOperate" class="h-10 w-20 animate-pulse rounded-lg bg-slate-900 sm:h-9" />
      </div>
      <div class="grid grid-cols-2 gap-3 sm:grid-cols-4 lg:grid-cols-6">
        <div
          v-for="idx in 6"
          :key="idx"
          class="h-[138px] animate-pulse rounded-lg border border-slate-800/80 bg-slate-900/50"
        />
      </div>
    </div>

    <template v-else>
      <!-- Horizontal Dashboard Selector Bar + Edit CTA -->
      <div
        v-if="workspace && workspace.dashboards.length > 0"
        class="flex items-center justify-between gap-3 border-b border-slate-800/80 pb-3"
      >
        <div class="relative min-w-0 flex-1">
          <nav
            :aria-label="t('operator.webview.dashboardsAria')"
            class="no-scrollbar flex items-center gap-2 overflow-x-auto pr-4"
          >
            <RouterLink
              v-for="d in workspace.dashboards"
              :key="d.id"
              :to="`/sites/${siteId}/webview/${d.id}`"
              :title="d.name"
              class="inline-flex h-10 shrink-0 items-center gap-2 rounded-lg border px-3.5 text-xs font-medium transition sm:h-9"
              :class="
                activeDashboard?.id === d.id
                  ? 'border-sky-500/60 bg-sky-500/15 text-sky-200'
                  : 'border-slate-800 bg-slate-900/70 text-slate-300 hover:border-slate-700 hover:bg-slate-800/80 hover:text-white'
              "
            >
              <LayoutGrid class="h-3.5 w-3.5 shrink-0" />
              <span class="max-w-[180px] truncate sm:max-w-[240px]">{{ d.name }}</span>
            </RouterLink>
          </nav>
          <div
            aria-hidden="true"
            class="pointer-events-none absolute inset-y-0 right-0 w-6 bg-gradient-to-l from-slate-950 to-transparent"
          />
        </div>

        <RouterLink
          v-if="canOperate"
          :to="editDashboardRoute"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-amber-500/45 bg-amber-500/15 px-3 text-xs font-medium leading-none text-amber-200 transition hover:bg-amber-500/25 sm:h-9"
        >
          <Pencil class="h-3.5 w-3.5" />
          {{ t('operator.webview.edit') }}
        </RouterLink>
      </div>

      <!-- Empty State -->
      <div
        v-if="!loading && (!workspace || workspace.dashboards.length === 0)"
        class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
      >
        <LayoutGrid class="h-9 w-9 text-slate-700" />
        <p class="mt-3 text-sm font-medium text-slate-300">{{ t('operator.webview.emptyTitle') }}</p>
        <p v-if="!isPortal" class="mt-1 max-w-md text-xs text-slate-500">
          {{ t('operator.webview.emptyOperatorHint') }}
        </p>
        <p v-else class="mt-1 max-w-md text-xs text-slate-500">
          {{ t('operator.webview.emptyPortalHint') }}
        </p>
        <RouterLink
          v-if="canOperate"
          :to="editDashboardRoute"
          class="mt-4 inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
        >
          <Pencil class="h-3.5 w-3.5" />
          {{ t('operator.webview.configureDashboards') }}
        </RouterLink>
      </div>

      <!-- Active Dashboard Tile Grid -->
      <DashboardTileGrid
        v-else-if="activeDashboard"
        :widgets="activeDashboard.widgets"
        :site-id="siteId"
        :layout="activeDashboard.layout"
        :mappings-by-id="mappingsById"
        :samples="webviewStore.samples"
        :editing="false"
        @write="(mid, val, pulse) => handleWrite(mid, val, pulse)"
      />
    </template>
  </div>
</template>
