<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRouter } from 'vue-router'
import {
  ArrowLeft,
  Cpu,
  HardDrive,
  LogOut,
  Menu,
  PanelLeftClose,
  PanelLeftOpen,
  Server,
  ShieldCheck,
  SlidersHorizontal,
  User as UserIcon,
  Users,
  X,
} from 'lucide-vue-next'
import WireDeckLogo from '../components/WireDeckLogo.vue'
import { useShellNav } from '../composables/useShellNav'
import { useAuthStore } from '../stores/auth'

const { t } = useI18n()
const auth = useAuthStore()
const router = useRouter()
const appVersion = __APP_VERSION__

const {
  desktopCollapsed,
  mobileDrawerOpen,
  toggleDesktopCollapsed,
  openMobileDrawer,
  closeMobileDrawer,
} = useShellNav()

const mobileMenuBtnRef = ref<HTMLButtonElement | null>(null)
const mobileDrawerRef = ref<HTMLElement | null>(null)
const mobileCloseBtnRef = ref<HTMLButtonElement | null>(null)

function onDrawerKeydown(e: KeyboardEvent) {
  if (!mobileDrawerOpen.value) return
  if (e.key === 'Escape') {
    e.preventDefault()
    closeMobileDrawer()
    return
  }
  if (e.key === 'Tab' && mobileDrawerRef.value) {
    const focusables = Array.from(
      mobileDrawerRef.value.querySelectorAll<HTMLElement>(
        'a[href], button:not([disabled]), input:not([disabled]), [tabindex]:not([tabindex="-1"])',
      ),
    )
    if (focusables.length === 0) return
    const first = focusables[0]
    const last = focusables[focusables.length - 1]
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault()
      last.focus()
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault()
      first.focus()
    }
  }
}

watch(mobileDrawerOpen, async (open) => {
  if (open) {
    await nextTick()
    mobileCloseBtnRef.value?.focus()
  } else {
    mobileMenuBtnRef.value?.focus()
  }
})

onMounted(() => document.addEventListener('keydown', onDrawerKeydown))
onUnmounted(() => document.removeEventListener('keydown', onDrawerKeydown))

async function handleLogout() {
  await auth.logout()
  await router.push({ name: 'login' })
}
</script>

<template>
  <div class="flex h-dvh w-full overflow-hidden bg-slate-950 text-slate-100">
    <!-- Desktop Collapsible Platform Admin Sidebar -->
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
          <div class="min-w-0">
            <p class="truncate text-sm font-semibold text-white">WireDeck</p>
            <p class="truncate text-[10px] font-semibold uppercase tracking-wider text-indigo-300">
              {{ t('nav.platformAdminShell.title') }}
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

      <nav class="flex-1 overflow-y-auto px-3 py-4 space-y-1">
        <RouterLink
          to="/admin/sites"
          :title="t('nav.platformAdminShell.sitesAndOnboarding')"
          :aria-label="desktopCollapsed ? t('nav.platformAdminShell.sitesAndOnboarding') : undefined"
          class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
          :class="desktopCollapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'"
          active-class="bg-indigo-500/20 text-indigo-200 font-medium"
        >
          <Server class="h-4 w-4 shrink-0" aria-hidden="true" />
          <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.platformAdminShell.sitesAndOnboarding') }}</span>
        </RouterLink>
        <RouterLink
          to="/admin/users"
          :title="t('nav.platformAdminShell.usersAndInvites')"
          :aria-label="desktopCollapsed ? t('nav.platformAdminShell.usersAndInvites') : undefined"
          class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
          :class="desktopCollapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'"
          active-class="bg-indigo-500/20 text-indigo-200 font-medium"
        >
          <Users class="h-4 w-4 shrink-0" aria-hidden="true" />
          <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.platformAdminShell.usersAndInvites') }}</span>
        </RouterLink>

        <div class="mt-3 border-t border-slate-800/80 pt-3 space-y-1">
          <p v-if="!desktopCollapsed" class="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
            {{ t('nav.platformAdminShell.infrastructure') }}
          </p>
          <RouterLink
            to="/admin/nodes"
            :title="t('nav.platformAdminShell.orchestrators')"
            :aria-label="desktopCollapsed ? t('nav.platformAdminShell.orchestrators') : undefined"
            class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
            :class="desktopCollapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'"
            active-class="bg-indigo-500/20 text-indigo-200 font-medium"
          >
            <HardDrive class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.platformAdminShell.orchestrators') }}</span>
          </RouterLink>
          <RouterLink
            to="/admin/vpn-servers"
            :title="t('nav.platformAdminShell.wireguardServers')"
            :aria-label="desktopCollapsed ? t('nav.platformAdminShell.wireguardServers') : undefined"
            class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
            :class="desktopCollapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'"
            active-class="bg-indigo-500/20 text-indigo-200 font-medium"
          >
            <ShieldCheck class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.platformAdminShell.wireguardServers') }}</span>
          </RouterLink>
          <RouterLink
            to="/admin/runners"
            :title="t('nav.platformAdminShell.tunnelRunners')"
            :aria-label="desktopCollapsed ? t('nav.platformAdminShell.tunnelRunners') : undefined"
            class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
            :class="desktopCollapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'"
            active-class="bg-indigo-500/20 text-indigo-200 font-medium"
          >
            <Cpu class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.platformAdminShell.tunnelRunners') }}</span>
          </RouterLink>
        </div>

        <div class="mt-3 border-t border-slate-800/80 pt-3 space-y-1">
          <RouterLink
            to="/admin/profile"
            :title="t('nav.operatorShell.profileAndPassword')"
            :aria-label="desktopCollapsed ? t('nav.operatorShell.profileAndPassword') : undefined"
            class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
            :class="desktopCollapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'"
            active-class="bg-indigo-500/20 text-indigo-200 font-medium"
          >
            <UserIcon class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.operatorShell.profileAndPassword') }}</span>
          </RouterLink>
          <RouterLink
            to="/admin/preferences"
            :title="t('nav.operatorShell.preferences')"
            :aria-label="desktopCollapsed ? t('nav.operatorShell.preferences') : undefined"
            class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
            :class="desktopCollapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'"
            active-class="bg-indigo-500/20 text-indigo-200 font-medium"
          >
            <SlidersHorizontal class="h-4 w-4 shrink-0" aria-hidden="true" />
            <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.operatorShell.preferences') }}</span>
          </RouterLink>
        </div>
      </nav>

      <div class="border-t border-slate-800 p-3 space-y-2">
        <RouterLink
          to="/"
          :title="t('nav.platformAdminShell.exitToOperatorView')"
          :aria-label="desktopCollapsed ? t('nav.platformAdminShell.exitToOperatorView') : undefined"
          class="flex w-full items-center justify-center gap-2 rounded-lg border border-slate-700 bg-slate-800/80 text-xs font-medium text-slate-200 transition hover:bg-slate-700"
          :class="desktopCollapsed ? 'p-2' : 'px-3 py-2'"
        >
          <ArrowLeft class="h-4 w-4 shrink-0" aria-hidden="true" />
          <span v-if="!desktopCollapsed" class="truncate">{{ t('nav.platformAdminShell.exitToOperatorView') }}</span>
        </RouterLink>

        <div
          class="flex items-center pt-1"
          :class="desktopCollapsed ? 'justify-center' : 'justify-between gap-2 px-1'"
        >
          <span v-if="!desktopCollapsed" class="truncate text-xs text-slate-400" :title="auth.user?.email">
            {{ auth.user?.email }}
          </span>
          <button
            type="button"
            class="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-rose-300"
            :title="t('common.actions.signOut')"
            :aria-label="t('common.actions.signOut')"
            @click="handleLogout"
          >
            <LogOut class="h-4 w-4" />
          </button>
        </div>

        <div
          v-if="!desktopCollapsed"
          class="flex items-center justify-between border-t border-slate-800/70 px-1 pt-2 font-mono text-[10px] text-slate-500"
        >
          <span>WireDeck</span>
          <span>{{ appVersion }}</span>
        </div>
      </div>
    </aside>

    <!-- Mobile Slide-Over Drawer -->
    <Teleport to="body">
      <div
        v-if="mobileDrawerOpen"
        class="fixed inset-0 z-50 flex lg:hidden"
        role="dialog"
        aria-modal="true"
        :aria-label="t('nav.platformAdminShell.menuAria')"
      >
        <div class="fixed inset-0 bg-black/65 backdrop-blur-xs" @click="closeMobileDrawer" />
        <aside
          ref="mobileDrawerRef"
          class="safe-top safe-bottom safe-x relative z-10 flex h-full w-72 max-w-[85vw] flex-col border-r border-indigo-500/25 bg-slate-900 text-slate-100 shadow-2xl"
        >
          <div class="flex h-14 shrink-0 items-center justify-between border-b border-indigo-500/25 bg-indigo-950/30 px-4">
            <RouterLink
              to="/"
              :title="t('nav.operatorShell.allSites')"
              class="flex min-w-0 items-center gap-2.5 rounded-lg py-1 pr-2 transition hover:bg-indigo-500/15"
              @click="closeMobileDrawer"
            >
              <WireDeckLogo size="md" variant="admin" decorative />
              <div>
                <p class="text-sm font-semibold text-white">WireDeck</p>
                <p class="text-[10px] font-semibold uppercase tracking-wider text-indigo-300">
                  {{ t('nav.platformAdminShell.title') }}
                </p>
              </div>
            </RouterLink>
            <button
              ref="mobileCloseBtnRef"
              type="button"
              :aria-label="t('nav.platformAdminShell.closeMenu')"
              class="flex h-10 w-10 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-white"
              @click="closeMobileDrawer"
            >
              <X class="h-5 w-5" aria-hidden="true" />
            </button>
          </div>

          <nav class="flex-1 overflow-y-auto p-3 space-y-1">
            <RouterLink
              to="/admin/sites"
              class="flex min-h-[42px] items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-slate-300 hover:bg-slate-800 hover:text-white"
              active-class="bg-indigo-500/20 text-indigo-200 font-medium"
            >
              <Server class="h-4 w-4" />
              {{ t('nav.platformAdminShell.sitesAndOnboarding') }}
            </RouterLink>
            <RouterLink
              to="/admin/users"
              class="flex min-h-[42px] items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-slate-300 hover:bg-slate-800 hover:text-white"
              active-class="bg-indigo-500/20 text-indigo-200 font-medium"
            >
              <Users class="h-4 w-4" />
              {{ t('nav.platformAdminShell.usersAndInvites') }}
            </RouterLink>

            <div class="mt-3 border-t border-slate-800/80 pt-3 space-y-1">
              <p class="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                {{ t('nav.platformAdminShell.infrastructure') }}
              </p>
              <RouterLink
                to="/admin/nodes"
                class="flex min-h-[42px] items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-slate-300 hover:bg-slate-800 hover:text-white"
                active-class="bg-indigo-500/20 text-indigo-200 font-medium"
              >
                <HardDrive class="h-4 w-4" />
                {{ t('nav.platformAdminShell.orchestrators') }}
              </RouterLink>
              <RouterLink
                to="/admin/vpn-servers"
                class="flex min-h-[42px] items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-slate-300 hover:bg-slate-800 hover:text-white"
                active-class="bg-indigo-500/20 text-indigo-200 font-medium"
              >
                <ShieldCheck class="h-4 w-4" />
                {{ t('nav.platformAdminShell.wireguardServers') }}
              </RouterLink>
              <RouterLink
                to="/admin/runners"
                class="flex min-h-[42px] items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-slate-300 hover:bg-slate-800 hover:text-white"
                active-class="bg-indigo-500/20 text-indigo-200 font-medium"
              >
                <Cpu class="h-4 w-4" />
                {{ t('nav.platformAdminShell.tunnelRunners') }}
              </RouterLink>
            </div>

            <div class="mt-3 border-t border-slate-800/80 pt-3 space-y-1">
              <RouterLink
                to="/admin/profile"
                class="flex min-h-[42px] items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-slate-300 hover:bg-slate-800 hover:text-white"
                active-class="bg-indigo-500/20 text-indigo-200 font-medium"
              >
                <UserIcon class="h-4 w-4" />
                {{ t('nav.operatorShell.profileAndPassword') }}
              </RouterLink>
              <RouterLink
                to="/admin/preferences"
                class="flex min-h-[42px] items-center gap-2.5 rounded-lg px-3 py-2 text-sm text-slate-300 hover:bg-slate-800 hover:text-white"
                active-class="bg-indigo-500/20 text-indigo-200 font-medium"
              >
                <SlidersHorizontal class="h-4 w-4" />
                {{ t('nav.operatorShell.preferences') }}
              </RouterLink>
            </div>
          </nav>

          <div class="border-t border-slate-800 p-3 space-y-2.5">
            <RouterLink
              to="/"
              class="flex min-h-[40px] w-full items-center justify-center gap-2 rounded-lg border border-slate-700 bg-slate-800/80 px-3 py-2 text-xs font-medium text-slate-200 hover:bg-slate-700"
            >
              <ArrowLeft class="h-4 w-4" />
              {{ t('nav.platformAdminShell.exitToOperatorView') }}
            </RouterLink>
            <div class="flex items-center justify-between gap-2 px-1">
              <span class="truncate text-xs text-slate-400">{{ auth.user?.email }}</span>
              <button
                type="button"
                class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg text-slate-400 hover:bg-slate-800 hover:text-rose-300"
                :title="t('common.actions.signOut')"
                :aria-label="t('common.actions.signOut')"
                @click="handleLogout"
              >
                <LogOut class="h-4 w-4" />
              </button>
            </div>
            <div class="flex items-center justify-between border-t border-slate-800/70 px-1 pt-2 font-mono text-[10px] text-slate-500">
              <span>WireDeck</span>
              <span>{{ appVersion }}</span>
            </div>
          </div>
        </aside>
      </div>
    </Teleport>

    <!-- Main Area -->
    <div class="flex min-w-0 flex-1 flex-col overflow-hidden">
      <!-- Mobile Top Bar (< lg) -->
      <header class="safe-top safe-x shrink-0 border-b border-indigo-500/25 bg-indigo-950/30 lg:hidden">
        <div class="flex h-14 items-center justify-between gap-2 px-3">
          <div class="flex min-w-0 items-center gap-2">
            <button
              ref="mobileMenuBtnRef"
              type="button"
              :aria-label="t('nav.platformAdminShell.openMenu')"
              :aria-expanded="mobileDrawerOpen"
              class="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg text-slate-200 transition hover:bg-slate-800/80"
              @click="openMobileDrawer"
            >
              <Menu class="h-5 w-5" aria-hidden="true" />
            </button>
            <WireDeckLogo size="sm" variant="admin" decorative class="shrink-0" />
            <p class="truncate text-xs font-semibold uppercase tracking-wider leading-none text-indigo-300">
              {{ t('nav.platformAdminShell.title') }}
            </p>
          </div>

          <RouterLink
            to="/"
            class="inline-flex h-10 shrink-0 items-center justify-center gap-1.5 rounded-lg border border-slate-700 bg-slate-900/90 px-3 text-xs font-medium leading-none text-slate-200 transition hover:bg-slate-800 sm:h-9"
          >
            <ArrowLeft class="h-3.5 w-3.5" aria-hidden="true" />
            <span>{{ t('nav.platformAdminShell.exitShort') }}</span>
          </RouterLink>
        </div>
      </header>

      <main id="platform-admin-main" class="safe-main-pad flex-1 overflow-y-auto lg:px-7">
        <RouterView v-slot="{ Component, route: currentRoute }">
          <Transition name="wd-view" mode="out-in">
            <component :is="Component" :key="currentRoute.path" />
          </Transition>
        </RouterView>
      </main>
    </div>
  </div>
</template>
