<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import {
  ArrowLeft,
  Cpu,
  HardDrive,
  PanelLeftClose,
  PanelLeftOpen,
  Server,
  ShieldCheck,
  SlidersHorizontal,
  User as UserIcon,
  Users,
} from 'lucide-vue-next'
import BottomSheet from '../components/BottomSheet.vue'
import WireDeckLogo from '../components/WireDeckLogo.vue'
import MobileTabBar from './MobileTabBar.vue'
import MobileTopBar from './MobileTopBar.vue'
import ShellNav from './ShellNav.vue'
import { useShellNav, type ShellNavItem } from '../composables/useShellNav'
import { useAuthStore } from '../stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
const route = useRoute()
const router = useRouter()

const { desktopCollapsed, menuOpen, isActive, toggleDesktopCollapsed, openMenu, closeMenu } = useShellNav()

const navItems = computed<ShellNavItem[]>(() => [
  {
    to: '/admin/sites',
    label: t('nav.platformAdminShell.sitesAndOnboarding'),
    shortLabel: t('nav.tabs.sites'),
    icon: Server,
  },
  {
    to: '/admin/users',
    label: t('nav.platformAdminShell.usersAndInvites'),
    shortLabel: t('nav.tabs.users'),
    icon: Users,
  },
  {
    to: '/admin/nodes',
    label: t('nav.platformAdminShell.orchestrators'),
    shortLabel: t('nav.tabs.nodes'),
    icon: HardDrive,
    section: t('nav.platformAdminShell.infrastructure'),
  },
  {
    to: '/admin/vpn-servers',
    label: t('nav.platformAdminShell.wireguardServers'),
    shortLabel: t('nav.tabs.vpn'),
    icon: ShieldCheck,
  },
  { to: '/admin/runners', label: t('nav.platformAdminShell.tunnelRunners'), icon: Cpu },
  { to: '/admin/profile', label: t('nav.operatorShell.profileAndPassword'), icon: UserIcon, section: '' },
  { to: '/admin/preferences', label: t('nav.operatorShell.preferences'), icon: SlidersHorizontal },
])
const tabItems = computed(() => navItems.value.slice(0, 4))
const moreItems = computed(() => navItems.value.slice(4))

const footerLinks = computed<ShellNavItem[]>(() => [
  { to: '/', label: t('nav.platformAdminShell.exitToOperatorView'), icon: ArrowLeft },
])

const activeItem = computed(() => navItems.value.find((item) => isActive(item.to)))
const backTo = computed(() => {
  if (route.name === 'admin-sub-site-detail') return `/admin/sites/${String(route.params.siteId)}`
  const item = activeItem.value
  return item && route.path !== item.to ? item.to : '/'
})

async function handleLogout() {
  await auth.logout()
  await router.push({ name: 'login' })
}
</script>

<template>
  <div class="flex h-dvh w-full overflow-hidden bg-slate-950 text-slate-100 [--wd-accent:var(--color-indigo-400)]">
    <a
      href="#platform-admin-main"
      class="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-[80] focus:rounded-lg focus:bg-indigo-500 focus:px-3.5 focus:py-2 focus:text-xs focus:font-semibold focus:text-white focus:shadow-lg"
    >
      {{ t('nav.operatorShell.skipToMain') }}
    </a>

    <aside
      class="hidden shrink-0 flex-col border-r border-indigo-500/25 bg-slate-900/90 transition-[width] duration-200 lg:flex"
      :class="desktopCollapsed ? 'w-[68px]' : 'w-64'"
    >
      <div
        class="flex h-14 shrink-0 items-center border-b border-indigo-500/25 bg-indigo-950/30 px-3"
        :class="desktopCollapsed ? 'justify-center' : 'justify-between gap-2'"
      >
        <RouterLink
          v-if="!desktopCollapsed"
          to="/"
          :title="t('nav.operatorShell.allSites')"
          class="flex min-w-0 items-center gap-2.5 rounded-lg py-1 pl-1 pr-2 transition hover:bg-indigo-500/15"
        >
          <WireDeckLogo size="md" variant="admin" decorative class="shrink-0" />
          <span class="truncate text-sm font-semibold text-white">{{ t('nav.platformAdminShell.title') }}</span>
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
        accent="indigo"
        :collapsed="desktopCollapsed"
        @logout="handleLogout"
      />
    </aside>

    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <MobileTopBar
        :title="activeItem?.label ?? t('nav.platformAdminShell.title')"
        :context="t('nav.platformAdminShell.title')"
        :back-to="backTo"
        :back-label="backTo === '/' ? t('nav.platformAdminShell.exitToOperatorView') : t('nav.tabs.back')"
      />

      <main id="platform-admin-main" tabindex="-1" class="safe-main-pad flex-1 overflow-y-auto focus:outline-none">
        <RouterView v-slot="{ Component, route: currentRoute }">
          <Transition name="wd-view" mode="out-in">
            <component :is="Component" :key="currentRoute.path" />
          </Transition>
        </RouterView>
      </main>

      <MobileTabBar
        :items="tabItems"
        accent="indigo"
        more
        :aria-label="t('nav.platformAdminShell.menuAria')"
        @more="openMenu"
      />
    </div>

    <BottomSheet :open="menuOpen" :title="t('nav.platformAdminShell.title')" @close="closeMenu">
      <ShellNav :items="moreItems" :footer-links="footerLinks" accent="indigo" mobile @logout="handleLogout" />
    </BottomSheet>
  </div>
</template>
