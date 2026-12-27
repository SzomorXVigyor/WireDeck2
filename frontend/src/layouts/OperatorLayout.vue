<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  Bell,
  ChevronDown,
  LineChart,
  Monitor,
  PanelLeftClose,
  PanelLeftOpen,
  Server,
  Settings,
  Sliders,
  SlidersHorizontal,
  User as UserIcon,
} from 'lucide-vue-next'
import BottomSheet from '../components/BottomSheet.vue'
import WireDeckLogo from '../components/WireDeckLogo.vue'
import MobileTabBar from './MobileTabBar.vue'
import OperatorSidebarNav from './OperatorSidebarNav.vue'
import { useShellNav, type ShellNavItem } from '../composables/useShellNav'
import { useAuthStore } from '../stores/auth'
import { useSiteStore } from '../stores/sites'
import { useAlarmStore } from '../stores/alarms'
import type { Site } from '../types/iam'

const { t, te } = useI18n()
const auth = useAuthStore()
const siteStore = useSiteStore()
const alarmStore = useAlarmStore()
const route = useRoute()
const router = useRouter()

const { desktopCollapsed, menuOpen, isActive, toggleDesktopCollapsed, openMenu, closeMenu } = useShellNav()

const sitesSectionOpen = ref(true)
const siteFilter = ref('')

const activeSiteId = computed(() =>
  typeof route.params.siteId === 'string' ? route.params.siteId : undefined,
)
const activeSite = computed(() =>
  activeSiteId.value ? siteStore.byId(activeSiteId.value) : undefined,
)

function siteDisplayName(s: Site): string {
  return siteStore.displayName(s)
}

const filteredSites = computed(() => {
  const q = siteFilter.value.trim().toLowerCase()
  if (!q) return siteStore.listedSites
  return siteStore.listedSites.filter(
    (s) =>
      siteStore.displayName(s).toLowerCase().includes(q) ||
      (s.slug || '').toLowerCase().includes(q),
  )
})

function localizedStatus(status: string): string {
  const key = `common.status.${status}`
  return te(key) ? t(key) : status
}

const mobileHeaderTitle = computed(() => {
  if (activeSite.value) return siteDisplayName(activeSite.value)
  switch (route.name) {
    case 'global-alarms':
      return t('nav.operatorShell.globalAlarmCenter')
    case 'profile':
      return t('nav.operatorShell.profileAndPassword')
    case 'preferences':
      return t('nav.operatorShell.preferences')
    default:
      return 'WireDeck'
  }
})

const siteSections = computed<ShellNavItem[]>(() => {
  const site = activeSite.value
  if (!site || siteStore.isVncOnly(site)) return []
  const items: (ShellNavItem | false)[] = [
    { to: `/sites/${site.id}/overview`, label: t('nav.operatorShell.sections.overview'), icon: Activity },
    siteStore.canViewVnc(site) && {
      to: `/sites/${site.id}/vnc`,
      label: t('nav.operatorShell.sections.vnc'),
      icon: Monitor,
    },
    siteStore.canViewWebview(site) && {
      to: `/sites/${site.id}/webview`,
      label: t('nav.operatorShell.sections.webview'),
      icon: Sliders,
    },
    siteStore.canViewHistory(site) && {
      to: `/sites/${site.id}/history`,
      label: t('nav.operatorShell.sections.history'),
      icon: LineChart,
    },
    siteStore.canViewAlarms(site) && {
      to: `/sites/${site.id}/alarms`,
      label: t('nav.operatorShell.sections.alarms'),
      icon: Bell,
      badge: alarmStore.siteUnackedCount(site.id),
      badgeClass: alarmStore.siteUnackedBadgeSolidClass(site.id),
    },
  ]
  return items.filter((item): item is ShellNavItem => Boolean(item))
})

const globalSections = computed<ShellNavItem[]>(() => {
  const items: (ShellNavItem | false)[] = [
    { to: '/', label: t('nav.tabs.sites'), icon: Server },
    siteStore.hasAnyAlarms && {
      to: '/alarms',
      label: t('nav.operatorShell.sections.alarms'),
      icon: Bell,
      badge: alarmStore.summary.unacknowledgedCount,
      badgeClass: alarmStore.globalUnackedBadgeSolidClass,
    },
    { to: '/profile', label: t('nav.tabs.profile'), icon: UserIcon },
    { to: '/preferences', label: t('nav.operatorShell.preferences'), icon: SlidersHorizontal },
  ]
  return items.filter((item): item is ShellNavItem => Boolean(item))
})

const tabItems = computed(() => (activeSite.value ? siteSections.value : globalSections.value))

// The section bar already counts this site's alarms; the bell is for the other sites.
const otherSitesUnacked = computed(() =>
  activeSite.value && siteStore.canViewAlarms(activeSite.value)
    ? alarmStore.summary.unacknowledgedCount - alarmStore.siteUnackedCount(activeSite.value.id)
    : 0,
)

onMounted(() => {
  siteStore.startPolling()
  alarmStore.startPolling()
})
onUnmounted(() => {
  siteStore.stopPolling()
  alarmStore.stopPolling()
})

async function handleLogout() {
  siteStore.stopPolling()
  alarmStore.stopPolling()
  await auth.logout()
  await router.push({ name: 'login' })
}

function dotColor(status: string) {
  switch (status) {
    case 'ONLINE':
      return 'bg-emerald-400'
    case 'DEGRADED':
      return 'bg-amber-400'
    case 'OFFLINE':
      return 'bg-rose-500'
    default:
      return 'bg-slate-500'
  }
}
</script>

<template>
  <div class="flex h-dvh w-full overflow-hidden bg-slate-950 text-slate-100">
    <a
      href="#operator-main"
      class="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-[80] focus:rounded-lg focus:bg-sky-500 focus:px-3.5 focus:py-2 focus:text-xs focus:font-semibold focus:text-slate-950 focus:shadow-lg"
    >
      {{ t('nav.operatorShell.skipToMain') }}
    </a>

    <!-- Desktop Collapsible Sidebar -->
    <aside
      class="hidden shrink-0 flex-col border-r border-slate-800/80 bg-slate-900/75 transition-[width] duration-200 lg:flex"
      :class="desktopCollapsed ? 'w-[68px]' : 'w-64'"
    >
      <div
        class="flex h-14 shrink-0 items-center border-b border-slate-800 px-3"
        :class="desktopCollapsed ? 'justify-center' : 'justify-between gap-2'"
      >
        <RouterLink
          v-if="!desktopCollapsed"
          to="/"
          :title="t('nav.operatorShell.allSites')"
          class="flex min-w-0 items-center gap-2.5 rounded-lg py-1 pl-1 pr-2 transition hover:bg-slate-800/70"
        >
          <WireDeckLogo size="md" class="shrink-0" />
          <span class="truncate text-sm font-semibold tracking-tight text-white">WireDeck</span>
        </RouterLink>
        <button
          type="button"
          class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white"
          :title="desktopCollapsed ? t('nav.operatorShell.expandSidebar') : t('nav.operatorShell.collapseSidebar')"
          :aria-label="desktopCollapsed ? t('nav.operatorShell.expandSidebar') : t('nav.operatorShell.collapseSidebar')"
          @click="toggleDesktopCollapsed"
        >
          <PanelLeftOpen v-if="desktopCollapsed" class="h-4 w-4" />
          <PanelLeftClose v-else class="h-4 w-4" />
        </button>
      </div>

      <OperatorSidebarNav
        v-model:sites-section-open="sitesSectionOpen"
        v-model:site-filter="siteFilter"
        :active-site-id="activeSiteId"
        :filtered-sites="filteredSites"
        :collapsed="desktopCollapsed"
        :dot-color="dotColor"
        :localized-status="localizedStatus"
        @logout="handleLogout"
      />
    </aside>

    <!-- Main Operator Area -->
    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <!-- Phone top bar: the site name opens the site list -->
      <header class="safe-top safe-x shrink-0 border-b border-slate-800 bg-slate-900 lg:hidden">
        <div class="flex h-14 items-center justify-between gap-2 pl-2 pr-1.5">
          <button
            type="button"
            aria-haspopup="dialog"
            :title="t('nav.operatorShell.navigationMenu')"
            class="flex h-12 min-w-0 items-center gap-2.5 rounded-lg px-2 text-left transition hover:bg-slate-800"
            @click="openMenu"
          >
            <WireDeckLogo v-if="!activeSite" size="sm" decorative class="shrink-0" />
            <span class="min-w-0 leading-tight">
              <span class="flex items-center gap-1">
                <span class="truncate text-sm font-semibold text-white">{{ mobileHeaderTitle }}</span>
                <ChevronDown class="h-4 w-4 shrink-0 text-slate-400" aria-hidden="true" />
              </span>
              <span v-if="activeSite" class="mt-0.5 flex items-center gap-1.5 text-xs text-slate-400">
                <span class="h-1.5 w-1.5 shrink-0 rounded-full" :class="dotColor(activeSite.status)" aria-hidden="true" />
                {{ localizedStatus(activeSite.status) }}
              </span>
            </span>
          </button>

          <div class="flex shrink-0 items-center">
            <RouterLink
              v-if="otherSitesUnacked > 0"
              to="/alarms"
              :aria-label="t('nav.operatorShell.activeAlarmsAria')"
              class="relative flex h-11 w-11 items-center justify-center rounded-lg text-slate-300 transition hover:bg-slate-800 hover:text-white"
            >
              <Bell class="h-5 w-5" aria-hidden="true" />
              <span
                class="absolute right-1 top-1 min-w-4 rounded-full px-1 py-0.5 text-center text-[10px] font-semibold leading-none tabular-nums"
                :class="alarmStore.globalUnackedBadgeSolidClass"
              >
                {{ otherSitesUnacked }}
              </span>
            </RouterLink>
            <RouterLink
              v-if="activeSite && siteStore.canOperateSite(activeSite.id)"
              :to="`/sites/${activeSite.id}/manage/settings`"
              :title="t('nav.operatorShell.manageSite')"
              :aria-label="t('nav.operatorShell.manageSite')"
              class="flex h-11 w-11 items-center justify-center rounded-lg text-slate-300 transition hover:bg-slate-800 hover:text-white"
            >
              <Settings class="h-5 w-5" aria-hidden="true" />
            </RouterLink>
          </div>
        </div>
      </header>

      <!-- Desktop site header: name, section tabs, manage -->
      <header
        v-if="activeSite"
        class="hidden h-14 shrink-0 items-stretch justify-between gap-4 border-b border-slate-800 bg-slate-900/40 px-6 lg:flex"
      >
        <div class="flex min-w-0 flex-1 items-stretch gap-5">
          <div class="flex max-w-[190px] shrink-0 items-center gap-2 xl:max-w-[260px]">
            <span class="h-2 w-2 shrink-0 rounded-full" :class="dotColor(activeSite.status)" :title="localizedStatus(activeSite.status)" />
            <h1 class="truncate text-sm font-semibold leading-none text-white" :title="siteDisplayName(activeSite)">
              {{ siteDisplayName(activeSite) }}
            </h1>
          </div>

          <nav v-if="siteSections.length > 0" :aria-label="t('nav.operatorShell.siteSectionsAria')" v-active-tab class="wd-tabs min-w-0 flex-1">
            <RouterLink
              v-for="item in siteSections"
              :key="item.to"
              :to="item.to"
              :aria-current="isActive(item.to) ? 'page' : undefined"
              class="wd-tab sm:h-full"
            >
              {{ item.label }}
              <span
                v-if="item.badge"
                class="rounded-full px-1.5 py-0.5 text-[10px] font-semibold leading-none tabular-nums"
                :class="item.badgeClass"
              >
                {{ item.badge }}
              </span>
            </RouterLink>
          </nav>
        </div>

        <RouterLink
          v-if="siteStore.canOperateSite(activeSite.id)"
          :to="`/sites/${activeSite.id}/manage/settings`"
          class="inline-flex h-9 shrink-0 items-center gap-1.5 self-center rounded-lg border border-slate-700/90 px-3 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-800"
        >
          <Settings class="h-3.5 w-3.5" aria-hidden="true" />
          {{ t('nav.operatorShell.manageSite') }}
        </RouterLink>
      </header>

      <main id="operator-main" tabindex="-1" class="safe-main-pad flex-1 overflow-y-auto focus:outline-none">
        <RouterView v-slot="{ Component, route: currentRoute }">
          <Transition name="wd-view" mode="out-in">
            <component :is="Component" :key="currentRoute.path" />
          </Transition>
        </RouterView>
      </main>

      <MobileTabBar v-if="tabItems.length > 0" :items="tabItems" accent="sky" :aria-label="t('nav.operatorShell.siteSectionsAria')" />
    </div>

    <BottomSheet :open="menuOpen" :title="t('nav.operatorShell.allSites')" @close="closeMenu">
      <OperatorSidebarNav
        v-model:sites-section-open="sitesSectionOpen"
        v-model:site-filter="siteFilter"
        :active-site-id="activeSiteId"
        :filtered-sites="filteredSites"
        mobile
        :dot-color="dotColor"
        :localized-status="localizedStatus"
        @logout="handleLogout"
      />
    </BottomSheet>
  </div>
</template>
