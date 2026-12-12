<script setup lang="ts">
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  AlertCircle,
  Bell,
  Search,
  Server,
  Shield,
  X,
} from 'lucide-vue-next'
import StatusBadge from '../../components/StatusBadge.vue'
import { useAlarmStore } from '../../stores/alarms'
import { useAuthStore } from '../../stores/auth'
import { useSiteStore } from '../../stores/sites'
import type { Site, SiteStatus } from '../../types/iam'

const { t } = useI18n()
const siteStore = useSiteStore()
const alarmStore = useAlarmStore()
const auth = useAuthStore()

const searchQuery = ref('')

const filteredSites = computed<Site[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return siteStore.sites
  return siteStore.sites.filter((site) => siteStore.displayName(site).toLowerCase().includes(q))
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

function siteCardTone(site: Site): string {
  if (site.status === 'OFFLINE') {
    return 'border-rose-500/35 bg-rose-500/[0.04] hover:border-rose-400/60 hover:bg-slate-900'
  }
  if (site.status === 'DEGRADED') {
    return 'border-amber-500/35 bg-amber-500/[0.04] hover:border-amber-400/60 hover:bg-slate-900'
  }
  if (siteStore.canViewAlarms(site) && alarmStore.siteActiveCount(site.id) > 0) {
    const s = alarmStore.siteSummary(site.id)
    if (s.activeCritical > 0) {
      return 'border-rose-500/35 bg-slate-900/75 hover:border-rose-400/60 hover:bg-slate-900'
    }
    if (s.activeWarning > 0) {
      return 'border-amber-500/35 bg-slate-900/75 hover:border-amber-400/60 hover:bg-slate-900'
    }
    return 'border-sky-500/35 bg-slate-900/75 hover:border-sky-400/60 hover:bg-slate-900'
  }
  return 'border-slate-800 bg-slate-900/70 hover:border-sky-500/50 hover:bg-slate-900'
}
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Page Header -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('operator.sitesHome.title') }}</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          {{ t('operator.sitesHome.subtitle') }}
        </p>
      </div>

      <div v-if="siteStore.sites.length > 0" class="relative w-full shrink-0 sm:w-64">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" aria-hidden="true" />
        <input
          v-model="searchQuery"
          type="text"
          :aria-label="t('operator.sitesHome.searchAria')"
          :placeholder="t('operator.sitesHome.searchPlaceholder')"
          class="h-11 w-full rounded-lg border border-slate-800 bg-slate-900/80 pl-8 pr-10 text-xs text-white placeholder-slate-500 focus:border-sky-500 sm:h-9 sm:pr-9"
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
    </div>

    <!-- Error Banner -->
    <div
      v-if="siteStore.error"
      role="alert"
      class="flex flex-col justify-between gap-3 rounded-xl border border-rose-500/40 bg-rose-500/10 px-4 py-3 text-xs text-rose-200 sm:flex-row sm:items-center"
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
      class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-3 sm:gap-4"
    >
      <span class="sr-only">{{ t('operator.sitesHome.loadingSr') }}</span>
      <div
        v-for="idx in 3"
        :key="idx"
        class="flex animate-pulse items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5"
      >
        <div class="flex items-center gap-3">
          <div class="h-10 w-10 rounded-lg bg-slate-800" />
          <div class="h-4 w-32 rounded bg-slate-800" />
        </div>
        <div class="h-5 w-16 rounded-full bg-slate-800" />
      </div>
    </div>

    <!-- Empty State: No Sites Assigned -->
    <div
      v-else-if="siteStore.sites.length === 0"
      role="status"
      class="mx-auto mt-6 max-w-md rounded-2xl border border-slate-800 bg-slate-900/60 p-6 text-center sm:mt-14 sm:p-8"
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

    <!-- Empty State: Search Mismatch -->
    <div
      v-else-if="filteredSites.length === 0"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <Search class="h-8 w-8 text-slate-600" aria-hidden="true" />
      <h2 class="mt-3 text-sm font-semibold text-white">{{ t('operator.sitesHome.noMatchesTitle') }}</h2>
      <p class="mt-1 text-xs text-slate-400">
        {{ t('operator.sitesHome.noMatchesMessage') }}
      </p>
      <button
        v-if="searchQuery.trim().length > 0"
        type="button"
        class="mt-4 inline-flex h-10 items-center rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium text-slate-200 transition hover:bg-slate-800 sm:h-8 sm:px-3"
        @click="searchQuery = ''"
      >
        {{ t('common.actions.clearSearch') }}
      </button>
    </div>

    <!-- Site Cards Grid -->
    <div
      v-else
      class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-3 sm:gap-4"
    >
      <RouterLink
        v-for="site in filteredSites"
        :key="site.id"
        :to="siteStore.defaultSiteRoute(site)"
        class="wd-card-interactive group flex flex-wrap items-center justify-between gap-x-3 gap-y-2.5 rounded-xl border p-4 sm:p-5"
        :class="siteCardTone(site)"
      >
        <div class="flex min-w-[160px] flex-1 items-center gap-3">
          <div
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg transition"
            :class="siteIconTint(site.status)"
          >
            <Server class="h-5 w-5" />
          </div>
          <h2
            class="min-w-0 truncate text-sm font-semibold text-white transition group-hover:text-sky-300"
            :title="siteStore.displayName(site)"
          >
            {{ siteStore.displayName(site) }}
          </h2>
        </div>

        <div class="ml-auto flex shrink-0 flex-wrap items-center justify-end gap-1.5">
          <span
            v-if="!site.isActive"
            class="shrink-0 rounded-full border border-slate-700 bg-slate-800 px-2 py-0.5 text-[10px] font-medium uppercase leading-none text-slate-400"
          >
            {{ t('operator.sitesHome.inactiveBadge') }}
          </span>
          <span
            v-if="siteStore.canViewAlarms(site) && alarmStore.siteActiveCount(site.id) > 0"
            :title="t('operator.sitesHome.activeAlarmTooltip', alarmStore.siteActiveCount(site.id))"
            class="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-[11px] font-semibold leading-none tabular-nums"
            :class="alarmStore.siteActiveBadgeSoftClass(site.id)"
          >
            <Bell class="h-3 w-3 shrink-0" />
            {{ alarmStore.siteActiveCount(site.id) }}
          </span>
          <StatusBadge :status="site.status" size="sm" />
        </div>
      </RouterLink>
    </div>
  </div>
</template>
