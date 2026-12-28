<script setup lang="ts">
import { useI18n } from 'vue-i18n'
import { LogOut } from 'lucide-vue-next'
import { useShellNav, type ShellNavItem } from '../composables/useShellNav'
import { useAuthStore } from '../stores/auth'

/** Navigation list and account footer of the management shells: desktop sidebar and phone More sheet. */
withDefaults(
  defineProps<{
    items: ShellNavItem[]
    footerLinks: ShellNavItem[]
    accent: 'amber' | 'indigo'
    collapsed?: boolean
    mobile?: boolean
  }>(),
  {
    collapsed: false,
    mobile: false,
  },
)

const emit = defineEmits<{
  logout: []
}>()

const { t } = useI18n()
const { isActive } = useShellNav()
const auth = useAuthStore()
const appVersion = __APP_VERSION__

const activeClass = {
  amber: 'bg-amber-500/15 font-medium text-amber-200',
  indigo: 'bg-indigo-500/20 font-medium text-indigo-200',
}
</script>

<template>
  <nav class="flex-1 space-y-1 overflow-y-auto" :class="mobile ? 'p-3' : 'px-3 py-4'">
    <template v-for="(item, idx) in items" :key="item.to">
      <div v-if="item.section !== undefined && idx > 0" class="mx-3 border-t border-slate-800/80 pt-2" :class="{ 'mt-3': !collapsed }">
        <p v-if="item.section && !collapsed" class="pb-1 text-[11px] text-slate-500">{{ item.section }}</p>
      </div>
      <RouterLink
        :to="item.to"
        :title="item.label"
        :aria-label="collapsed ? item.label : undefined"
        :aria-current="isActive(item.to) ? 'page' : undefined"
        class="flex items-center rounded-lg text-sm transition"
        :class="[
          mobile ? 'min-h-11 gap-3 px-3' : collapsed ? 'justify-center p-2.5' : 'gap-2.5 px-3 py-2',
          isActive(item.to) ? activeClass[accent] : 'text-slate-300 hover:bg-slate-800 hover:text-white',
        ]"
      >
        <component :is="item.icon" class="h-4 w-4 shrink-0" aria-hidden="true" />
        <span v-if="!collapsed" class="truncate">{{ item.label }}</span>
      </RouterLink>
    </template>
  </nav>

  <div class="shrink-0 space-y-2 border-t border-slate-800 p-3">
    <RouterLink
      v-for="link in footerLinks"
      :key="link.to"
      :to="link.to"
      :title="link.label"
      :aria-label="collapsed ? link.label : undefined"
      class="flex w-full items-center justify-center gap-2 rounded-lg border border-slate-700/90 bg-slate-900/60 text-xs font-medium text-slate-200 transition hover:bg-slate-800"
      :class="mobile ? 'min-h-11 px-3' : collapsed ? 'h-9' : 'h-9 px-3'"
    >
      <component :is="link.icon" class="h-4 w-4 shrink-0" aria-hidden="true" />
      <span v-if="!collapsed" class="truncate">{{ link.label }}</span>
    </RouterLink>

    <div class="flex items-center" :class="collapsed ? 'justify-center' : 'justify-between gap-2 pl-1'">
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
        <LogOut class="h-4 w-4" aria-hidden="true" />
      </button>
    </div>
  </div>
</template>
