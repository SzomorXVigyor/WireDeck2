<script setup lang="ts">
import { computed, ref } from 'vue'
import {
  AlertCircle,
  Bell,
  RefreshCw,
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

type StatusFilter = 'ALL' | SiteStatus

const siteStore = useSiteStore()
const alarmStore = useAlarmStore()
const auth = useAuthStore()

const searchQuery = ref('')
const statusFilter = ref<StatusFilter>('ALL')

const statusCounts = computed(() => {
  const counts: Record<SiteStatus, number> = {
    ONLINE: 0,
    DEGRADED: 0,
    OFFLINE: 0,
    UNKNOWN: 0,
  }
  for (const s of siteStore.sites) {
    if (s.status in counts) {
      counts[s.status]++
    } else {
      counts.UNKNOWN++
    }
  }
  return counts
})

const filterOptions = computed<Array<{ value: StatusFilter; label: string; count: number; dotClass?: string }>>(() => {
  const opts: Array<{ value: StatusFilter; label: string; count: number; dotClass?: string }> = [
    { value: 'ALL', label: 'All', count: siteStore.sites.length },
    { value: 'ONLINE', label: 'Online', count: statusCounts.value.ONLINE, dotClass: 'bg-emerald-400' },
    { value: 'DEGRADED', label: 'Degraded', count: statusCounts.value.DEGRADED, dotClass: 'bg-amber-400' },
    { value: 'OFFLINE', label: 'Offline', count: statusCounts.value.OFFLINE, dotClass: 'bg-rose-400' },
  ]
  if (statusCounts.value.UNKNOWN > 0) {
    opts.push({ value: 'UNKNOWN', label: 'Unknown', count: statusCounts.value.UNKNOWN, dotClass: 'bg-slate-400' })
  }
  return opts
})

const filteredSites = computed<Site[]>(() => {
  const q = searchQuery.value.trim().toLowerCase()
  return siteStore.sites.filter((site) => {
    if (statusFilter.value !== 'ALL' && site.status !== statusFilter.value) {
      return false
    }
    if (q && !site.name.toLowerCase().includes(q)) {
      return false
    }
    return true
  })
})

const showSkeleton = computed(() => !siteStore.loaded || (siteStore.loading && siteStore.sites.length === 0))
const hasActiveFilters = computed(() => statusFilter.value !== 'ALL' || searchQuery.value.trim().length > 0)

function clearFilters() {
  searchQuery.value = ''
  statusFilter.value = 'ALL'
}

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
</script>

<template>
  <div class="w-full space-y-5 sm:space-y-6">
    <!-- Page Header -->
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">Sites</h1>
        <p class="mt-0.5 text-xs text-slate-400">
          Select a site to open its overview, browser VNC consoles, live WebView dashboards, and alarms.
        </p>
      </div>

      <div class="flex items-center gap-2">
        <RouterLink
          v-if="auth.isPlatformAdmin"
          to="/admin/sites"
          class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-indigo-500/40 bg-indigo-500/15 px-3 text-xs font-medium leading-none text-indigo-200 transition hover:bg-indigo-500/25"
        >
          <Shield class="h-3.5 w-3.5" />
          Manage Sites
        </RouterLink>
        <button
          type="button"
          :disabled="siteStore.loading"
          class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3.5 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-800 disabled:opacity-60"
          @click="siteStore.fetchSites()"
        >
          <RefreshCw class="h-3.5 w-3.5" :class="{ 'animate-spin': siteStore.loading }" />
          Refresh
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
        class="inline-flex h-8 shrink-0 items-center justify-center rounded-lg border border-rose-500/40 bg-rose-500/15 px-3 font-medium text-rose-200 transition hover:bg-rose-500/25"
        @click="siteStore.fetchSites()"
      >
        Retry
      </button>
    </div>

    <!-- Filter & Search Bar -->
    <div
      v-if="siteStore.sites.length > 0"
      class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between"
    >
      <div class="flex flex-wrap items-center gap-1.5" role="group" aria-label="Filter sites by status">
        <button
          v-for="opt in filterOptions"
          :key="opt.value"
          type="button"
          class="inline-flex h-8 items-center gap-1.5 rounded-lg border px-2.5 text-xs font-medium transition"
          :class="
            statusFilter === opt.value
              ? 'border-sky-500/50 bg-sky-500/15 text-sky-300'
              : 'border-slate-800 bg-slate-900/60 text-slate-400 hover:border-slate-700 hover:text-slate-200'
          "
          :aria-pressed="statusFilter === opt.value"
          @click="statusFilter = opt.value"
        >
          <span v-if="opt.dotClass" class="h-1.5 w-1.5 rounded-full" :class="opt.dotClass" />
          <span>{{ opt.label }}</span>
          <span class="font-mono text-[11px] tabular-nums opacity-75">{{ opt.count }}</span>
        </button>
      </div>

      <div class="relative w-full sm:w-64">
        <Search class="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
        <input
          v-model="searchQuery"
          type="text"
          aria-label="Search sites"
          placeholder="Search sites..."
          class="h-9 w-full rounded-lg border border-slate-800 bg-slate-900/80 pl-8 pr-8 text-xs text-white placeholder-slate-500 focus:border-sky-500 focus:outline-none"
        />
        <button
          v-if="searchQuery"
          type="button"
          aria-label="Clear search"
          class="absolute right-2 top-1/2 flex h-5 w-5 -translate-y-1/2 items-center justify-center rounded text-slate-400 hover:text-white"
          @click="searchQuery = ''"
        >
          <X class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <!-- Loading Skeleton -->
    <div
      v-if="showSkeleton"
      aria-busy="true"
      aria-label="Loading sites"
      class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-3 sm:gap-4"
    >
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
      <h2 class="mt-4 text-lg font-semibold text-white">No Sites Available</h2>
      <p class="mt-2 text-sm text-slate-400">
        You do not have access to any sites yet. Contact a platform administrator to assign site membership.
      </p>
      <RouterLink
        v-if="auth.isPlatformAdmin"
        to="/admin/sites"
        class="mt-6 inline-flex w-full items-center justify-center gap-2 rounded-lg bg-indigo-500 px-4 py-2.5 text-sm font-medium text-white transition hover:bg-indigo-400 sm:w-auto sm:py-2"
      >
        <Shield class="h-4 w-4" />
        Onboard First Site in Admin Console
      </RouterLink>
    </div>

    <!-- Empty State: Filter Mismatch -->
    <div
      v-else-if="filteredSites.length === 0"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-12 text-center"
    >
      <Search class="h-8 w-8 text-slate-600" />
      <h2 class="mt-3 text-sm font-semibold text-white">No matching sites</h2>
      <p class="mt-1 text-xs text-slate-400">
        Try a different search term or switch the status filter.
      </p>
      <button
        v-if="hasActiveFilters"
        type="button"
        class="mt-4 inline-flex h-8 items-center rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
        @click="clearFilters"
      >
        Clear filters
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
        :to="`/sites/${site.id}/overview`"
        class="group flex items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-900/70 p-4 transition hover:border-sky-500/50 hover:bg-slate-900 sm:p-5"
      >
        <div class="flex min-w-0 items-center gap-3">
          <div
            class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg transition"
            :class="siteIconTint(site.status)"
          >
            <Server class="h-5 w-5" />
          </div>
          <div class="flex min-w-0 items-center gap-2">
            <h2 class="truncate text-sm font-semibold text-white transition group-hover:text-sky-300">
              {{ site.name }}
            </h2>
            <span
              v-if="!site.isActive"
              class="shrink-0 rounded-full border border-slate-700 bg-slate-800 px-1.5 py-0.5 text-[10px] font-medium uppercase text-slate-400"
            >
              Inactive
            </span>
          </div>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <span
            v-if="site.webviewEnabled && alarmStore.siteActiveCount(site.id) > 0"
            :title="`${alarmStore.siteActiveCount(site.id)} active alarm${alarmStore.siteActiveCount(site.id) === 1 ? '' : 's'}`"
            class="inline-flex items-center gap-1 rounded-full border border-rose-500/30 bg-rose-500/15 px-2 py-0.5 text-[11px] font-semibold leading-none tabular-nums text-rose-300"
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
