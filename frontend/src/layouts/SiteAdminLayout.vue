<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Menu, PanelLeftClose, PanelLeftOpen, X } from 'lucide-vue-next'
import WireDeckLogo from '../components/WireDeckLogo.vue'
import SiteAdminNav from './SiteAdminNav.vue'
import { useFocusTrap } from '../composables/useFocusTrap'
import { useShellNav } from '../composables/useShellNav'
import { useAuthStore } from '../stores/auth'
import { useSiteStore } from '../stores/sites'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const auth = useAuthStore()
const siteStore = useSiteStore()

const {
  desktopCollapsed,
  mobileDrawerOpen,
  toggleDesktopCollapsed,
  openMobileDrawer,
  closeMobileDrawer,
} = useShellNav()

const siteId = computed(() => String(route.params.siteId || ''))
const site = computed(() => siteStore.byId(siteId.value))
const workspaceTitle = computed(() => {
  const s = site.value
  return s ? siteStore.displayName(s) : siteId.value
})
const liveViewRoute = computed(() => siteStore.defaultSiteRoute(site.value, siteId.value))

const mobileMenuBtnRef = ref<HTMLButtonElement | null>(null)
const mobileDrawerRef = ref<HTMLElement | null>(null)
const mobileCloseBtnRef = ref<HTMLButtonElement | null>(null)

useFocusTrap(mobileDrawerOpen, mobileDrawerRef, {
  initialFocusRef: mobileCloseBtnRef,
  returnFocusRef: mobileMenuBtnRef,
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
  <div class="flex h-dvh w-full overflow-hidden bg-slate-950 text-slate-100">
    <a
      href="#site-admin-main"
      class="sr-only focus:not-sr-only focus:fixed focus:left-4 focus:top-4 focus:z-[80] focus:rounded-lg focus:bg-amber-500 focus:px-3.5 focus:py-2 focus:text-xs focus:font-semibold focus:text-slate-950 focus:shadow-lg"
    >
      {{ t('nav.operatorShell.skipToMain') }}
    </a>

    <!-- Desktop Collapsible Site Operator Sidebar -->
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
          <div class="min-w-0">
            <p class="truncate text-[10px] font-semibold uppercase tracking-wider text-amber-300">
              {{ t('nav.siteAdminShell.subtitle') }}
            </p>
            <p class="truncate text-sm font-semibold text-white" :title="workspaceTitle">{{ workspaceTitle }}</p>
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

      <SiteAdminNav
        :site-id="siteId"
        :site="site"
        :collapsed="desktopCollapsed"
        @logout="handleLogout"
      />
    </aside>

    <!-- Mobile Slide-Over Drawer -->
    <Teleport to="body">
      <div
        v-if="mobileDrawerOpen"
        class="fixed inset-0 z-50 flex lg:hidden"
        role="dialog"
        aria-modal="true"
        :aria-label="t('nav.siteAdminShell.menuAria')"
      >
        <div class="fixed inset-0 bg-black/65 backdrop-blur-xs" @click="closeMobileDrawer" />
        <aside
          ref="mobileDrawerRef"
          class="safe-top safe-bottom relative z-10 flex h-full w-72 max-w-[85vw] flex-col border-r border-amber-500/25 bg-slate-900 text-slate-100 shadow-2xl"
        >
          <div class="flex h-14 shrink-0 items-center justify-between border-b border-amber-500/25 bg-amber-950/30 px-4">
            <RouterLink
              to="/"
              :title="t('nav.operatorShell.allSites')"
              class="flex min-w-0 items-center gap-2.5 rounded-lg py-1 pr-2 transition hover:bg-amber-500/15"
              @click="closeMobileDrawer"
            >
              <WireDeckLogo size="md" variant="operator" class="shrink-0" />
              <div class="min-w-0">
                <p class="truncate text-[10px] font-semibold uppercase tracking-wider text-amber-300">
                  {{ t('nav.siteAdminShell.subtitle') }}
                </p>
                <p class="truncate text-sm font-semibold text-white" :title="workspaceTitle">{{ workspaceTitle }}</p>
              </div>
            </RouterLink>
            <button
              ref="mobileCloseBtnRef"
              type="button"
              :aria-label="t('nav.siteAdminShell.closeMenu')"
              class="-mr-1.5 flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="closeMobileDrawer"
            >
              <X class="h-5 w-5" />
            </button>
          </div>

          <SiteAdminNav
            :site-id="siteId"
            :site="site"
            mobile
            @logout="handleLogout"
            @navigate="closeMobileDrawer"
          />
        </aside>
      </div>
    </Teleport>

    <!-- Main Workspace Area -->
    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <header class="safe-top safe-x shrink-0 border-b border-amber-500/30 bg-amber-950/30">
        <div class="flex h-14 items-center justify-between gap-3 px-4 sm:px-6">
          <div class="flex min-w-0 items-center gap-2.5">
            <button
              ref="mobileMenuBtnRef"
              type="button"
              :aria-label="t('nav.siteAdminShell.openMenu')"
              class="-ml-2.5 flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-slate-200 transition hover:bg-slate-800/80 lg:hidden"
              @click="openMobileDrawer"
            >
              <Menu class="h-5 w-5" />
            </button>
            <WireDeckLogo size="sm" variant="operator" class="shrink-0 lg:hidden" />
            <div class="min-w-0 leading-tight">
              <p class="truncate text-[10px] font-semibold uppercase tracking-wider text-amber-300">
                {{ t('nav.siteAdminShell.workspace') }}
              </p>
              <p class="truncate text-sm font-semibold text-white" :title="workspaceTitle">{{ workspaceTitle }}</p>
            </div>
          </div>

          <RouterLink
            :to="liveViewRoute"
            class="inline-flex h-9 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900 px-3 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-800 sm:h-8"
          >
            <ArrowLeft class="h-3.5 w-3.5" />
            <span class="hidden sm:inline">{{ t('nav.siteAdminShell.backToLiveView') }}</span>
            <span class="sm:hidden">{{ t('nav.siteAdminShell.liveShort') }}</span>
          </RouterLink>
        </div>
      </header>

      <main id="site-admin-main" tabindex="-1" class="safe-main-pad flex-1 overflow-y-auto focus:outline-none">
        <RouterView v-slot="{ Component, route: currentRoute }">
          <Transition name="wd-view" mode="out-in">
            <component :is="Component" :key="currentRoute.path" />
          </Transition>
        </RouterView>
      </main>
    </div>
  </div>
</template>
