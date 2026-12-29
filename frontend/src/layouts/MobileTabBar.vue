<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import { Ellipsis } from '@lucide/vue'
import { useShellNav, type ShellNavItem } from '../composables/useShellNav'

/** Phone section bar. Emits "more" from the last tab when the shell has sections that do not fit. */
const props = withDefaults(
  defineProps<{
    items: ShellNavItem[]
    accent: 'sky' | 'amber' | 'indigo'
    more?: boolean
  }>(),
  {
    more: false,
  },
)

const emit = defineEmits<{
  more: []
}>()

const { t } = useI18n()
const { isActive } = useShellNav()

const activeClass = { sky: 'text-sky-300', amber: 'text-amber-300', indigo: 'text-indigo-300' }
const moreActive = computed(() => props.more && !props.items.some((item) => isActive(item.to)))
</script>

<template>
  <nav class="wd-mobile-tabbar safe-bottom safe-x shrink-0 border-t border-slate-800 bg-slate-900 lg:hidden">
    <div class="mx-auto flex h-15 max-w-2xl">
      <RouterLink
        v-for="item in items"
        :key="item.to"
        :to="item.to"
        :aria-current="isActive(item.to) ? 'page' : undefined"
        class="flex min-w-0 flex-1 flex-col items-center justify-center gap-1 px-1 text-[11px] font-medium leading-none"
        :class="isActive(item.to) ? activeClass[accent] : 'text-slate-400'"
      >
        <span class="relative">
          <component :is="item.icon" class="h-5 w-5" aria-hidden="true" />
          <span
            v-if="item.badge"
            class="absolute -top-1.5 left-3 min-w-4 rounded-full px-1 py-0.5 text-center text-[10px] font-semibold leading-none tabular-nums"
            :class="item.badgeClass"
          >
            {{ item.badge }}
          </span>
        </span>
        <span class="max-w-full truncate py-px">{{ item.shortLabel ?? item.label }}</span>
      </RouterLink>
      <button
        v-if="more"
        type="button"
        aria-haspopup="dialog"
        class="flex min-w-0 flex-1 flex-col items-center justify-center gap-1 px-1 text-[11px] font-medium leading-none"
        :class="moreActive ? activeClass[accent] : 'text-slate-400'"
        @click="emit('more')"
      >
        <Ellipsis class="h-5 w-5" aria-hidden="true" />
        <span class="max-w-full truncate py-px">{{ t('nav.tabs.more') }}</span>
      </button>
    </div>
  </nav>
</template>
