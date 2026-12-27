<script setup lang="ts">
import { computed, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { AlertTriangle, ArrowRight, Bell, ChevronRight, LineChart, Monitor, Sliders } from 'lucide-vue-next'
import { useAlarmStore } from '../../stores/alarms'
import { useSiteStore } from '../../stores/sites'
import StatusBadge from '../../components/StatusBadge.vue'
import ViewLayoutSwitch from '../../components/ViewLayoutSwitch.vue'
import { useViewPrefs } from '../../composables/useViewPrefs'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const siteStore = useSiteStore()
const alarmStore = useAlarmStore()
const { viewLayout } = useViewPrefs()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const activeAlarms = computed(() => (site.value ? alarmStore.siteActiveCount(site.value.id) : 0))
const showSkeleton = computed(() => !site.value && (!siteStore.loaded || siteStore.loading))

const sections = computed(() => {
  const s = site.value
  if (!s) return []
  const all = [
    { key: 'vnc', show: siteStore.canViewVnc(s), icon: Monitor, tone: 'text-emerald-400', card: 'hover:border-emerald-500/40', tint: 'bg-emerald-500/15' },
    { key: 'webview', show: siteStore.canViewWebview(s), icon: Sliders, tone: 'text-sky-400', card: 'hover:border-sky-500/40', tint: 'bg-sky-500/15' },
    { key: 'history', show: siteStore.canViewHistory(s), icon: LineChart, tone: 'text-violet-400', card: 'hover:border-violet-500/40', tint: 'bg-violet-500/15' },
    { key: 'alarms', show: siteStore.canViewAlarms(s), icon: Bell, tone: 'text-amber-400', card: 'hover:border-amber-500/40', tint: 'bg-amber-500/15' },
  ]
  return all
    .filter((c) => c.show)
    .map((c) => ({
      to: `/sites/${s.id}/${c.key}`,
      icon: c.icon,
      tone: c.tone,
      card: c.card,
      tint: c.tint,
      title: t(`operator.siteOverview.${c.key}Title`),
      subtitle: t(`operator.siteOverview.${c.key}Subtitle`),
      alarms: c.key === 'alarms' && activeAlarms.value > 0,
    }))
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
    <div :class="viewLayout === 'cards' ? 'grid grid-cols-1 gap-3.5 sm:grid-cols-2 sm:gap-4 xl:grid-cols-4' : 'wd-list wd-rows'">
      <div
        v-for="idx in 4"
        :key="idx"
        class="flex min-h-15 animate-pulse gap-3.5"
        :class="viewLayout === 'cards' ? 'wd-panel flex-col p-4 sm:p-5' : 'items-center px-4 py-3'"
      >
        <div class="h-4.5 w-4.5 rounded bg-slate-800" />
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
      <StatusBadge :status="statusBanner.status" class="shrink-0 self-start sm:self-center" />
    </section>

    <!-- Empty State: No Capabilities Enabled -->
    <div
      v-if="sections.length === 0"
      role="status"
      class="flex flex-col items-center justify-center rounded-xl border border-dashed border-slate-800 bg-slate-900/40 px-6 py-14 text-center"
    >
      <Sliders class="h-8 w-8 text-slate-600" aria-hidden="true" />
      <p class="mt-3 text-sm font-medium text-slate-200">{{ t('operator.siteOverview.noServicesTitle') }}</p>
      <p class="mt-1 max-w-md text-xs text-slate-400">{{ t('operator.siteOverview.noServicesHint') }}</p>
    </div>

    <template v-else>
      <div class="flex items-center justify-between gap-4">
        <h1 class="text-lg font-semibold tracking-tight text-white sm:text-xl">{{ t('nav.operatorShell.sections.overview') }}</h1>
        <ViewLayoutSwitch />
      </div>

      <!-- Enabled sections (VNC before WebView) -->
      <nav
        v-if="viewLayout === 'cards'"
        class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 sm:gap-4"
        :class="{ 'lg:grid-cols-3': sections.length === 3, 'xl:grid-cols-4': sections.length > 3 }"
        :aria-label="siteStore.displayName(site)"
      >
        <RouterLink
          v-for="c in sections"
          :key="c.to"
          :to="c.to"
          class="wd-card-interactive group flex flex-col rounded-lg border border-slate-800 bg-slate-900/60 p-4 hover:bg-slate-900 sm:p-5"
          :class="c.card"
        >
          <span class="flex items-center justify-between gap-2">
            <span class="flex h-9 w-9 items-center justify-center rounded-lg" :class="[c.tint, c.tone]">
              <component :is="c.icon" class="h-4.5 w-4.5" aria-hidden="true" />
            </span>
            <span class="flex items-center gap-2">
              <span
                v-if="c.alarms"
                class="rounded-full border px-2 py-0.5 text-[11px] font-semibold tabular-nums"
                :class="alarmStore.siteActiveBadgeSoftClass(site.id)"
              >
                {{ t('operator.siteOverview.activeBadge', { count: activeAlarms }) }}
              </span>
              <ArrowRight class="h-4 w-4 text-slate-500 transition group-hover:translate-x-0.5 group-hover:text-slate-200" aria-hidden="true" />
            </span>
          </span>
          <span class="mt-3.5 block text-sm font-semibold text-white">{{ c.title }}</span>
          <span class="mt-1 block text-xs text-slate-400">{{ c.subtitle }}</span>
        </RouterLink>
      </nav>

      <nav v-else class="wd-list wd-rows" :aria-label="siteStore.displayName(site)">
        <RouterLink v-for="c in sections" :key="c.to" :to="c.to" class="group flex min-h-15 items-center gap-3.5 px-4 py-3 transition hover:bg-slate-800/55">
          <component :is="c.icon" class="h-4.5 w-4.5 shrink-0" :class="c.tone" aria-hidden="true" />
          <span class="min-w-0 flex-1">
            <span class="block text-sm font-medium text-slate-100">{{ c.title }}</span>
            <span class="mt-0.5 block text-xs text-slate-400">{{ c.subtitle }}</span>
          </span>
          <span
            v-if="c.alarms"
            class="shrink-0 rounded-full border px-2 py-0.5 text-[11px] font-semibold tabular-nums"
            :class="alarmStore.siteActiveBadgeSoftClass(site.id)"
          >
            {{ t('operator.siteOverview.activeBadge', { count: activeAlarms }) }}
          </span>
          <ChevronRight class="h-4 w-4 shrink-0 text-slate-500" aria-hidden="true" />
        </RouterLink>
      </nav>
    </template>
  </div>
</template>
