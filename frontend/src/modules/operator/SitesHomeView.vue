<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertCircle,
  Bell,
  ChevronRight,
  Eye,
  EyeOff,
  Search,
  Server,
  Shield,
  X,
} from 'lucide-vue-next'
import StatusBadge from '../../components/StatusBadge.vue'
import ViewLayoutSwitch from '../../components/ViewLayoutSwitch.vue'
import { useViewPrefs } from '../../composables/useViewPrefs'
import { useAlarmStore } from '../../stores/alarms'
import { useAuthStore } from '../../stores/auth'
import { useSiteStore } from '../../stores/sites'
import type { Site, SiteStatus } from '../../types/iam'

const { t } = useI18n()
const siteStore = useSiteStore()
const alarmStore = useAlarmStore()
const auth = useAuthStore()
const { viewLayout, hideSubSites, setHideSubSites } = useViewPrefs()

const searchQuery = ref('')

const filteredSites = computed<Site[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return siteStore.listedSites
  return siteStore.listedSites.filter((site) => siteStore.displayName(site).toLowerCase().includes(q))
})

const showSkeleton = computed(() => !siteStore.loaded || (siteStore.loading && siteStore.sites.length === 0))

function siteIconTint(status: SiteStatus): string {
  switch (status) {
    case 'ONLINE':
      return 'bg-emerald-500/15 text-emerald-400'
    case 'DEGRADED':
      return 'bg-amber-500/15 text-amber-400'
    case 'OFFLINE':
      return 'bg-rose-500/15 text-rose-400'
    default:
      return 'bg-slate-800 text-slate-400'
  }
}

function siteCardTone(status: SiteStatus): string {
  if (status === 'OFFLINE') return 'border-rose-500/35 bg-rose-500/[0.04] hover:border-rose-400/60'
  if (status === 'DEGRADED') return 'border-amber-500/35 bg-amber-500/[0.04] hover:border-amber-400/60'
  return 'border-slate-800 bg-slate-900/60 hover:border-sky-500/50'
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Page Header -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between sm:gap-4">
      <div class="shrink-0">
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('operator.sitesHome.title') }}</h1>
        <p class="mt-0.5 hidden text-xs text-slate-400 sm:block">
          {{ t('operator.sitesHome.subtitle') }}
        </p>
      </div>
      <div v-if="siteStore.sites.length > 0" class="flex min-w-0 flex-1 items-center gap-2.5 sm:justify-end sm:gap-3">
        <div class="relative min-w-0 flex-1 sm:max-w-64">
          <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
          <input
            v-model="searchQuery"
            type="text"
            :aria-label="t('operator.sitesHome.searchAria')"
            :placeholder="t('operator.sitesHome.searchPlaceholder')"
            class="h-10 w-full rounded-lg border border-slate-700 bg-slate-950 pl-8 pr-10 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-9 sm:pr-9"
          />
          <button
            v-if="searchQuery"
            type="button"
            :aria-label="t('common.actions.clearSearch')"
            class="absolute right-1 top-1/2 flex h-9 w-9 -translate-y-1/2 items-center justify-center rounded-md text-slate-400 hover:bg-slate-800/70 hover:text-white sm:right-1.5 sm:h-7 sm:w-7"
            @click="searchQuery = ''"
          >
            <X class="h-3.5 w-3.5" aria-hidden="true" />
          </button>
        </div>
        <button
          v-if="siteStore.nestedSubSiteIds.size > 0"
          type="button"
          :title="hideSubSites ? t('operator.sitesHome.showSubSites') : t('operator.sitesHome.hideSubSites')"
          class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700/90 bg-slate-900/60 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800 hover:text-white sm:h-9"
          @click="setHideSubSites(!hideSubSites)"
        >
          <component :is="hideSubSites ? Eye : EyeOff" class="h-3.5 w-3.5" aria-hidden="true" />
          <span class="max-sm:sr-only">{{ hideSubSites ? t('operator.sitesHome.showSubSites') : t('operator.sitesHome.hideSubSites') }}</span>
        </button>
        <ViewLayoutSwitch />
      </div>
    </div>

    <!-- Error Banner -->
    <div
      v-if="siteStore.error"
      role="alert"
      class="flex flex-col justify-between gap-3 rounded-lg border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200 sm:flex-row sm:items-center"
    >
      <div class="flex items-center gap-2.5">
        <AlertCircle class="h-4 w-4 shrink-0 text-rose-400" />
        <span>{{ siteStore.error }}</span>
      </div>
      <button
        type="button"
        class="inline-flex h-10 shrink-0 items-center justify-center rounded-lg border border-rose-500/40 bg-rose-500/15 px-3.5 font-medium text-rose-200 transition hover:bg-rose-500/25 sm:h-8 sm:px-3"
        @click="siteStore.fetchSites()"
      >
        {{ t('common.actions.retry') }}
      </button>
    </div>

    <!-- Loading Skeleton -->
    <div
      v-if="showSkeleton"
      aria-busy="true"
      :aria-label="t('operator.sitesHome.loadingAria')"
      :class="viewLayout === 'cards' ? 'grid grid-cols-1 gap-3.5 sm:grid-cols-2 sm:gap-4 xl:grid-cols-3' : 'wd-list wd-rows'"
    >
      <span class="sr-only">{{ t('operator.sitesHome.loadingSr') }}</span>
      <div
        v-for="idx in 3"
        :key="idx"
        class="flex min-h-15 animate-pulse items-center justify-between gap-3 px-4"
        :class="{ 'wd-panel h-20': viewLayout === 'cards' }"
      >
        <div class="h-4 w-40 rounded bg-slate-800" />
        <div class="h-3 w-16 rounded bg-slate-800" />
      </div>
    </div>

    <!-- Empty State: No Sites Assigned -->
    <div
      v-else-if="siteStore.sites.length === 0"
      role="status"
      class="wd-panel px-6 py-14 text-center"
    >
      <Server class="mx-auto h-10 w-10 text-slate-600" />
      <h2 class="mt-4 text-lg font-semibold text-white">{{ t('operator.sitesHome.emptyTitle') }}</h2>
      <p class="mt-2 text-sm text-slate-400">
        {{ t('operator.sitesHome.emptyMessage') }}
      </p>
      <RouterLink
        v-if="auth.isPlatformAdmin"
        to="/admin/sites"
        class="mt-6 inline-flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-500 px-4 py-2.5 text-sm font-medium text-white transition hover:bg-indigo-400 sm:w-auto sm:py-2"
      >
        <Shield class="h-4 w-4" />
        {{ t('operator.sitesHome.onboardFirst') }}
      </RouterLink>
    </div>

    <!-- No search match -->
    <div v-else-if="filteredSites.length === 0" role="status" class="wd-panel flex flex-col items-center px-6 py-14 text-center">
      <h2 class="text-sm font-semibold text-white">{{ t('operator.sitesHome.noMatchesTitle') }}</h2>
      <p class="mt-1 text-xs text-slate-400">{{ t('operator.sitesHome.noMatchesMessage') }}</p>
      <button
        v-if="searchQuery.trim().length > 0"
        type="button"
        class="mt-4 inline-flex h-10 items-center rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-8 sm:px-3"
        @click="searchQuery = ''"
      >
        {{ t('common.actions.clearSearch') }}
      </button>
    </div>

    <!-- Site cards -->
    <div v-else-if="viewLayout === 'cards'" class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 sm:gap-4 xl:grid-cols-3">
      <RouterLink
        v-for="site in filteredSites"
        :key="site.id"
        :to="siteStore.defaultSiteRoute(site)"
        class="wd-card-interactive group flex flex-wrap items-center gap-x-3 gap-y-2.5 rounded-lg border p-4 hover:bg-slate-900 sm:p-5"
        :class="siteCardTone(site.status)"
      >
        <span class="flex min-w-40 flex-1 items-center gap-3">
          <span class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg" :class="siteIconTint(site.status)">
            <Server class="h-5 w-5" aria-hidden="true" />
          </span>
          <h2 class="min-w-0 truncate text-sm font-semibold text-white" :title="siteStore.displayName(site)">
            {{ siteStore.displayName(site) }}
          </h2>
        </span>
        <span class="ml-auto flex shrink-0 items-center gap-2.5">
          <span v-if="!site.isActive" class="shrink-0 text-xs text-slate-400">
            {{ t('operator.sitesHome.inactiveBadge') }}
          </span>
          <span
            v-if="siteStore.canViewAlarms(site) && alarmStore.siteActiveCount(site.id) > 0"
            :title="t('operator.sitesHome.activeAlarmTooltip', alarmStore.siteActiveCount(site.id))"
            class="inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold leading-none tabular-nums"
            :class="alarmStore.siteActiveBadgeSoftClass(site.id)"
          >
            <Bell class="h-3 w-3 shrink-0" aria-hidden="true" />
            {{ alarmStore.siteActiveCount(site.id) }}
          </span>
          <StatusBadge :status="site.status" />
        </span>
      </RouterLink>
    </div>

    <!-- Site list -->
    <div v-else class="wd-list wd-rows">
      <RouterLink
        v-for="site in filteredSites"
        :key="site.id"
        :to="siteStore.defaultSiteRoute(site)"
        class="group flex min-h-15 items-center gap-3 px-4 py-2.5 transition hover:bg-slate-800/55"
      >
        <h2 class="min-w-0 flex-1 truncate text-sm font-medium text-slate-100" :title="siteStore.displayName(site)">
          {{ siteStore.displayName(site) }}
        </h2>
        <span v-if="!site.isActive" class="shrink-0 text-xs text-slate-400">
          {{ t('operator.sitesHome.inactiveBadge') }}
        </span>
        <span
          v-if="siteStore.canViewAlarms(site) && alarmStore.siteActiveCount(site.id) > 0"
          :title="t('operator.sitesHome.activeAlarmTooltip', alarmStore.siteActiveCount(site.id))"
          class="inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold leading-none tabular-nums"
          :class="alarmStore.siteActiveBadgeSoftClass(site.id)"
        >
          <Bell class="h-3 w-3 shrink-0" aria-hidden="true" />
          {{ alarmStore.siteActiveCount(site.id) }}
        </span>
        <StatusBadge :status="site.status" class="shrink-0 sm:w-24" />
        <ChevronRight class="h-4 w-4 shrink-0 text-slate-500" aria-hidden="true" />
      </RouterLink>
    </div>
  </div>
</template>
