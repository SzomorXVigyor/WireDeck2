<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  Bell,
  ChevronDown,
  LineChart,
  Menu,
  Monitor,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
  Sliders,
  X,
} from 'lucide-vue-next'
import WireDeckLogo from '../components/WireDeckLogo.vue'
import OperatorSidebarNav from './OperatorSidebarNav.vue'
import { useFocusTrap } from '../composables/useFocusTrap'
import { useShellNav } from '../composables/useShellNav'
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

const {
  desktopCollapsed,
  mobileDrawerOpen,
  toggleDesktopCollapsed,
  openMobileDrawer,
  closeMobileDrawer,
} = useShellNav()

const sitesSectionOpen = ref(true)
const siteFilter = ref('')
const mobileSiteNavOpen = ref(false)
const mobileMenuBtnRef = ref<HTMLButtonElement | null>(null)
const mobileDrawerRef = ref<HTMLElement | null>(null)
const mobileCloseBtnRef = ref<HTMLButtonElement | null>(null)

useFocusTrap(mobileDrawerOpen, mobileDrawerRef, {
  initialFocusRef: mobileCloseBtnRef,
  returnFocusRef: mobileMenuBtnRef,
})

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
  if (!q) return siteStore.sites
  return siteStore.sites.filter(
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

const currentSiteSection = computed(() => {
  switch (route.name) {
    case 'site-vnc':
      return { label: t('nav.operatorShell.sections.vnc'), icon: Monitor }
    case 'site-webview':
    case 'site-webview-dashboard':
      return { label: t('nav.operatorShell.sections.webview'), icon: Sliders }
    case 'site-history':
      return { label: t('nav.operatorShell.sections.history'), icon: LineChart }
    case 'site-alarms':
      return { label: t('nav.operatorShell.sections.alarms'), icon: Bell }
    default:
      return { label: t('nav.operatorShell.sections.overview'), icon: Activity }
  }
})

watch(
  () => route.fullPath,
  () => {
    mobileSiteNavOpen.value = false
  },
)

function onEscapeMobileNav(e: KeyboardEvent) {
  if (e.key === 'Escape' && mobileSiteNavOpen.value) {
    mobileSiteNavOpen.value = false
  }
}

onMounted(() => {
  document.addEventListener('keydown', onEscapeMobileNav)
  siteStore.startPolling()
  alarmStore.startPolling()
})
onUnmounted(() => {
  document.removeEventListener('keydown', onEscapeMobileNav)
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
          <div class="min-w-0 leading-tight">
            <p class="truncate text-sm font-semibold tracking-tight text-white">WireDeck</p>
            <p class="truncate text-[10px] uppercase tracking-wider text-slate-400">
              {{ t('nav.operatorShell.operations') }}
            </p>
          </div>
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

    <!-- Mobile Slide-Over Navigation Drawer -->
    <Teleport to="body">
      <div
        v-if="mobileDrawerOpen"
        class="fixed inset-0 z-50 flex lg:hidden"
        role="dialog"
        aria-modal="true"
        :aria-label="t('nav.operatorShell.navigationMenu')"
      >
        <div class="fixed inset-0 bg-black/65 backdrop-blur-xs" @click="closeMobileDrawer" />
        <aside
          ref="mobileDrawerRef"
          class="safe-top safe-bottom relative z-10 flex h-full w-72 max-w-[85vw] flex-col border-r border-slate-800 bg-slate-900 text-slate-100 shadow-2xl"
        >
          <div class="flex h-14 shrink-0 items-center justify-between border-b border-slate-800 px-4">
            <RouterLink
              to="/"
              :title="t('nav.operatorShell.allSites')"
              class="flex min-w-0 items-center gap-2.5 rounded-lg py-1 pr-2 transition hover:bg-slate-800/70"
              @click="closeMobileDrawer"
            >
              <WireDeckLogo size="md" />
              <div class="leading-tight">
                <p class="text-sm font-semibold tracking-tight text-white">WireDeck</p>
                <p class="text-[10px] uppercase tracking-wider text-slate-400">{{ t('nav.operatorShell.operations') }}</p>
              </div>
            </RouterLink>
            <button
              ref="mobileCloseBtnRef"
              type="button"
              :aria-label="t('nav.operatorShell.closeNavigationMenu')"
              class="-mr-1.5 flex h-11 w-11 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-white"
              @click="closeMobileDrawer"
            >
              <X class="h-5 w-5" />
            </button>
          </div>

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
        </aside>
      </div>
    </Teleport>

    <!-- Main Operator Area -->
    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <!-- Mobile Top Bar (< lg) -->
      <header class="safe-top safe-x shrink-0 border-b border-slate-800 bg-slate-900/90 lg:hidden">
        <div class="flex h-14 items-center justify-between gap-2 px-4 sm:px-6">
          <div class="flex min-w-0 items-center gap-2">
            <button
              ref="mobileMenuBtnRef"
              type="button"
              :aria-label="t('nav.operatorShell.openNavigationMenu')"
              class="-ml-2.5 flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-slate-300 transition hover:bg-slate-800 hover:text-white"
              @click="openMobileDrawer"
            >
              <Menu class="h-5 w-5" />
            </button>
            <div v-if="activeSite" class="flex min-w-0 items-center gap-2">
              <span
                class="h-2.5 w-2.5 shrink-0 rounded-full"
                :class="dotColor(activeSite.status)"
                :title="localizedStatus(activeSite.status)"
              />
              <h1 class="truncate text-sm font-semibold leading-none text-white" :title="mobileHeaderTitle">
                {{ mobileHeaderTitle }}
              </h1>
            </div>
            <RouterLink v-else to="/" :title="t('nav.operatorShell.allSites')" class="flex min-w-0 items-center gap-2 rounded-lg py-1 pr-1 transition hover:opacity-90">
              <WireDeckLogo size="sm" class="shrink-0" />
              <span class="truncate text-sm font-semibold leading-none text-white">{{ mobileHeaderTitle }}</span>
            </RouterLink>
          </div>

          <div class="flex shrink-0 items-center gap-1.5">
            <RouterLink
              v-if="siteStore.hasAnyAlarms && alarmStore.summary.unacknowledgedCount > 0 && route.name !== 'global-alarms'"
              to="/alarms"
              :aria-label="t('nav.operatorShell.activeAlarmsAria')"
              class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border px-2.5 text-xs font-semibold leading-none"
              :class="alarmStore.globalUnackedBadgeSoftClass"
            >
              <Bell class="h-3.5 w-3.5" />
              <span class="tabular-nums">{{ alarmStore.summary.unacknowledgedCount }}</span>
            </RouterLink>
            <RouterLink
              v-if="activeSite && siteStore.canOperateSite(activeSite.id)"
              :to="`/sites/${activeSite.id}/manage/settings`"
              class="inline-flex h-9 items-center justify-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-2.5 text-xs font-medium leading-none text-amber-200 hover:bg-amber-500/25"
            >
              <Settings class="h-3.5 w-3.5" />
              <span class="hidden sm:inline">{{ t('nav.operatorShell.manageSite') }}</span>
              <span class="sm:hidden">{{ t('nav.operatorShell.manageShort') }}</span>
            </RouterLink>
          </div>
        </div>
      </header>

      <!-- Mobile Collapsible Site Section Menu (< lg) -->
      <div
        v-if="activeSite && !siteStore.isVncOnly(activeSite)"
        class="safe-x shrink-0 border-b border-slate-800 bg-slate-900/50 lg:hidden"
      >
        <button
          type="button"
          class="flex h-11 w-full items-center justify-between gap-2 px-4 text-xs font-medium text-slate-200 transition hover:bg-slate-800/40 sm:px-6"
          :aria-expanded="mobileSiteNavOpen"
          @click="mobileSiteNavOpen = !mobileSiteNavOpen"
        >
          <span class="flex items-center gap-2 leading-none">
            <component :is="currentSiteSection.icon" class="h-4 w-4 text-sky-400" />
            <span>{{ currentSiteSection.label }}</span>
            <span
              v-if="siteStore.canViewAlarms(activeSite) && alarmStore.siteUnackedCount(activeSite.id) > 0 && route.name !== 'site-alarms'"
              class="rounded-full px-1.5 py-0.5 text-[10px] font-semibold leading-none tabular-nums"
              :class="alarmStore.siteUnackedBadgeSolidClass(activeSite.id)"
            >
              {{ alarmStore.siteUnackedCount(activeSite.id) }}
            </span>
          </span>
          <ChevronDown
            class="h-4 w-4 text-slate-400 transition-transform duration-150"
            :class="mobileSiteNavOpen ? 'rotate-180' : ''"
          />
        </button>

        <nav
          v-if="mobileSiteNavOpen"
          :aria-label="t('nav.operatorShell.siteSectionsAria')"
          class="max-h-[55dvh] space-y-1 overflow-y-auto border-t border-slate-800/80 px-4 py-2 sm:px-6"
        >
          <RouterLink
            :to="`/sites/${activeSite.id}/overview`"
            class="flex min-h-[44px] items-center gap-2.5 rounded-lg px-3 text-xs font-medium text-slate-300 transition hover:bg-slate-800 hover:text-white"
            active-class="bg-slate-800 text-white"
          >
            <Activity class="h-4 w-4" /> {{ t('nav.operatorShell.sections.overview') }}
          </RouterLink>
          <RouterLink
            v-if="siteStore.canViewVnc(activeSite)"
            :to="`/sites/${activeSite.id}/vnc`"
            class="flex min-h-[44px] items-center gap-2.5 rounded-lg px-3 text-xs font-medium text-slate-300 transition hover:bg-slate-800 hover:text-white"
            active-class="bg-slate-800 text-white"
          >
            <Monitor class="h-4 w-4" /> {{ t('nav.operatorShell.sections.vnc') }}
          </RouterLink>
          <RouterLink
            v-if="siteStore.canViewWebview(activeSite)"
            :to="`/sites/${activeSite.id}/webview`"
            class="flex min-h-[44px] items-center gap-2.5 rounded-lg px-3 text-xs font-medium text-slate-300 transition hover:bg-slate-800 hover:text-white"
            active-class="bg-slate-800 text-white"
          >
            <Sliders class="h-4 w-4" /> {{ t('nav.operatorShell.sections.webview') }}
          </RouterLink>
          <RouterLink
            v-if="siteStore.canViewHistory(activeSite)"
            :to="`/sites/${activeSite.id}/history`"
            class="flex min-h-[44px] items-center gap-2.5 rounded-lg px-3 text-xs font-medium text-slate-300 transition hover:bg-slate-800 hover:text-white"
            active-class="bg-slate-800 text-white"
          >
            <LineChart class="h-4 w-4" /> {{ t('nav.operatorShell.sections.history') }}
          </RouterLink>
          <RouterLink
            v-if="siteStore.canViewAlarms(activeSite)"
            :to="`/sites/${activeSite.id}/alarms`"
            class="flex min-h-[44px] items-center justify-between gap-2 rounded-lg px-3 text-xs font-medium text-slate-300 transition hover:bg-slate-800 hover:text-white"
            active-class="bg-slate-800 text-white"
          >
            <span class="flex items-center gap-2.5">
              <Bell class="h-4 w-4" /> {{ t('nav.operatorShell.sections.alarms') }}
            </span>
            <span
              v-if="alarmStore.siteUnackedCount(activeSite.id) > 0"
              class="rounded-full px-1.5 py-0.5 text-[10px] font-semibold leading-none tabular-nums"
              :class="alarmStore.siteUnackedBadgeSolidClass(activeSite.id)"
            >
              {{ alarmStore.siteUnackedCount(activeSite.id) }}
            </span>
          </RouterLink>
        </nav>
      </div>

      <!-- Desktop Site Context Sub-Header (lg+) -->
      <header
        v-if="activeSite"
        class="hidden h-14 shrink-0 items-center justify-between gap-4 border-b border-slate-800 bg-slate-900/40 px-6 lg:flex"
      >
        <div class="flex min-w-0 flex-1 items-center gap-3.5">
          <div class="flex max-w-[190px] shrink-0 items-center gap-2 xl:max-w-[260px]">
            <span class="h-2 w-2 shrink-0 rounded-full" :class="dotColor(activeSite.status)" :title="localizedStatus(activeSite.status)" />
            <h1 class="truncate text-sm font-semibold leading-none text-white" :title="siteDisplayName(activeSite)">
              {{ siteDisplayName(activeSite) }}
            </h1>
          </div>

          <span
            v-if="!siteStore.isVncOnly(activeSite)"
            aria-hidden="true"
            class="h-5 w-px shrink-0 bg-slate-800"
          />

          <nav
            v-if="!siteStore.isVncOnly(activeSite)"
            :aria-label="t('nav.operatorShell.siteSectionsAria')"
            class="no-scrollbar flex min-w-0 flex-1 items-center gap-1 overflow-x-auto"
          >
            <RouterLink
              :to="`/sites/${activeSite.id}/overview`"
              class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium leading-none text-slate-400 transition hover:bg-slate-800 hover:text-slate-100"
              active-class="bg-slate-800 text-white"
            >
              <Activity class="h-3.5 w-3.5" /> {{ t('nav.operatorShell.sections.overview') }}
            </RouterLink>
            <RouterLink
              v-if="siteStore.canViewVnc(activeSite)"
              :to="`/sites/${activeSite.id}/vnc`"
              class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium leading-none text-slate-400 transition hover:bg-slate-800 hover:text-slate-100"
              active-class="bg-slate-800 text-white"
            >
              <Monitor class="h-3.5 w-3.5" /> {{ t('nav.operatorShell.sections.vnc') }}
            </RouterLink>
            <RouterLink
              v-if="siteStore.canViewWebview(activeSite)"
              :to="`/sites/${activeSite.id}/webview`"
              class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium leading-none text-slate-400 transition hover:bg-slate-800 hover:text-slate-100"
              active-class="bg-slate-800 text-white"
            >
              <Sliders class="h-3.5 w-3.5" /> {{ t('nav.operatorShell.sections.webview') }}
            </RouterLink>
            <RouterLink
              v-if="siteStore.canViewHistory(activeSite)"
              :to="`/sites/${activeSite.id}/history`"
              class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium leading-none text-slate-400 transition hover:bg-slate-800 hover:text-slate-100"
              active-class="bg-slate-800 text-white"
            >
              <LineChart class="h-3.5 w-3.5" /> {{ t('nav.operatorShell.sections.history') }}
            </RouterLink>
            <RouterLink
              v-if="siteStore.canViewAlarms(activeSite)"
              :to="`/sites/${activeSite.id}/alarms`"
              class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium leading-none text-slate-400 transition hover:bg-slate-800 hover:text-slate-100"
              active-class="bg-slate-800 text-white"
            >
              <Bell class="h-3.5 w-3.5" /> {{ t('nav.operatorShell.sections.alarms') }}
              <span
                v-if="alarmStore.siteUnackedCount(activeSite.id) > 0"
                class="rounded-full px-1.5 py-0.5 text-[10px] font-semibold leading-none tabular-nums"
                :class="alarmStore.siteUnackedBadgeSolidClass(activeSite.id)"
              >
                {{ alarmStore.siteUnackedCount(activeSite.id) }}
              </span>
            </RouterLink>
          </nav>
        </div>

        <RouterLink
          v-if="siteStore.canOperateSite(activeSite.id)"
          :to="`/sites/${activeSite.id}/manage/settings`"
          class="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg border border-amber-500/40 bg-amber-500/15 px-3 text-xs font-medium leading-none text-amber-200 transition hover:bg-amber-500/25"
        >
          <Settings class="h-3.5 w-3.5" />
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
    </div>
  </div>
</template>
