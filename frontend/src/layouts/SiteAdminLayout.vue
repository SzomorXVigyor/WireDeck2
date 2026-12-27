<script setup lang="ts">
import { computed, onMounted } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  Activity,
  ClipboardList,
  Database,
  KeyRound,
  Monitor,
  PanelLeftClose,
  PanelLeftOpen,
  Settings,
  Share2,
  Shield,
  Sliders,
  Users,
} from 'lucide-vue-next'
import BottomSheet from '../components/BottomSheet.vue'
import WireDeckLogo from '../components/WireDeckLogo.vue'
import MobileTabBar from './MobileTabBar.vue'
import MobileTopBar from './MobileTopBar.vue'
import ShellNav from './ShellNav.vue'
import { useShellNav, type ShellNavItem } from '../composables/useShellNav'
import { useAuthStore } from '../stores/auth'
import { useSiteStore } from '../stores/sites'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const siteStore = useSiteStore()

const { desktopCollapsed, menuOpen, isActive, toggleDesktopCollapsed, openMenu, closeMenu } = useShellNav()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const workspaceTitle = computed(() => {
  const s = site.value
  return s ? siteStore.displayName(s) : siteId.value
})
const liveViewRoute = computed(() => siteStore.defaultSiteRoute(site.value, siteId.value))
const isSubSite = computed(() => site.value?.scopeType === 'PORTAL')

const navItems = computed<ShellNavItem[]>(() => {
  const base = `/sites/${siteId.value}/manage`
  const items: (ShellNavItem | false | undefined)[] = [
    { to: `${base}/settings`, label: t('nav.siteAdminShell.siteSettings'), icon: Settings },
    { to: `${base}/members`, label: t('nav.siteAdminShell.members'), shortLabel: t('nav.tabs.members'), icon: Users },
    !isSubSite.value && { to: `${base}/sub-sites`, label: t('nav.siteAdminShell.subSites'), icon: Share2 },
    site.value?.vncEnabled && {
      to: `${base}/vnc-targets`,
      label: t('nav.siteAdminShell.vncTargets'),
      shortLabel: t('nav.tabs.vnc'),
      icon: Monitor,
    },
    site.value?.webviewEnabled && {
      to: `${base}/webview`,
      label: t('nav.siteAdminShell.webviewAndHistory'),
      shortLabel: t('nav.tabs.webview'),
      icon: Sliders,
    },
    !isSubSite.value &&
      site.value?.vpnMode === 'MANAGED' && {
        to: `${base}/vpn`,
        label: t('nav.siteAdminShell.vpnEndpoints'),
        shortLabel: t('nav.tabs.vpn'),
        icon: KeyRound,
      },
    !isSubSite.value && {
      to: `${base}/metrics`,
      label: t('nav.siteAdminShell.siteMetrics'),
      icon: Database,
      section: t('nav.siteAdminShell.sectionMetrics'),
    },
    {
      to: `${base}/audit-logs`,
      label: t('nav.siteAdminShell.auditLogs'),
      icon: ClipboardList,
      section: isSubSite.value ? t('nav.siteAdminShell.sectionMetrics') : undefined,
    },
  ]
  return items.filter((item): item is ShellNavItem => Boolean(item))
})

// Daily work gets the four tabs; what a site does not have frees its place for the next section.
const TAB_ORDER = ['webview', 'vpn', 'vnc-targets', 'members', 'settings', 'sub-sites', 'audit-logs', 'metrics']
const tabItems = computed(() =>
  TAB_ORDER.flatMap((key) => navItems.value.filter((item) => item.to.endsWith(`/manage/${key}`))).slice(0, 4),
)
const moreItems = computed(() => navItems.value.filter((item) => !tabItems.value.includes(item)))

const footerLinks = computed<ShellNavItem[]>(() => [
  { to: liveViewRoute.value, label: t('nav.siteAdminShell.backToLiveView'), icon: Activity },
  ...(auth.isPlatformAdmin
    ? [{ to: '/admin/sites', label: t('nav.operatorShell.platformAdminConsole'), icon: Shield }]
    : []),
])

const activeItem = computed(() => navItems.value.find((item) => isActive(item.to)))
const backTo = computed(() => {
  const item = activeItem.value
  // Only the alarm rule editor sits below a section.
  return item && route.path !== item.to ? `${item.to}?tab=alarms` : liveViewRoute.value
})

onMounted(() => {
  if (siteStore.sites.length === 0) {
    void siteStore.fetchSites()
  }
})

async function handleLogout() {
  await auth.logout()
  await router.push({ name: 'login' })
}
</script>

<template>
  <div class="flex h-dvh w-full overflow-hidden bg-slate-950 text-slate-100 [--wd-accent:var(--color-amber-400)]">
    <a
      href="#site-admin-main"
      class="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-[80] focus:rounded-lg focus:bg-amber-500 focus:px-3.5 focus:py-2 focus:text-xs focus:font-semibold focus:text-slate-950 focus:shadow-lg"
    >
      {{ t('nav.operatorShell.skipToMain') }}
    </a>

    <aside
      class="hidden shrink-0 flex-col border-r border-amber-500/25 bg-slate-900/80 transition-[width] duration-200 lg:flex"
      :class="desktopCollapsed ? 'w-[68px]' : 'w-64'"
    >
      <div
        class="flex h-14 shrink-0 items-center border-b border-amber-500/25 bg-amber-950/30 px-3"
        :class="desktopCollapsed ? 'justify-center' : 'justify-between gap-2'"
      >
        <RouterLink
          v-if="!desktopCollapsed"
          to="/"
          :title="t('nav.operatorShell.allSites')"
          class="flex min-w-0 items-center gap-2.5 rounded-lg py-1 pl-1 pr-2 transition hover:bg-amber-500/15"
        >
          <WireDeckLogo size="md" variant="operator" class="shrink-0" />
          <span class="truncate text-sm font-semibold text-white" :title="workspaceTitle">{{ workspaceTitle }}</span>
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

      <ShellNav
        :items="navItems"
        :footer-links="footerLinks"
        accent="amber"
        :collapsed="desktopCollapsed"
        @logout="handleLogout"
      />
    </aside>

    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <MobileTopBar
        :title="activeItem?.label ?? workspaceTitle"
        :context="workspaceTitle"
        :back-to="backTo"
        :back-label="backTo === liveViewRoute ? t('nav.siteAdminShell.backToLiveView') : t('nav.tabs.back')"
      />

      <main id="site-admin-main" tabindex="-1" class="safe-main-pad flex-1 overflow-y-auto focus:outline-none">
        <RouterView v-slot="{ Component, route: currentRoute }">
          <Transition name="wd-view" mode="out-in">
            <component :is="Component" :key="currentRoute.path" />
          </Transition>
        </RouterView>
      </main>

      <MobileTabBar
        :items="tabItems"
        accent="amber"
        more
        :aria-label="t('nav.siteAdminShell.menuAria')"
        @more="openMenu"
      />
    </div>

    <BottomSheet :open="menuOpen" :title="workspaceTitle" @close="closeMenu">
      <ShellNav :items="moreItems" :footer-links="footerLinks" accent="amber" mobile @logout="handleLogout" />
    </BottomSheet>
  </div>
</template>
