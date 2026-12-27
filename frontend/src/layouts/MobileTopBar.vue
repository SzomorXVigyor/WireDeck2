<script setup lang="ts">
import { ArrowLeft } from 'lucide-vue-next'

/** Phone header of the management shells: one way back, then where you are. */
defineProps<{
  title: string
  context: string
  backTo: string
  backLabel: string
}>()
</script>

<template>
  <header class="safe-top safe-x shrink-0 border-b border-slate-800 bg-slate-900 lg:hidden">
    <div class="flex h-14 items-center gap-1 pl-1.5 pr-4">
      <RouterLink
        :to="backTo"
        :title="backLabel"
        :aria-label="backLabel"
        class="flex h-11 w-11 shrink-0 items-center justify-center rounded-lg text-slate-300 transition hover:bg-slate-800 hover:text-white"
      >
        <ArrowLeft class="h-5 w-5" aria-hidden="true" />
      </RouterLink>
      <div class="min-w-0 flex-1 leading-tight">
        <!-- PageActions teleports a detail page's own name here -->
        <div id="wd-topbar-title" class="peer" />
        <div class="peer-has-[>*]:hidden">
          <p class="truncate text-sm font-semibold text-white">{{ title }}</p>
          <p class="mt-0.5 truncate text-xs text-slate-400">{{ context }}</p>
        </div>
      </div>
      <!-- PageActions teleports here -->
      <div id="wd-topbar-actions" class="shrink-0 pl-2" />
    </div>
  </header>
</template>
