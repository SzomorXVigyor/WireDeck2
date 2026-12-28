<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import { ExternalLink, Monitor, Pencil } from 'lucide-vue-next'
import LoadErrorBanner from '../../components/LoadErrorBanner.vue'
import SiteStatusBanner from '../../components/SiteStatusBanner.vue'
import VncTargetFlags from '../../components/VncTargetFlags.vue'
import ViewLayoutSwitch from '../../components/ViewLayoutSwitch.vue'
import { useViewPrefs } from '../../composables/useViewPrefs'
import { apiRequest } from '../../services/api'
import { useSiteStore } from '../../stores/sites'
import type { VncTarget } from '../../types/vnc'

const { t } = useI18n()
const route = useRoute()
const siteStore = useSiteStore()
const { viewLayout } = useViewPrefs()
const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const isPortal = computed(() => site.value?.scopeType === 'PORTAL')
const canOperate = computed(() => siteStore.canOperateSite(siteId.value))
const editVncRoute = computed(() => `/sites/${siteId.value}/manage/vnc-targets`)

const targets = ref<VncTarget[]>([])
const loading = ref(false)
const error = ref('')

async function loadTargets() {
  loading.value = true
  error.value = ''
  try {
    const res = await apiRequest<{ targets: VncTarget[] }>(`/api/v1/vnc/sites/${siteId.value}/targets`)
    targets.value = res.targets || []
  } catch (err) {
    error.value = err instanceof Error ? err.message : t('operator.vnc.loadError')
  } finally {
    loading.value = false
  }
}

onMounted(loadTargets)
watch(siteId, loadTargets)

function sessionHref(targetId: string) {
  return `/sites/${encodeURIComponent(siteId.value)}/vnc/${encodeURIComponent(targetId)}`
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <SiteStatusBanner :site="site" page="vnc" />

    <div class="flex items-center justify-between gap-4">
      <div class="min-w-0">
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('operator.vnc.title') }}</h1>
        <p class="mt-0.5 hidden text-xs text-slate-400 sm:block">
          {{ t('operator.vnc.subtitle') }}
        </p>
      </div>
      <div v-if="targets.length > 0" class="flex shrink-0 items-center gap-3">
        <ViewLayoutSwitch />
        <RouterLink
          v-if="canOperate"
          :to="editVncRoute"
          class="inline-flex h-10 items-center justify-center gap-1.5 rounded-lg border border-slate-700/90 bg-slate-900/60 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 hover:text-white sm:h-9"
        >
          <Pencil class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('operator.vnc.edit') }}
        </RouterLink>
      </div>
    </div>

    <LoadErrorBanner v-if="error" :message="error" @retry="loadTargets" />

    <!-- Loading Skeleton -->
    <div
      v-if="loading && targets.length === 0"
      aria-busy="true"
      :aria-label="t('operator.vnc.loadingAria')"
      :class="viewLayout === 'cards' ? 'grid grid-cols-1 gap-3.5 sm:grid-cols-2 sm:gap-4 xl:grid-cols-3' : 'wd-list wd-rows'"
    >
      <div
        v-for="idx in 3"
        :key="idx"
        class="flex min-h-15 animate-pulse items-center justify-between gap-3 px-4 py-3"
        :class="{ 'wd-panel h-28': viewLayout === 'cards' }"
      >
        <div class="space-y-2">
          <div class="h-4 w-32 rounded bg-slate-800" />
          <div class="h-3 w-24 rounded bg-slate-800/70" />
        </div>
        <div class="h-4 w-20 rounded bg-slate-800" />
      </div>
    </div>

    <!-- Empty State -->
    <div
      v-else-if="!loading && !error && targets.length === 0"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <Monitor class="h-9 w-9 text-slate-600" aria-hidden="true" />
      <p class="mt-3 text-sm font-medium text-slate-200">{{ t('operator.vnc.emptyTitle') }}</p>
      <p v-if="!isPortal" class="mt-1 max-w-md text-xs text-slate-400">
        {{ t('operator.vnc.emptyOperatorHint') }}
      </p>
      <p v-else class="mt-1 max-w-md text-xs text-slate-400">
        {{ t('operator.vnc.emptyPortalHint') }}
      </p>
      <RouterLink
        v-if="canOperate"
        :to="editVncRoute"
        class="mt-4 inline-flex h-10 items-center gap-1.5 rounded-lg bg-amber-500 px-4 text-xs font-semibold text-slate-950 transition hover:bg-amber-400 sm:h-9"
      >
        <Pencil class="h-3.5 w-3.5" aria-hidden="true" />
        {{ t('operator.vnc.configureEndpoints') }}
      </RouterLink>
    </div>

    <!-- Endpoint cards -->
    <div v-else-if="targets.length > 0 && viewLayout === 'cards'" class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 sm:gap-4 xl:grid-cols-3">
      <a
        v-for="target in targets"
        :key="target.id"
        :href="sessionHref(target.id)"
        target="_blank"
        rel="noopener noreferrer"
        class="wd-card-interactive group flex flex-col justify-between rounded-lg border border-slate-800 bg-slate-900/60 p-4 hover:border-emerald-500/50 hover:bg-slate-900 sm:p-5"
      >
        <span class="flex items-start gap-3">
          <span class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-emerald-500/15 text-emerald-400">
            <Monitor class="h-5 w-5" aria-hidden="true" />
          </span>
          <span class="min-w-0 flex-1">
            <span class="block truncate text-sm font-semibold text-white" :title="target.name">{{ target.name }}</span>
            <span v-if="target.host" class="mt-0.5 block truncate font-mono text-xs text-slate-400">{{ target.host }}:{{ target.port }}</span>
          </span>
          <ExternalLink class="h-4 w-4 shrink-0 text-slate-500 transition group-hover:text-emerald-400" aria-hidden="true" />
        </span>
        <span class="mt-4 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-slate-800/80 pt-3 text-xs text-slate-400">
          <VncTargetFlags :target="target" />
          <span class="ml-auto shrink-0 font-medium text-emerald-300">{{ t('operator.vnc.openConsole') }}</span>
        </span>
      </a>
    </div>

    <!-- Endpoint list -->
    <div v-else-if="targets.length > 0" class="wd-list wd-rows">
      <a
        v-for="target in targets"
        :key="target.id"
        :href="sessionHref(target.id)"
        target="_blank"
        rel="noopener noreferrer"
        class="group flex min-h-15 items-center gap-3 px-4 py-2.5 transition hover:bg-slate-800/55"
      >
        <span class="min-w-0 flex-1 sm:flex sm:items-center sm:gap-4">
          <span class="block truncate text-sm font-medium text-slate-100 sm:w-72 sm:shrink-0" :title="target.name">{{ target.name }}</span>
          <span class="mt-0.5 flex min-w-0 flex-wrap items-center gap-x-3 gap-y-0.5 text-xs text-slate-400 sm:mt-0">
            <span v-if="target.host" class="truncate font-mono sm:w-44">{{ target.host }}:{{ target.port }}</span>
            <VncTargetFlags :target="target" />
          </span>
        </span>
        <span class="hidden shrink-0 text-xs font-medium text-emerald-300 sm:inline">{{ t('operator.vnc.openConsole') }}</span>
        <ExternalLink class="h-4 w-4 shrink-0 text-slate-500 transition group-hover:text-emerald-400" aria-hidden="true" />
      </a>
    </div>
  </div>
</template>
