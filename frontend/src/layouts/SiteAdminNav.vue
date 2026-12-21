<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute } from 'vue-router'
import {
  ClipboardList,
  Database,
  KeyRound,
  LogOut,
  Monitor,
  Settings,
  Share2,
  Shield,
  Sliders,
  Users,
} from 'lucide-vue-next'
import { useAuthStore } from '../stores/auth'
import type { Site } from '../types/iam'

const props = withDefaults(
  defineProps<{
    siteId: string
    site?: Site
    collapsed?: boolean
    mobile?: boolean
  }>(),
  {
    site: undefined,
    collapsed: false,
    mobile: false,
  },
)

const emit = defineEmits<{
  logout: []
  navigate: []
}>()

const { t } = useI18n()
const route = useRoute()
const auth = useAuthStore()
const appVersion = __APP_VERSION__

const isSubSite = computed(() => props.site?.scopeType === 'PORTAL')
const isWebviewRoute = computed(() => route.path.startsWith(`/sites/${props.siteId}/manage/webview`))

const linkLayoutClass = computed(() => {
  if (props.mobile) return 'min-h-[44px] gap-2.5 px-3 py-2'
  return props.collapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2'
})
</script>

<template>
  <nav class="flex-1 overflow-y-auto space-y-1" :class="mobile ? 'p-3' : 'px-3 py-4'">
    <RouterLink
      :to="`/sites/${siteId}/manage/settings`"
      :title="t('nav.siteAdminShell.siteSettings')"
      :aria-label="collapsed ? t('nav.siteAdminShell.siteSettings') : undefined"
      class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
      :class="linkLayoutClass"
      active-class="bg-amber-500/15 text-amber-200 font-medium"
      @click="emit('navigate')"
    >
      <Settings class="h-4 w-4 shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.siteSettings') }}</span>
    </RouterLink>
    <RouterLink
      :to="`/sites/${siteId}/manage/members`"
      :title="t('nav.siteAdminShell.members')"
      :aria-label="collapsed ? t('nav.siteAdminShell.members') : undefined"
      class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
      :class="linkLayoutClass"
      active-class="bg-amber-500/15 text-amber-200 font-medium"
      @click="emit('navigate')"
    >
      <Users class="h-4 w-4 shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.members') }}</span>
    </RouterLink>
    <RouterLink
      v-if="!isSubSite"
      :to="`/sites/${siteId}/manage/sub-sites`"
      :title="t('nav.siteAdminShell.subSites')"
      :aria-label="collapsed ? t('nav.siteAdminShell.subSites') : undefined"
      class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
      :class="linkLayoutClass"
      active-class="bg-amber-500/15 text-amber-200 font-medium"
      @click="emit('navigate')"
    >
      <Share2 class="h-4 w-4 shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.subSites') }}</span>
    </RouterLink>
    <RouterLink
      v-if="site?.vncEnabled"
      :to="`/sites/${siteId}/manage/vnc-targets`"
      :title="t('nav.siteAdminShell.vncTargets')"
      :aria-label="collapsed ? t('nav.siteAdminShell.vncTargets') : undefined"
      class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
      :class="linkLayoutClass"
      active-class="bg-amber-500/15 text-amber-200 font-medium"
      @click="emit('navigate')"
    >
      <Monitor class="h-4 w-4 shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.vncTargets') }}</span>
    </RouterLink>
    <RouterLink
      v-if="site?.webviewEnabled"
      :to="`/sites/${siteId}/manage/webview`"
      :title="t('nav.siteAdminShell.webviewAndHistory')"
      :aria-label="collapsed ? t('nav.siteAdminShell.webviewAndHistory') : undefined"
      class="flex items-center rounded-lg text-sm transition hover:bg-slate-800 hover:text-white"
      :class="[linkLayoutClass, isWebviewRoute ? 'bg-amber-500/15 text-amber-200 font-medium' : 'text-slate-300']"
      @click="emit('navigate')"
    >
      <Sliders class="h-4 w-4 shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.webviewAndHistory') }}</span>
    </RouterLink>

    <div v-if="!isSubSite && site?.vpnMode === 'MANAGED'" class="mt-3 border-t border-slate-800/80 pt-3 space-y-1">
      <p v-if="!collapsed" class="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
        {{ t('nav.siteAdminShell.sectionConnectivity') }}
      </p>
      <RouterLink
        :to="`/sites/${siteId}/manage/vpn`"
        :title="t('nav.siteAdminShell.vpnEndpoints')"
        :aria-label="collapsed ? t('nav.siteAdminShell.vpnEndpoints') : undefined"
        class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
        :class="linkLayoutClass"
        active-class="bg-amber-500/15 text-amber-200 font-medium"
        @click="emit('navigate')"
      >
        <KeyRound class="h-4 w-4 shrink-0" />
        <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.vpnEndpoints') }}</span>
      </RouterLink>
    </div>

    <div class="mt-3 border-t border-slate-800/80 pt-3 space-y-1">
      <p v-if="!collapsed" class="px-3 pb-1 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
        {{ t('nav.siteAdminShell.sectionMetrics') }}
      </p>
      <RouterLink
        v-if="!isSubSite"
        :to="`/sites/${siteId}/manage/metrics`"
        :title="t('nav.siteAdminShell.siteMetrics')"
        :aria-label="collapsed ? t('nav.siteAdminShell.siteMetrics') : undefined"
        class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
        :class="linkLayoutClass"
        active-class="bg-amber-500/15 text-amber-200 font-medium"
        @click="emit('navigate')"
      >
        <Database class="h-4 w-4 shrink-0" />
        <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.siteMetrics') }}</span>
      </RouterLink>
      <RouterLink
        :to="`/sites/${siteId}/manage/audit-logs`"
        :title="t('nav.siteAdminShell.auditLogs')"
        :aria-label="collapsed ? t('nav.siteAdminShell.auditLogs') : undefined"
        class="flex items-center rounded-lg text-sm text-slate-300 transition hover:bg-slate-800 hover:text-white"
        :class="linkLayoutClass"
        active-class="bg-amber-500/15 text-amber-200 font-medium"
        @click="emit('navigate')"
      >
        <ClipboardList class="h-4 w-4 shrink-0" />
        <span v-if="!collapsed" class="truncate">{{ t('nav.siteAdminShell.auditLogs') }}</span>
      </RouterLink>
    </div>
  </nav>

  <div class="border-t border-slate-800 p-3" :class="mobile ? 'space-y-2.5' : 'space-y-2'">
    <RouterLink
      v-if="auth.isPlatformAdmin"
      to="/admin/sites"
      :title="t('nav.operatorShell.platformAdminConsole')"
      class="flex w-full items-center justify-center gap-2 rounded-lg border border-indigo-500/40 bg-indigo-500/15 text-xs font-medium text-indigo-200 transition hover:bg-indigo-500/25"
      :class="mobile ? 'min-h-[44px] px-3' : collapsed ? 'h-9' : 'h-9 px-3'"
      @click="emit('navigate')"
    >
      <Shield class="h-4 w-4 shrink-0" />
      <span v-if="!collapsed" class="truncate">{{ t('nav.operatorShell.platformAdminConsole') }}</span>
    </RouterLink>

    <div
      class="flex items-center"
      :class="[mobile ? 'justify-between gap-2 px-1' : collapsed ? 'justify-center pt-1' : 'justify-between gap-2 px-1 pt-1']"
    >
      <span v-if="!collapsed" class="truncate text-xs text-slate-400" :title="auth.user?.email">
        {{ auth.user?.email }}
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

    <div
      v-if="!collapsed"
      class="flex items-center justify-between border-t border-slate-800/70 px-1 pt-2 font-mono text-[10px] text-slate-500"
    >
      <span>WireDeck</span>
      <span>{{ appVersion }}</span>
    </div>
  </div>
</template>
