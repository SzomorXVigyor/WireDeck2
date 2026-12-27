<script setup lang="ts">
import { ref } from 'vue'
import { RouterLink, type RouteLocationRaw } from 'vue-router'
import { ChevronRight } from 'lucide-vue-next'
import BottomSheet from './BottomSheet.vue'

/**
 * Phone form of a table row: name on line 1, key facts on line 2.
 * Tapping it opens a sheet with the default slot (facts) and the actions slot,
 * or goes to `to` when the row only leads to a page.
 */
defineProps<{
  title: string
  to?: RouteLocationRaw
}>()

const open = ref(false)

// An action opens its own dialog or runs at once, so the sheet steps aside.
// Mark a button data-keep-open when its result is shown inside the sheet.
function onActionClick(e: MouseEvent) {
  const hit = (e.target as HTMLElement).closest('a, button')
  if (hit && !hit.hasAttribute('data-keep-open')) open.value = false
}
</script>

<template>
  <div class="text-xs">
    <div class="flex items-stretch">
      <component
        :is="to ? RouterLink : 'button'"
        v-bind="to ? { to } : { type: 'button', 'aria-haspopup': 'dialog' }"
        class="flex min-h-15 min-w-0 flex-1 items-center gap-3 px-4 py-2.5 text-left transition hover:bg-slate-800/55 active:bg-slate-800/55"
        @click="open = !to"
      >
        <slot name="lead" />
        <span class="min-w-0 flex-1">
          <span class="block truncate text-sm font-medium text-slate-100">{{ title }}</span>
          <span class="mt-0.5 flex min-w-0 items-center gap-x-2 overflow-hidden whitespace-nowrap text-xs text-slate-400">
            <slot name="meta" />
          </span>
        </span>
        <slot name="aside" />
        <ChevronRight class="h-4 w-4 shrink-0 text-slate-500" aria-hidden="true" />
      </component>
      <slot name="inline-action" />
    </div>

    <BottomSheet v-if="!to" :open="open" :title="title" @close="open = false">
      <div class="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 py-1.5 text-sm">
        <slot />
      </div>
      <div
        v-if="$slots.actions"
        class="flex shrink-0 flex-col gap-2 border-t border-slate-800 bg-slate-950/50 px-4 py-3"
        @click="onActionClick"
      >
        <slot name="actions" />
      </div>
    </BottomSheet>
  </div>
</template>
