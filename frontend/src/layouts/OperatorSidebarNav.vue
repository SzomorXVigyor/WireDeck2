<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import {
  Bell,
  ChevronDown,
  LogOut,
  Search,
  Shield,
  SlidersHorizontal,
  User as UserIcon,
} from 'lucide-vue-next'
import { useAlarmStore } from '../stores/alarms'
import { useAuthStore } from '../stores/auth'
import { useSiteStore } from '../stores/sites'
import type { Site } from '../types/iam'

const props = withDefaults(
  defineProps<{
    activeSiteId?: string
    filteredSites: Site[]
    sitesSectionOpen: boolean
    siteFilter: string
    collapsed?: boolean
    mobile?: boolean
    dotColor: (status: string) => string
    localizedStatus: (status: string) => string
  }>(),
  {
    activeSiteId: undefined,
    collapsed: false,
    mobile: false,
  },
)

const emit = defineEmits<{
  'update:sitesSectionOpen': [open: boolean]
  'update:siteFilter': [query: string]
  logout: []
}>()

const { t } = useI18n()
const auth = useAuthStore()
const siteStore = useSiteStore()
const alarmStore = useAlarmStore()
const appVersion = __APP_VERSION__

const visibleSites = computed(() => (props.collapsed ? siteStore.listedSites : props.filteredSites))

function siteInitials(name: string): string {
  const parts = name.trim().split(/[\s_-]+/).filter(Boolean)
  if (parts.length === 0) return 'S'
  if (parts.length === 1) return parts[0].slice(0, 2).toUpperCase()
  return `${parts[0][0]}${parts[1][0]}`.toUpperCase()
}
</script>

<template>
  <div class="flex-1 overflow-y-auto px-3 py-4 space-y-4">
    <!-- Accessible Sites Section -->
    <div>
      <button
        v-if="!collapsed && !mobile"
        type="button"
        class="flex w-full items-center justify-between rounded-md px-2 py-1 text-xs text-slate-400 transition hover:text-slate-200"
        :aria-expanded="sitesSectionOpen"
        @click="emit('update:sitesSectionOpen', !sitesSectionOpen)"
      >
        <span>{{ t('nav.operatorShell.accessibleSites', { count: siteStore.listedSites.length }) }}</span>
        <ChevronDown
          class="h-3.5 w-3.5 transition-transform duration-150"
          :class="sitesSectionOpen ? '' : '-rotate-90'"
        />
      </button>

      <div
        v-if="!collapsed && (mobile || sitesSectionOpen) && siteStore.listedSites.length > 6"
        class="relative mt-2 mb-2"
        :class="{ 'px-0.5': !mobile }"
      >
        <Search class="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
        <input
          :value="siteFilter"
          type="text"
          :placeholder="t('nav.operatorShell.filterSitesPlaceholder')"
          class="w-full rounded-lg border bg-slate-950 pl-8 text-xs text-white placeholder-slate-500 focus:border-sky-500 focus:outline-none"
          :class="mobile ? 'h-10 border-slate-700 pr-3' : 'border-slate-800 py-1.5 pr-2.5'"
          @input="emit('update:siteFilter', ($event.target as HTMLInputElement).value)"
        />
      </div>

      <div
        v-if="!collapsed && (mobile || sitesSectionOpen) && siteStore.sites.length === 0"
        class="px-2 text-xs text-slate-500"
        :class="mobile ? 'mt-2' : 'mt-1'"
      >
        {{ t('nav.operatorShell.noSitesAssigned') }}
      </div>

      <nav v-if="collapsed || mobile || sitesSectionOpen" class="space-y-1" :class="{ 'mt-1.5': !mobile }">
        <RouterLink
          v-if="mobile && siteStore.sites.length > 1"
          to="/"
          class="flex min-h-11 items-center rounded-lg px-3 text-sm text-slate-300 transition hover:bg-slate-800/70 hover:text-white"
          exact-active-class="bg-sky-500/15 text-sky-300 font-medium"
        >
          {{ t('nav.operatorShell.allSites') }}
        </RouterLink>
        <RouterLink
          v-for="site in visibleSites"
          :key="site.id"
          :to="siteStore.defaultSiteRoute(site)"
          :title="`${siteStore.displayName(site)} (${localizedStatus(site.status)})`"
          class="flex items-center rounded-lg text-sm transition"
          :class="[
            mobile
              ? 'min-h-[44px] justify-between gap-2 px-3'
              : collapsed
                ? 'justify-center p-2 relative'
                : 'justify-between gap-2 px-2.5 py-2',
            activeSiteId === site.id
              ? 'bg-sky-500/15 text-sky-300 font-medium'
              : 'text-slate-300 hover:bg-slate-800/70 hover:text-white',
          ]"
        >
          <template v-if="collapsed">
            <span class="flex h-7 w-7 items-center justify-center rounded-md border border-slate-700/80 bg-slate-800/80 font-mono text-[11px] font-semibold">
              {{ siteInitials(siteStore.displayName(site)) }}
            </span>
            <span
              class="absolute right-1.5 top-1.5 h-2 w-2 rounded-full ring-2 ring-slate-900"
              :class="dotColor(site.status)"
            />
          </template>
          <template v-else>
            <span class="truncate">{{ siteStore.displayName(site) }}</span>
            <span
              class="h-2 w-2 shrink-0 rounded-full"
              :class="dotColor(site.status)"
              :title="localizedStatus(site.status)"
            />
          </template>
        </RouterLink>
        <p
          v-if="!collapsed && siteStore.sites.length > 0 && filteredSites.length === 0"
          class="py-2 text-xs text-slate-500"
          :class="mobile ? 'px-3' : 'px-2'"
        >
          {{ t('nav.operatorShell.noMatchingSites') }}
        </p>
      </nav>
    </div>

    <!-- Global Workspace Links -->
    <div class="border-t border-slate-800/80 pt-3.5 space-y-1">
      <RouterLink
        v-if="siteStore.hasAnyAlarms"
        to="/alarms"
        :title="t('nav.operatorShell.globalAlarmCenter')"
        class="relative flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800/70 hover:text-white"
        :class="
          mobile
            ? 'min-h-[44px] justify-between gap-2 px-3'
            : collapsed
              ? 'justify-center p-2.5'
              : 'justify-between gap-2 px-2.5 py-2'
        "
        active-class="bg-sky-500/15 text-sky-300 font-medium"
      >
        <span class="flex min-w-0 items-center gap-2.5">
          <Bell class="h-4 w-4 shrink-0" />
          <span v-if="!collapsed" class="truncate">{{ t('nav.operatorShell.globalAlarmCenter') }}</span>
        </span>
        <span
          v-if="alarmStore.summary.unacknowledgedCount > 0"
          class="rounded-full font-semibold leading-none tabular-nums"
          :class="[
            mobile
              ? 'px-2 py-0.5 text-[11px]'
              : collapsed
                ? 'absolute right-1 top-1 px-1 py-0.5 text-[9px]'
                : 'px-1.5 py-0.5 text-[10px]',
            alarmStore.globalUnackedBadgeSolidClass,
          ]"
        >
          {{ alarmStore.summary.unacknowledgedCount }}
        </span>
      </RouterLink>

      <RouterLink
        to="/profile"
        :title="t('nav.operatorShell.profileAndPassword')"
        class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800/70 hover:text-white"
        :class="mobile ? 'min-h-[44px] gap-2.5 px-3' : collapsed ? 'justify-center p-2.5' : 'gap-2.5 px-2.5 py-2'"
        active-class="bg-sky-500/15 text-sky-300 font-medium"
      >
        <UserIcon class="h-4 w-4 shrink-0" />
        <span v-if="!collapsed" class="truncate">{{ t('nav.operatorShell.profileAndPassword') }}</span>
      </RouterLink>

      <RouterLink
        to="/preferences"
        :title="t('nav.operatorShell.preferences')"
        class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800/70 hover:text-white"
        :class="mobile ? 'min-h-[44px] gap-2.5 px-3' : collapsed ? 'justify-center p-2.5' : 'gap-2.5 px-2.5 py-2'"
        active-class="bg-sky-500/15 text-sky-300 font-medium"
      >
        <SlidersHorizontal class="h-4 w-4 shrink-0" />
        <span v-if="!collapsed" class="truncate">{{ t('nav.operatorShell.preferences') }}</span>
      </RouterLink>
    </div>
  </div>

  <!-- Sidebar Footer -->
  <div class="border-t border-slate-800 p-3" :class="mobile ? 'space-y-2.5' : 'space-y-2'">
    <RouterLink
      v-if="auth.isPlatformAdmin"
      to="/admin/sites"
      :title="t('nav.operatorShell.platformAdminConsole')"
      class="flex w-full items-center justify-center gap-2 rounded-lg border border-slate-700/90 bg-slate-900/60 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
      :class="mobile ? 'min-h-[44px] px-3' : collapsed ? 'h-9' : 'h-9 px-3'"
    >
      <Shield class="h-4 w-4 shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ t('nav.operatorShell.platformAdminConsole') }}</span>
    </RouterLink>

    <div
      class="flex items-center"
      :class="[mobile ? 'justify-between gap-2 px-1' : collapsed ? 'justify-center pt-1' : 'justify-between gap-2 px-1 pt-1']"
    >
      <span v-if="!collapsed" class="min-w-0 text-xs text-slate-400">
        <span class="block truncate" :title="auth.user?.email">{{ auth.user?.email }}</span>
        <span class="block font-mono text-[11px] text-slate-500">{{ appVersion }}</span>
      </span>
      <button
        type="button"
        class="flex shrink-0 items-center justify-center rounded-lg text-slate-400 transition hover:bg-slate-800 hover:text-rose-300"
        :class="mobile ? 'h-11 w-11' : 'h-8 w-8'"
        :title="t('common.actions.signOut')"
        :aria-label="t('common.actions.signOut')"
        @click="emit('logout')"
      >
        <LogOut class="h-4 w-4" />
      </button>
    </div>
  </div>
</template>
