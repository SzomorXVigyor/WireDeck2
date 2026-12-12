<script setup lang="ts">
import { computed, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, ArrowRight, Bell, LineChart, Monitor, Sliders } from 'lucide-vue-next'
import { useAlarmStore } from '../../stores/alarms'
import { useSiteStore } from '../../stores/sites'
import StatusBadge from '../../components/StatusBadge.vue'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const siteStore = useSiteStore()
const alarmStore = useAlarmStore()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const activeAlarms = computed(() => (site.value ? alarmStore.siteActiveCount(site.value.id) : 0))
const showSkeleton = computed(() => !site.value && (!siteStore.loaded || siteStore.loading))

const enabledCapabilityCount = computed(() => {
  const s = site.value
  if (!s) return 0
  return [
    siteStore.canViewVnc(s),
    siteStore.canViewWebview(s),
    siteStore.canViewHistory(s),
    siteStore.canViewAlarms(s),
  ].filter(Boolean).length
})

const capabilityGridClass = computed(() => {
  switch (enabledCapabilityCount.value) {
    case 1:
      return 'grid-cols-1 sm:grid-cols-2'
    case 2:
      return 'grid-cols-1 sm:grid-cols-2'
    case 3:
      return 'grid-cols-1 sm:grid-cols-2 lg:grid-cols-3'
    default:
      return 'grid-cols-1 sm:grid-cols-2 xl:grid-cols-4'
  }
})

const alarmCardTone = computed(() => {
  if (!site.value || activeAlarms.value <= 0) {
    return 'border-slate-800 bg-slate-900/60 hover:border-amber-500/40 hover:bg-slate-900'
  }
  const s = alarmStore.siteSummary(site.value.id)
  if (s.activeCritical > 0) {
    return 'border-rose-500/40 bg-rose-500/[0.04] hover:border-rose-400/60 hover:bg-slate-900'
  }
  if (s.activeWarning > 0) {
    return 'border-amber-500/40 bg-amber-500/[0.04] hover:border-amber-400/60 hover:bg-slate-900'
  }
  return 'border-sky-500/40 bg-sky-500/[0.04] hover:border-sky-400/60 hover:bg-slate-900'
})

watchEffect(() => {
  if (site.value && siteStore.isVncOnly(site.value)) {
    void router.replace({ name: 'site-vnc', params: { siteId: site.value.id } })
  }
})

const statusBanner = computed(() => {
  const s = site.value
  if (!s) return null
  if (!s.isActive) {
    return {
      status: 'INACTIVE',
      tone: 'border-slate-700 bg-slate-900/70 text-slate-200',
      iconTone: 'text-slate-400',
      message: t('operator.siteOverview.bannerInactive'),
    }
  }
  if (s.status === 'ONLINE') return null
  if (s.status === 'DEGRADED') {
    return {
      status: s.status,
      tone: 'border-amber-500/40 bg-amber-500/10 text-amber-200',
      iconTone: 'text-amber-400',
      message: t('operator.siteOverview.bannerDegraded'),
    }
  }
  if (s.status === 'OFFLINE') {
    return {
      status: s.status,
      tone: 'border-rose-500/40 bg-rose-500/10 text-rose-200',
      iconTone: 'text-rose-400',
      message: t('operator.siteOverview.bannerOffline'),
    }
  }
  return {
    status: s.status,
    tone: 'border-slate-700 bg-slate-900/70 text-slate-200',
    iconTone: 'text-slate-400',
    message: t('operator.siteOverview.bannerUnknown'),
  }
})
</script>

<template>
  <div v-if="showSkeleton" class="w-full space-y-5 sm:space-y-6" aria-busy="true" :aria-label="t('operator.siteOverview.loadingAria')">
    <div class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-4 sm:gap-4">
      <div
        v-for="idx in 4"
        :key="idx"
        class="animate-pulse rounded-xl border border-slate-800 bg-slate-900/60 p-4 sm:p-5 space-y-4"
      >
        <div class="flex items-center justify-between">
          <div class="h-9 w-9 rounded-lg bg-slate-800" />
          <div class="h-4 w-4 rounded bg-slate-800" />
        </div>
        <div class="space-y-2">
          <div class="h-4 w-28 rounded bg-slate-800" />
          <div class="h-3 w-40 rounded bg-slate-800/80" />
        </div>
      </div>
    </div>
  </div>

  <div v-else-if="site" class="w-full space-y-5 sm:space-y-6">
    <!-- Non-Online Status Banner -->
    <section
      v-if="statusBanner"
      role="status"
      class="flex flex-col justify-between gap-3 rounded-xl border p-4 sm:flex-row sm:items-center sm:px-5"
      :class="statusBanner.tone"
    >
      <div class="flex min-w-0 items-center gap-3">
        <AlertTriangle class="h-4.5 w-4.5 shrink-0" :class="statusBanner.iconTone" aria-hidden="true" />
        <p class="text-xs leading-relaxed sm:text-sm">{{ statusBanner.message }}</p>
      </div>
      <StatusBadge :status="statusBanner.status" size="sm" class="shrink-0 self-start sm:self-center" />
    </section>

    <!-- Empty State: No Capabilities Enabled -->
    <div
      v-if="enabledCapabilityCount === 0"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <Sliders class="h-8 w-8 text-slate-600" aria-hidden="true" />
      <p class="mt-3 text-sm font-medium text-slate-200">{{ t('operator.siteOverview.noServicesTitle') }}</p>
      <p class="mt-1 max-w-md text-xs text-slate-400">{{ t('operator.siteOverview.noServicesHint') }}</p>
    </div>

    <!-- Enabled Capability Cards (VNC before WebView) -->
    <div v-else class="grid gap-3.5 sm:gap-4" :class="capabilityGridClass">
      <RouterLink
        v-if="siteStore.canViewVnc(site)"
        :to="`/sites/${site.id}/vnc`"
        class="wd-card-interactive group flex flex-col justify-between rounded-xl border border-slate-800 bg-slate-900/60 p-4 hover:border-emerald-500/40 hover:bg-slate-900 sm:p-5"
      >
        <div class="flex items-center justify-between">
          <div class="flex h-9 w-9 items-center justify-center rounded-lg bg-emerald-500/15 text-emerald-400">
            <Monitor class="h-4.5 w-4.5" />
          </div>
          <ArrowRight class="h-4 w-4 text-slate-600 transition group-hover:translate-x-0.5 group-hover:text-emerald-400" />
        </div>
        <div class="mt-3.5">
          <p class="text-sm font-semibold text-white">{{ t('operator.siteOverview.vncTitle') }}</p>
          <p class="mt-1 text-xs text-slate-400">{{ t('operator.siteOverview.vncSubtitle') }}</p>
        </div>
      </RouterLink>

      <RouterLink
        v-if="siteStore.canViewWebview(site)"
        :to="`/sites/${site.id}/webview`"
        class="wd-card-interactive group flex flex-col justify-between rounded-xl border border-slate-800 bg-slate-900/60 p-4 hover:border-sky-500/40 hover:bg-slate-900 sm:p-5"
      >
        <div class="flex items-center justify-between">
          <div class="flex h-9 w-9 items-center justify-center rounded-lg bg-sky-500/15 text-sky-400">
            <Sliders class="h-4.5 w-4.5" />
          </div>
          <ArrowRight class="h-4 w-4 text-slate-600 transition group-hover:translate-x-0.5 group-hover:text-sky-400" />
        </div>
        <div class="mt-3.5">
          <p class="text-sm font-semibold text-white">{{ t('operator.siteOverview.webviewTitle') }}</p>
          <p class="mt-1 text-xs text-slate-400">{{ t('operator.siteOverview.webviewSubtitle') }}</p>
        </div>
      </RouterLink>

      <RouterLink
        v-if="siteStore.canViewHistory(site)"
        :to="`/sites/${site.id}/history`"
        class="wd-card-interactive group flex flex-col justify-between rounded-xl border border-slate-800 bg-slate-900/60 p-4 hover:border-violet-500/40 hover:bg-slate-900 sm:p-5"
      >
        <div class="flex items-center justify-between">
          <div class="flex h-9 w-9 items-center justify-center rounded-lg bg-violet-500/15 text-violet-400">
            <LineChart class="h-4.5 w-4.5" />
          </div>
          <ArrowRight class="h-4 w-4 text-slate-600 transition group-hover:translate-x-0.5 group-hover:text-violet-400" />
        </div>
        <div class="mt-3.5">
          <p class="text-sm font-semibold text-white">{{ t('operator.siteOverview.historyTitle') }}</p>
          <p class="mt-1 text-xs text-slate-400">{{ t('operator.siteOverview.historySubtitle') }}</p>
        </div>
      </RouterLink>

      <RouterLink
        v-if="siteStore.canViewAlarms(site)"
        :to="`/sites/${site.id}/alarms`"
        class="wd-card-interactive group flex flex-col justify-between rounded-xl border p-4 sm:p-5"
        :class="alarmCardTone"
      >
        <div class="flex items-center justify-between">
          <div class="flex h-9 w-9 items-center justify-center rounded-lg bg-amber-500/15 text-amber-400">
            <Bell class="h-4.5 w-4.5" />
          </div>
          <div class="flex items-center gap-2">
            <span
              v-if="activeAlarms > 0"
              class="rounded-full px-2 py-0.5 text-[10px] font-semibold tabular-nums"
              :class="alarmStore.siteActiveBadgeSolidClass(site.id)"
            >
              {{ t('operator.siteOverview.activeBadge', { count: activeAlarms }) }}
            </span>
            <ArrowRight class="h-4 w-4 text-slate-600 transition group-hover:translate-x-0.5 group-hover:text-amber-400" />
          </div>
        </div>
        <div class="mt-3.5">
          <p class="text-sm font-semibold text-white">{{ t('operator.siteOverview.alarmsTitle') }}</p>
          <p class="mt-1 text-xs text-slate-400">{{ t('operator.siteOverview.alarmsSubtitle') }}</p>
        </div>
      </RouterLink>
    </div>
  </div>
</template>
